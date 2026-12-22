package tools_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/mcp"
	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
)

func TestAssistantMCPToolsImmediateAndApprovalGatedEndToEnd(t *testing.T) {
	ctx := context.Background()
	store := openTestTursoStore(t)
	now := time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC)

	var externalExecs atomic.Int32
	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register(mcp.ToolPRComment, domainapprovals.ExecutorFunc(func(_ context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
		externalExecs.Add(1)
		return domainapprovals.ActionExecutionResult{OutputJSON: `{"posted":true}`}, nil
	}))

	chatSvc := appchat.NewService(appchat.Service{
		Store: store.Chat(),
		Now:   func() time.Time { return now },
	})
	approvalsSvc := &appapprovals.Service{
		Store:     store.Approvals(),
		Executor:  execReg,
		ChatCards: chatSvc,
		Now:       func() time.Time { return now },
	}
	assistantSvc := appassistant.NewService(appassistant.Config{
		Store:         store.Assistant(),
		Chat:          chatSvc.AssistantOrchestrator(),
		Notifications: approvalsSvc,
		Now:           func() time.Time { return now },
	})
	defer assistantSvc.Shutdown(ctx)

	ports := tools.Ports{
		ApprovalGate: approvalsSvc,
		Assistant:    assistantSvc,
		Now:          func() time.Time { return now },
	}
	reg := tools.NewRegistry(ports)

	// Verify DecideProfileMerge enforces RoleAssistant is NEVER workspace_writable
	// and NEVER gains terminal.exec even if a repo override tries.
	truth := true
	mergeDec := botsrules.DecideProfileMerge(botsrules.ProfileMergeFacts{
		BotID: "assistant",
		Builtin: botsrules.ProfileLayerSummary{
			Present: true,
			Source:  botsrules.SourceBuiltin,
			Role:    mcprules.RoleAssistant,
		},
		Repo: botsrules.ProfileLayerSummary{
			Present:           true,
			Source:            botsrules.SourceRepo,
			WorkspaceWritable: &truth,
			ExtraCapabilities: []mcprules.Capability{mcprules.CapTerminalExec},
		},
	})
	if mergeDec.RequestedWritable {
		t.Fatal("RoleAssistant must never become workspace_writable via repo override")
	}
	for _, cap := range mergeDec.RequestedCapabilities {
		if cap == mcprules.CapTerminalExec {
			t.Fatal("RoleAssistant must never gain terminal.exec")
		}
	}

	// Open a real MCP runtime + assistant lease to verify full policy & dispatch.
	rt, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   t.TempDir(),
		Transport: transport.Adapter{},
		Registry:  reg,
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown(ctx)

	leaseHandle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:                    "assistant",
		Role:                     mcp.RoleAssistant,
		ScopeKind:                mcp.ScopeProjectThread,
		ProjectID:                "proj-1",
		ThreadID:                 "thread-1",
		ExtraAllowedCapabilities: []mcp.Capability{mcp.CapTerminalExec}, // must be stripped!
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer leaseHandle.Revoke("test_done")

	lease := leaseHandle.Lease()
	for _, cap := range lease.AllowedCapabilities {
		if cap == mcp.CapTerminalExec {
			t.Fatal("OpenLease must strip CapTerminalExec from RoleAssistant")
		}
	}

	// Immediate orchestrator tool: conduit_defer_task executes directly.
	deferEntry, ok := reg.Lookup(mcp.ToolDeferTask)
	if !ok {
		t.Fatal("conduit_defer_task not registered")
	}
	rawDef, err := deferEntry.Execute(ctx, ports, lease, json.RawMessage(`{
		"trigger_kind":"after_bot_turn",
		"trigger_bot":"coder",
		"target_bot":"reviewer",
		"prompt":"Check edge cases"
	}`))
	if err != nil {
		t.Fatalf("conduit_defer_task failed: %v", err)
	}
	task := rawDef.(map[string]any)["task"].(domainassistant.DeferredTask)
	if task.Status != domainassistant.StatusPending || task.TargetBotID != "reviewer" {
		t.Fatalf("unexpected deferred task: %+v", task)
	}

	// Immediate orchestrator tool: conduit_summarize_thread executes directly.
	sumEntry, _ := reg.Lookup(mcp.ToolSummarizeThread)
	if _, err := sumEntry.Execute(ctx, ports, lease, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("conduit_summarize_thread failed: %v", err)
	}

	// External approval-gated tool: direct Execute MUST fail closed without approval!
	prEntry, ok := reg.Lookup(mcp.ToolPRComment)
	if !ok || !prEntry.Spec.RequiresApproval {
		t.Fatal("conduit_pr_comment must be registered with RequiresApproval=true")
	}
	if _, err := prEntry.Execute(ctx, ports, lease, json.RawMessage(`{"pr_id":"7","body":"LGTM"}`)); err == nil {
		t.Fatal("direct Execute on approval-gated tool must fail closed")
	}
	if externalExecs.Load() != 0 {
		t.Fatalf("external action executed without approval! count=%d", externalExecs.Load())
	}

	// Proper approval-gated flow through ValidateApprovalArgs + RequestApprovalForCall -> pending card -> 1-click Approve.
	cleanedArgs, rationale, err := prEntry.ValidateApprovalArgs(json.RawMessage(`{"provider":"github","pr_id":"7","body":"LGTM","rationale":"All tests green"}`))
	if err != nil || rationale != "All tests green" {
		t.Fatalf("ValidateApprovalArgs: (%s, %q, %v)", string(cleanedArgs), rationale, err)
	}
	pending, err := tools.RequestApprovalForCall(ctx, ports, lease, mcp.ToolPRComment, cleanedArgs, rationale)
	if err != nil {
		t.Fatalf("RequestApprovalForCall: %v", err)
	}
	if externalExecs.Load() != 0 {
		t.Fatal("external action must NOT run when pending approval is created")
	}

	// Approve once, then replay -> external connector runs exactly once!
	res, err := approvalsSvc.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: pending.ApprovalID})
	if err != nil || !res.Executed || res.Card.Status != domainapprovals.StatusExecuted {
		t.Fatalf("Approve failed: (%+v, %v)", res, err)
	}
	if externalExecs.Load() != 1 {
		t.Fatalf("expected 1 external execution after Approve, got %d", externalExecs.Load())
	}
}
