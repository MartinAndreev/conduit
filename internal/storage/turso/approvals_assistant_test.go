package turso

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/approvals"
	approvalrules "github.com/MartinAndreev/conduit/internal/approvals/rules"
	"github.com/MartinAndreev/conduit/internal/assistant"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

func TestApprovalsAndAssistantTursoStoreRoundTripAndCAS(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	argsJSON := `{"body":"Ship it","pr_id":"101"}`
	hash := approvalrules.ComputeBindingHash(domainmcp.ToolPRComment, argsJSON, "proj-1", "thread-1", "assistant")

	card, notif, err := store.Approvals().CreateApproval(ctx, approvals.ApprovalCard{
		ID:                     "apr_1",
		ProjectID:              "proj-1",
		ThreadID:               "thread-1",
		BotID:                  "assistant",
		ToolName:               domainmcp.ToolPRComment,
		CanonicalArgsJSON:      argsJSON,
		BindingHash:            hash,
		Summary:                "Post PR comment on 101",
		Status:                 approvals.StatusPending,
		RedactionPolicyVersion: "v2",
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
		ExpiresAt:              now.Add(15 * time.Minute),
	}, &approvals.Notification{
		ID:         "ntf_1",
		ProjectID:  "proj-1",
		ThreadID:   "thread-1",
		Kind:       approvals.NotificationApprovalPending,
		Severity:   approvals.SeverityActionRequired,
		Title:      "Approval required",
		Body:       "Post PR comment on 101",
		ApprovalID: "apr_1",
		CreatedAt:  now,
	})
	if err != nil {
		t.Fatalf("CreateApproval: %v", err)
	}
	if card.ID != "apr_1" || notif == nil || notif.ID != "ntf_1" {
		t.Fatalf("unexpected created card/notif: %+v %+v", card, notif)
	}

	// Optimistic CAS transition succeeds on version 1, fails on stale version 1.
	decidedAt := now.Add(time.Minute)
	updated, ok, err := store.Approvals().TransitionApproval(ctx, approvals.TransitionRequest{
		ID:              "apr_1",
		ExpectedVersion: 1,
		NewStatus:       approvals.StatusExecuting,
		DecidedBy:       "human",
		DecidedAt:       &decidedAt,
		UpdatedAt:       decidedAt,
	})
	if err != nil || !ok || updated.Version != 2 || updated.Status != approvals.StatusExecuting {
		t.Fatalf("first CAS failed: (%+v, %v, %v)", updated, ok, err)
	}
	_, ok, err = store.Approvals().TransitionApproval(ctx, approvals.TransitionRequest{
		ID:              "apr_1",
		ExpectedVersion: 1,
		NewStatus:       approvals.StatusExecuting,
		DecidedBy:       "human",
		DecidedAt:       &decidedAt,
		UpdatedAt:       decidedAt,
	})
	if err != nil || ok {
		t.Fatalf("stale CAS must return ok=false without error, got (%v, %v)", ok, err)
	}

	// Schema CHECK must reject conduit_pr_merge at the SQLite boundary too.
	_, _, err = store.Approvals().CreateApproval(ctx, approvals.ApprovalCard{
		ID:                     "apr_forbidden",
		ProjectID:              "proj-1",
		BotID:                  "assistant",
		ToolName:               domainmcp.ToolPRMerge,
		CanonicalArgsJSON:      `{}`,
		BindingHash:            approvalrules.ComputeBindingHash(domainmcp.ToolPRMerge, `{}`, "proj-1", "", "assistant"),
		Summary:                "Forbidden merge",
		Status:                 approvals.StatusPending,
		RedactionPolicyVersion: "v2",
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
		ExpiresAt:              now.Add(15 * time.Minute),
	}, nil)
	if err == nil {
		t.Fatal("expected CHECK constraint failure for conduit_pr_merge")
	}

	// Deferred chat task round-trip + count + CAS transition.
	task, err := store.Assistant().CreateDeferredTask(ctx, assistant.DeferredTask{
		ID:                     "defer_1",
		ProjectID:              "proj-1",
		ThreadID:               "thread-1",
		RequestedByActor:       assistant.ActorBot,
		RequestedByID:          "assistant",
		TriggerKind:            assistant.TriggerAfterBotTurn,
		TriggerBotID:           "coder",
		TargetBotID:            "reviewer",
		Prompt:                 "Review changes after @coder finishes",
		Status:                 assistant.StatusPending,
		RedactionPolicyVersion: "v2",
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil {
		t.Fatalf("CreateDeferredTask: %v", err)
	}
	cnt, err := store.Assistant().CountPendingDeferredTasks(ctx, "proj-1", "thread-1")
	if err != nil || cnt != 1 {
		t.Fatalf("CountPendingDeferredTasks = (%d, %v), want (1, nil)", cnt, err)
	}
	trigAt := now.Add(2 * time.Minute)
	claimed, ok, err := store.Assistant().TransitionDeferredTask(ctx, assistant.TaskTransitionRequest{
		ID:              task.ID,
		ExpectedVersion: 1,
		NewStatus:       assistant.StatusRunning,
		StatusReason:    "coder completed",
		TriggeredAt:     &trigAt,
		UpdatedAt:       trigAt,
	})
	if err != nil || !ok || claimed.Version != 2 || claimed.Status != assistant.StatusRunning {
		t.Fatalf("TransitionDeferredTask failed: (%+v, %v, %v)", claimed, ok, err)
	}
}
