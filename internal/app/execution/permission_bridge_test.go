package execution_test

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

// permissionSession records what the harness is told.
type permissionSession struct {
	*scriptedSession
	// next yields the events one by one instead of the fixed script.
	next    []func() provider.ProviderEvent
	mu      sync.Mutex
	answers []provider.PermissionDecision
}

func (s *permissionSession) Events(ctx context.Context, cursor provider.EventCursor) (provider.EventStream, error) {
	if s.next == nil {
		return s.scriptedSession.Events(ctx, cursor)
	}
	return &steppedEvents{steps: s.next}, nil
}

// steppedEvents makes each event only when the turn asks for it.
type steppedEvents struct {
	steps []func() provider.ProviderEvent
}

func (e *steppedEvents) Receive(context.Context) (provider.ProviderEvent, error) {
	if len(e.steps) == 0 {
		return provider.ProviderEvent{}, io.EOF
	}
	step := e.steps[0]
	e.steps = e.steps[1:]
	return step(), nil
}

func (*steppedEvents) Close() error { return nil }

func newPermissionSession() *permissionSession {
	return &permissionSession{scriptedSession: &scriptedSession{ref: provider.SessionRef{AdapterSessionID: "adapter-sess-1"}}}
}

func (s *permissionSession) RespondPermission(_ context.Context, r provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.answers = append(s.answers, r.Decision)
		return nil
	})
	return provider.DeliveryReceipt{}, nil
}

func (s *permissionSession) answered() []provider.PermissionDecision {
	var out []provider.PermissionDecision
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = append(out, s.answers...)
		return nil
	})
	return out
}

type postedNotice struct{ conversationID, content string }

type recordingCards struct {
	mu      sync.Mutex
	notices []postedNotice
}

func (c *recordingCards) PublishApprovalCard(_ context.Context, _, _, conversationID, content string) (string, string, error) {
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.notices = append(c.notices, postedNotice{conversationID, content})
		return nil
	})
	return conversationID, "msg", nil
}

// permissionFixture wires the bridge like the daemon does: the real approvals
// service, its rules and its store decide whether a card is valid.
type permissionFixture struct {
	t       *testing.T
	store   *turso.Store
	service *appapprovals.Service
	bridge  *appexec.PermissionBridge
	cards   *recordingCards
	session *permissionSession
}

func newPermissionFixture(t *testing.T) *permissionFixture {
	t.Helper()
	store, err := turso.Open(context.Background(), filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	executors := domainapprovals.NewExecutorRegistry()
	cards := &recordingCards{}
	service := &appapprovals.Service{Store: store.Approvals(), Executor: executors, ChatCards: cards}
	bridge := appexec.NewPermissionBridge(service)
	executors.Register(domainapprovals.ToolHarnessPermission, bridge.ApprovalActionExecutor())
	service.OnDismissed = func(card domainapprovals.ApprovalCard) { bridge.ResolveApproval(card.ID, false) }
	return &permissionFixture{t: t, store: store, service: service, bridge: bridge, cards: cards, session: newPermissionSession()}
}

var permissionMeta = appexec.RunTurnRequest{ProjectID: "proj-1", ThreadID: "thr-1", ConversationID: "dm-1", BotID: "coder"}

func commandRequest(command string) provider.PermissionRequestedEvent {
	return provider.PermissionRequestedEvent{
		PermissionID: "perm-1",
		Scope:        provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: command},
	}
}

func (f *permissionFixture) ask(ctx context.Context, command string) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- f.bridge.HandlePermissionRequest(ctx, f.session, permissionMeta, commandRequest(command))
	}()
	return done
}

func (f *permissionFixture) list(status domainapprovals.Status) []domainapprovals.ApprovalCard {
	f.t.Helper()
	cards, err := f.service.ListApprovals(context.Background(), domainapprovals.ApprovalFilter{ProjectID: "proj-1", Statuses: []domainapprovals.Status{status}})
	if err != nil {
		f.t.Fatal(err)
	}
	return cards
}

