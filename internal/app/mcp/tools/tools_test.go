package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func openTestTursoStore(t *testing.T) *turso.Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "project.db")
	store, err := turso.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

type stubApprovalGate struct {
	lastReq mcp.ApprovalRequest
}

func (g *stubApprovalGate) RequestApproval(_ context.Context, req mcp.ApprovalRequest) (mcp.ApprovalPending, error) {
	g.lastReq = req
	return mcp.ApprovalPending{
		ApprovalID:  "apr_001",
		Status:      "pending_approval",
		BindingHash: req.BindingHash,
		ExpiresAt:   req.ExpiresAt,
		Summary:     "owner-generated card for " + string(req.ToolName),
	}, nil
}

func TestCrossProjectAndCrossThreadIsolationWithRealTurso(t *testing.T) {
	ctx := context.Background()
	store := openTestTursoStore(t)
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

	pSvc := projectsvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
	}
	recSvc := records.Service{Store: store.MemoryRecords()}

	ports := tools.Ports{
		MemoryReader:      store.MemoryReader(),
		MemoryProposer:    recSvc,
		NoteStore:         store.Notes(),
		TodoStore:         store.Todos(),
		HandoverStore:     store.Handovers(),
		VerificationStore: store.Verifications(),
		ProjectWriter:     pSvc,
		Now:               func() time.Time { return now },
	}
	reg := tools.NewRegistry(ports)

	if _, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Project B secret architectural decision about billing",
		Scope:    memory.Scope{ProjectID: "proj-b", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Now:      now,
	}); err != nil {
		t.Fatalf("seed proj-b memory: %v", err)
	}
	if _, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Project A uses lockscope for every mutex",
		Scope:    memory.Scope{ProjectID: "proj-a", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Now:      now,
	}); err != nil {
		t.Fatalf("seed proj-a memory: %v", err)
	}
	if _, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerAgentProposal,
		Actor:    memory.ActorSystem,
		Author:   "@coder",
		Category: memory.CategoryFact,
		Content:  "Unapproved agent claim about lockscope in Project A",
		Scope: memory.Scope{
			ProjectID:  "proj-a",
			Visibility: memory.VisibilityAttempt,
			Origin:     memory.OriginAttempt,
			RunID:      "run-other",
			AttemptID:  "att-other",
			BaseCommit: "abc1234",
		},
		Now: now,
	}); err != nil {
		t.Fatalf("seed unapproved claim: %v", err)
	}

	noteProjB, err := pSvc.CreateNote(ctx, projectsvc.CreateNoteRequest{
		ProjectID: "proj-b", ThreadID: "thread-b1", Slug: "b-secret",
		Title: "Proj B Note", Content: "Confidential B", Actor: projectstate.ActorHuman, ActorID: "martin", Now: now,
	})
	if err != nil {
		t.Fatalf("seed proj-b note: %v", err)
	}
	noteOtherThread, err := pSvc.CreateNote(ctx, projectsvc.CreateNoteRequest{
		ProjectID: "proj-a", ThreadID: "thread-2", Slug: "t2-note",
		Title: "Thread 2 Note", Content: "Belongs to thread-2", Actor: projectstate.ActorBot, ActorID: "@architect", Now: now,
	})
	if err != nil {
		t.Fatalf("seed thread-2 note: %v", err)
	}
	noteProjWide, err := pSvc.CreateNote(ctx, projectsvc.CreateNoteRequest{
		ProjectID: "proj-a", ThreadID: "", Slug: "proj-wide",
		Title: "Shared Guide", Content: "Initial", Actor: projectstate.ActorHuman, ActorID: "martin", Now: now,
	})
	if err != nil {
		t.Fatalf("seed project-wide note: %v", err)
	}

	leaseA := mcp.SessionLease{
		ID: "mcplease_1",
		SessionIdentity: mcp.SessionIdentity{
			BotID:      "@coder",
			Role:       mcp.RoleCoder,
			ScopeKind:  mcp.ScopeProjectThread,
			ProjectID:  "proj-a",
			ThreadID:   "thread-1",
			WorktreeID: "wt-1",
			RunID:      "run-1",
			AttemptID:  "att-1",
			BaseCommit: "deadbeef",
		},
	}

	searchEntry, _ := reg.Lookup(mcp.ToolSearchMemory)
	rawSearch, err := searchEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"query":"lockscope billing"}`))
	if err != nil {
		t.Fatalf("search_memory failed: %v", err)
	}
	searchJSON, _ := json.Marshal(rawSearch)
	if !strings.Contains(string(searchJSON), "Project A uses lockscope") {
		t.Fatalf("expected Project A approved memory, got %s", string(searchJSON))
	}
	if strings.Contains(string(searchJSON), "Project B") || strings.Contains(string(searchJSON), "Unapproved agent claim") {
		t.Fatalf("leaked foreign project or unapproved agent claim: %s", string(searchJSON))
	}

	readEntry, _ := reg.Lookup(mcp.ToolNotesRead)
	_, err = readEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"action":"get","id":"`+noteProjB.Note.ID+`"}`))
	if te, ok := tools.IsToolError(err); !ok || te.Code != "not_found" {
		t.Fatalf("expected not_found for foreign project note ID, got %v", err)
	}

	writeEntry, _ := reg.Lookup(mcp.ToolNotesWrite)
	_, err = writeEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"action":"update","id":"`+noteOtherThread.Note.ID+`","title":"Hijacked","content":"tampered","expected_version":1}`))
	if !errors.Is(err, mcp.ErrScopeDenied) {
		t.Fatalf("expected ErrScopeDenied on cross-thread note tamper, got %v", err)
	}

	updRes, err := writeEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"action":"update","id":"`+noteProjWide.Note.ID+`","title":"Shared Guide","content":"Updated safely","expected_version":1}`))
	if err != nil {
		t.Fatalf("update project-wide note failed: %v", err)
	}
	updNote := updRes.(map[string]any)["note"].(projectstate.Note)
	if updNote.ThreadID != "" {
		t.Fatalf("project-wide note was silently moved into thread %q!", updNote.ThreadID)
	}

	verEntry, _ := reg.Lookup(mcp.ToolRecordVerification)
	verRes, err := verEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"kind":"test","status":"passed","command":"go test ./...","exit_code":0,"summary":"all green"}`))
	if err != nil {
		t.Fatalf("record_verification failed: %v", err)
	}
	verRun := verRes.(map[string]any)["verification"].(projectstate.VerificationRun)
	if verRun.RecordedByActor != projectstate.ActorBot {
		t.Fatalf("expected RecordedByActor=bot, got %q", verRun.RecordedByActor)
	}

	hoEntry, _ := reg.Lookup(mcp.ToolAppendHandover)
	_, err = hoEntry.Execute(ctx, ports, leaseA, json.RawMessage(`{"summary":"done","current_state":"ready","next_step":"review","last_verification_id":"`+verRun.ID+`"}`))
	if te, ok := tools.IsToolError(err); !ok || te.Code != "self_attested_verification_refused" {
		t.Fatalf("expected self_attested_verification_refused for bot verification in handover, got %v", err)
	}
}

func TestApprovalGateFailClosedAndHashBinding(t *testing.T) {
	ctx := context.Background()
	lease := mcp.SessionLease{
		ID: "mcplease_2",
		SessionIdentity: mcp.SessionIdentity{
			BotID: "@assistant", Role: mcp.RoleAssistant,
			ScopeKind: mcp.ScopeProjectThread, ProjectID: "proj-a", ThreadID: "thread-1",
		},
	}

	_, err := tools.RequestApprovalForCall(ctx, tools.Ports{}, lease, "conduit_pr_comment", json.RawMessage(`{"body":"LGTM"}`), "please approve")
	if !errors.Is(err, mcp.ErrApprovalGateUnavailable) {
		t.Fatalf("expected ErrApprovalGateUnavailable when gate is nil, got %v", err)
	}

	gate := &stubApprovalGate{}
	ports := tools.Ports{ApprovalGate: gate}
	pending, err := tools.RequestApprovalForCall(ctx, ports, lease, "conduit_pr_comment",
		json.RawMessage(`{"b":"token lin_api_secret12345678901234567890","a":1}`),
		"posting PR comment with glpat-abcdefghij12345678901234")
	if err != nil {
		t.Fatalf("RequestApprovalForCall failed: %v", err)
	}
	if pending.Status != "pending_approval" || !strings.HasPrefix(pending.BindingHash, "sha256:") {
		t.Fatalf("unexpected pending approval: %+v", pending)
	}
	if strings.Contains(gate.lastReq.CanonicalArgsJSON, "lin_api_secret") {
		t.Fatalf("approval canonical args leaked Linear token: %s", gate.lastReq.CanonicalArgsJSON)
	}
	if strings.Contains(gate.lastReq.AgentRationale, "glpat-abcdefghij") {
		t.Fatalf("approval rationale leaked GitLab token: %s", gate.lastReq.AgentRationale)
	}
	if !strings.HasPrefix(gate.lastReq.CanonicalArgsJSON, `{"a":1,"b":`) {
		t.Fatalf("expected canonical sorted keys, got %s", gate.lastReq.CanonicalArgsJSON)
	}
}

type inspectingApprovalGate struct {
	stubApprovalGate
	connectors map[mcp.ToolName]bool
}

func (g *inspectingApprovalGate) HasConnector(toolName mcp.ToolName) bool {
	return g.connectors[toolName]
}

func (g *inspectingApprovalGate) RegisteredTools() []mcp.ToolName {
	var out []mcp.ToolName
	for k, ok := range g.connectors {
		if ok {
			out = append(out, k)
		}
	}
	return out
}

func TestRequestApprovalRejectsConfusedDeputyAndUnconnectedTools(t *testing.T) {
	ctx := context.Background()
	gate := &inspectingApprovalGate{
		connectors: map[mcp.ToolName]bool{
			mcp.ToolPRComment:      true,
			mcp.ToolWorktreeDelete: true,
		},
	}
	reg := tools.NewRegistry(tools.Ports{ApprovalGate: gate})
	ports := reg.Ports()
	entry, ok := reg.Lookup(mcp.ToolRequestApproval)
	if !ok {
		t.Fatal("missing conduit_request_approval entry")
	}

	coderLease := mcp.SessionLease{
		ID:        "lease-coder",
		ExpiresAt: time.Now().Add(time.Hour),
		SessionIdentity: mcp.SessionIdentity{
			BotID: "@coder", Role: mcp.RoleCoder,
			ScopeKind: mcp.ScopeProjectThread, ProjectID: "proj-1", ThreadID: "thr-1",
		},
		AllowedCapabilities:          []mcp.Capability{mcp.CapApprovalRequest, mcp.CapPRComment, mcp.CapWorktreeDelete},
		ApprovalRequiredCapabilities: []mcp.Capability{mcp.CapPRComment, mcp.CapWorktreeDelete},
	}

	// 1. Arbitrary unregistered tool like "Bash" is rejected before creating a card.
	if _, err := entry.Execute(ctx, ports, coderLease, json.RawMessage(`{"action_tool":"Bash","action_arguments":{"command":"rm -rf /"}}`)); err == nil {
		t.Fatal("expected unregistered tool Bash to be refused")
	}

	// 2. Internal harness permission tool cannot be forged via conduit_request_approval.
	if _, err := entry.Execute(ctx, ports, coderLease, json.RawMessage(`{"action_tool":"conduit_harness_permission","action_arguments":{}}`)); !errors.Is(err, mcp.ErrForbiddenTool) {
		t.Fatalf("expected ErrForbiddenTool for conduit_harness_permission, got %v", err)
	}

	// 3. Confused deputy: bot lacking CapWorktreeDelete cannot request approval for worktree delete.
	reviewerLease := mcp.SessionLease{
		ID:        "lease-reviewer",
		ExpiresAt: time.Now().Add(time.Hour),
		SessionIdentity: mcp.SessionIdentity{
			BotID: "@reviewer", Role: mcp.RoleReviewer,
			ScopeKind: mcp.ScopeProjectThread, ProjectID: "proj-1", ThreadID: "thr-1",
		},
		AllowedCapabilities:          []mcp.Capability{mcp.CapApprovalRequest, mcp.CapPRComment},
		ApprovalRequiredCapabilities: []mcp.Capability{mcp.CapPRComment},
	}
	if _, err := entry.Execute(ctx, ports, reviewerLease, json.RawMessage(`{"action_tool":"conduit_worktree_delete","action_arguments":{"worktree_id":"wt-1"}}`)); err == nil {
		t.Fatal("expected reviewer without CapWorktreeDelete to be denied")
	}

	// 4. Authorized approval-gated tool with connector passes ValidateApprovalArgs cleanly.
	if _, err := entry.Execute(ctx, ports, coderLease, json.RawMessage(`{"action_tool":"conduit_pr_comment","action_arguments":{"pr_id":"7","body":"Looks good"},"rationale":"Post review comment"}`)); err != nil {
		t.Fatalf("expected authorized conduit_pr_comment approval request to succeed, got %v", err)
	}
}