func (f *permissionFixture) awaitPending() domainapprovals.ApprovalCard {
	f.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if cards := f.list(domainapprovals.StatusPending); len(cards) == 1 {
			return cards[0]
		}
	}
	f.t.Fatal("no approval card appeared")
	return domainapprovals.ApprovalCard{}
}

func (f *permissionFixture) wantAnswer(done <-chan error, want provider.PermissionDecision) {
	f.t.Helper()
	select {
	case err := <-done:
		if err != nil {
			f.t.Fatalf("HandlePermissionRequest: %v", err)
		}
	case <-time.After(5 * time.Second):
		f.t.Fatal("the harness is still waiting")
	}
	if got := f.session.answered(); len(got) != 1 || got[0] != want {
		f.t.Fatalf("harness was told %v, want exactly one %q", got, want)
	}
}

func TestPermissionCardShowsTheCommandAndApproveAllowsIt(t *testing.T) {
	f := newPermissionFixture(t)
	secret := "ghp_" + strings.Repeat("K", 36)
	done := f.ask(context.Background(), "curl -H 'Authorization: "+secret+"' https://example.com")

	card := f.awaitPending()
	if !strings.HasPrefix(card.Summary, "Run command: curl -H") || !strings.HasSuffix(card.Summary, "https://example.com") {
		t.Fatalf("summary = %q", card.Summary)
	}
	if strings.Contains(card.Summary+card.CanonicalArgsJSON+card.AgentRationale, secret) {
		t.Fatal("the card stores a secret")
	}
	if _, err := f.service.Approve(context.Background(), appapprovals.ApproveRequest{ApprovalID: card.ID}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	f.wantAnswer(done, provider.PermissionAllowOnce)

	for _, notice := range f.cards.notices {
		if notice.conversationID != "dm-1" || strings.Contains(notice.content, secret) {
			t.Fatalf("notice left the chat it belongs to or leaks a secret: %+v", notice)
		}
	}
	if len(f.cards.notices) != 2 {
		t.Fatalf("notices = %+v, want one for the request and one for the decision", f.cards.notices)
	}
}

func TestPermissionCardDismissDenies(t *testing.T) {
	f := newPermissionFixture(t)
	done := f.ask(context.Background(), "rm -rf build")
	if _, err := f.service.Dismiss(context.Background(), appapprovals.DismissRequest{ApprovalID: f.awaitPending().ID}); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	f.wantAnswer(done, provider.PermissionDenyOnce)
}

func TestPermissionCardClosesWhenNobodyAnswers(t *testing.T) {
	tests := map[string]func(f *permissionFixture) <-chan error{
		"timeout": func(f *permissionFixture) <-chan error {
			f.bridge.WaitTimeout = 50 * time.Millisecond
			return f.ask(context.Background(), "make deploy")
		},
		"end of turn": func(f *permissionFixture) <-chan error {
			ctx, cancel := context.WithCancel(context.Background())
			done := f.ask(ctx, "make deploy")
			f.awaitPending()
			cancel()
			return done
		},
	}
	for name, start := range tests {
		t.Run(name, func(t *testing.T) {
			f := newPermissionFixture(t)
			f.wantAnswer(start(f), provider.PermissionDenyOnce)
			expired := f.list(domainapprovals.StatusExpired)
			if len(expired) != 1 || len(f.list(domainapprovals.StatusPending)) != 0 {
				t.Fatalf("card was not closed, expired = %+v", expired)
			}
			if _, err := f.service.Approve(context.Background(), appapprovals.ApproveRequest{ApprovalID: expired[0].ID}); err == nil {
				t.Fatal("a late approval must not look successful")
			}
		})
	}
}

func TestApproveWithoutWaitingRequestIsNotReportedAsGranted(t *testing.T) {
	f := newPermissionFixture(t)
	if _, err := f.bridge.ApprovalActionExecutor().ExecuteApprovedAction(context.Background(), domainapprovals.ApprovalCard{ID: "apr_gone"}); err == nil {
		t.Fatal("approving a request that no longer waits must fail")
	}
}

type permissionProvider struct{ session *permissionSession }

func (p permissionProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{}, nil
}

func (p permissionProvider) OpenSession(_ context.Context, req provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	p.session.openedReq = req
	return provider.OpenSessionResult{Session: p.session}, nil
}

// runTurn runs one turn that may ask, after change adjusted the request.
func (f *permissionFixture) runTurn(change func(req *appexec.RunTurnRequest)) appexec.RunTurnResult {
	f.t.Helper()
	runner := newTestRunner(f.t, f.store, memoryinfra.NewWorkspaceSnapshots(nil), time.Now().UTC())
	runner.PermissionBridge = f.bridge
	req := permissionMeta
	req.WorkspaceDir = initWorkspace(f.t)
	req.Model = provider.ModelSelection{ModelID: "m"}
	req.PermissionMode = provider.PermissionAsk
	req.Parts = []provider.InputPart{{Kind: provider.InputInstruction, Text: "deploy"}}
	req.Memory = appexec.MemoryOptions{Mode: appexec.MemoryModeNone}
	change(&req)
	res, err := runner.RunTurn(context.Background(), permissionProvider{f.session}, req)
	if err != nil {
		f.t.Fatalf("RunTurn: %v", err)
	}
	return res
}

func TestRunTurnRefusesWithoutACardWhenNobodyMayAnswer(t *testing.T) {
	tests := []struct {
		name       string
		change     func(req *appexec.RunTurnRequest)
		wantReason string
	}{
		{"scheduled turn", func(req *appexec.RunTurnRequest) { req.Unattended = true }, "started automatically"},
		{"read-only turn", func(req *appexec.RunTurnRequest) { req.ReadOnly = true }, "read-only"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionFixture(t)
			f.session.events = []provider.ProviderEvent{
				makeEvent(t, 1, "turn-1", commandRequest("make deploy")),
				makeEvent(t, 2, "turn-1", provider.ProtocolWarningEvent{Code: provider.WarningPermissionAutoRejected, Detail: provider.BoundedText{Text: "refused by the adapter"}}),
				makeEvent(t, 3, "turn-1", provider.TurnStateEvent{Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed"}),
			}
			res := f.runTurn(tc.change)
			if got := f.session.answered(); len(got) != 1 || got[0] != provider.PermissionDenyOnce {
				t.Fatalf("harness was told %v", got)
			}
			if len(f.list(domainapprovals.StatusPending)) != 0 || len(f.cards.notices) != 0 {
				t.Fatal("a card was shown although nobody may answer it")
			}
			summaries := map[string]string{}
			for _, denied := range res.DeniedPermissions {
				summaries[denied.Summary] = denied.Reason
			}
			if reason := summaries["Run command: make deploy"]; !strings.Contains(reason, tc.wantReason) {
				t.Fatalf("denied = %+v", res.DeniedPermissions)
			}
			if _, ok := summaries["refused by the adapter"]; !ok || len(summaries) != 2 {
				t.Fatalf("denied = %+v", res.DeniedPermissions)
			}
		})
	}
}

func TestDecidePermissionHandling(t *testing.T) {
	ask := appexec.PermissionHandlingFacts{Writable: true, CanAskHuman: true}
	readOnly, unattended, noCards := ask, ask, ask
	readOnly.Writable, unattended.Unattended, noCards.CanAskHuman = false, true, false
	if got := appexec.DecidePermissionHandling(ask).Kind; got != appexec.PermissionAskHuman {
		t.Fatalf("attended writable turn = %q", got)
	}
	for _, facts := range []appexec.PermissionHandlingFacts{readOnly, unattended, noCards} {
		if got := appexec.DecidePermissionHandling(facts).Kind; got != appexec.PermissionAutoDeny {
			t.Fatalf("%+v = %q", facts, got)
		}
	}
}

func TestReadOnlyTurnMayAskOnlyAboutMCPTools(t *testing.T) {
	facts := appexec.PermissionHandlingFacts{MCPTool: true, CanAskHuman: true}
	if got := appexec.DecidePermissionHandling(facts).Kind; got != appexec.PermissionAskHuman {
		t.Fatalf("MCP tool in a read-only turn = %q", got)
	}
	facts.Unattended = true
	if got := appexec.DecidePermissionHandling(facts).Kind; got != appexec.PermissionAutoDeny {
		t.Fatalf("MCP tool in a scheduled turn = %q", got)
	}
}

// The home chat belongs to no project and no thread.
func TestHomeChatShowsItsCard(t *testing.T) {
	f := newPermissionFixture(t)
	meta := appexec.RunTurnRequest{ConversationID: "home-1", BotID: "assistant"}
	request := provider.PermissionRequestedEvent{
		PermissionID: "perm-1", Scope: provider.PermissionScope{Kind: provider.PermissionScopeMCPTool, Resource: "jira/close"},
	}
	done := make(chan error, 1)
	go func() { done <- f.bridge.HandlePermissionRequest(context.Background(), f.session, meta, request) }()
	var pending []domainapprovals.ApprovalCard
	for deadline := time.Now().Add(5 * time.Second); len(pending) == 0 || pending[0].ConversationID == ""; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no card in the home chat: %+v", pending)
		}
		var err error
		pending, err = f.service.ListApprovals(context.Background(), domainapprovals.ApprovalFilter{Statuses: []domainapprovals.Status{domainapprovals.StatusPending}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if card := pending[0]; card.ConversationID != "home-1" || card.Summary != "Use tool: jira/close" {
		t.Fatalf("card = %+v", card)
	}
	if _, err := f.service.Approve(context.Background(), appapprovals.ApproveRequest{ApprovalID: pending[0].ID}); err != nil {
		t.Fatal(err)
	}
	f.wantAnswer(done, provider.PermissionAllowOnce)
}

func TestWithdrawnRequestClosesItsCardDuringTheTurn(t *testing.T) {
	f := newPermissionFixture(t)
	f.session.next = []func() provider.ProviderEvent{
		func() provider.ProviderEvent { return makeEvent(t, 1, "turn-1", commandRequest("make deploy")) },
		func() provider.ProviderEvent {
			f.awaitPending()
			return makeEvent(t, 2, "turn-1", provider.PermissionWithdrawnEvent{PermissionID: "perm-1"})
		},
		func() provider.ProviderEvent {
			for deadline := time.Now().Add(5 * time.Second); len(f.list(domainapprovals.StatusExpired)) != 1; time.Sleep(2 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Error("the card stayed open during the turn")
					break
				}
			}
			return makeEvent(t, 3, "turn-1", provider.TurnStateEvent{Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed"})
		},
	}
	res := f.runTurn(func(*appexec.RunTurnRequest) {})
	if len(res.DeniedPermissions) != 0 {
		t.Fatalf("a withdrawn request is not a refusal: %+v", res.DeniedPermissions)
	}
}

type stubAutoApproveChecker struct {
	match   bool
	pattern string
}

func (s stubAutoApproveChecker) CheckAutoApprove(_, _, _, _ string) (bool, string) {
	return s.match, s.pattern
}

func TestPermissionBridgeAutoApprovesMatchingRuleAndEmitsAuditNotice(t *testing.T) {
	f := newPermissionFixture(t)
	f.bridge.AutoApprove = stubAutoApproveChecker{match: true, pattern: "gh pr checks *"}
	f.bridge.AutoApproveNotifier = f.cards

	if err := f.bridge.HandlePermissionRequest(context.Background(), f.session, permissionMeta, commandRequest("gh pr checks 233")); err != nil {
		t.Fatalf("HandlePermissionRequest: %v", err)
	}
	if got := f.session.answered(); len(got) != 1 || got[0] != provider.PermissionAllowOnce {
		t.Fatalf("harness was told %v, want [allow_once]", got)
	}
	if len(f.list(domainapprovals.StatusPending)) != 0 {
		t.Fatalf("expected no pending card for auto-approved request")
	}
	if len(f.cards.notices) != 1 || !strings.Contains(f.cards.notices[0].content, "[Approval Auto-Approved:") || !strings.Contains(f.cards.notices[0].content, "gh pr checks *") {
		t.Fatalf("expected compact auto-approved audit notice, got %v", f.cards.notices)
	}
}
