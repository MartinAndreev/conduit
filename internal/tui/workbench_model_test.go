package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/charmbracelet/x/ansi"
)

type fakeEventStream struct {
	ch     chan domaindaemon.Envelope
	cursor uint64
	instID domaindaemon.InstanceID
}

func (f *fakeEventStream) Next(ctx context.Context) (domaindaemon.Envelope, error) {
	select {
	case <-ctx.Done():
		return domaindaemon.Envelope{}, ctx.Err()
	case env, ok := <-f.ch:
		if !ok {
			return domaindaemon.Envelope{}, context.Canceled
		}
		if env.Cursor > f.cursor {
			f.cursor = env.Cursor
		}
		return env, nil
	}
}
func (f *fakeEventStream) LastCursor() uint64                 { return f.cursor }
func (f *fakeEventStream) InstanceID() domaindaemon.InstanceID { return f.instID }
func (f *fakeEventStream) Close() error                       { return nil }

type fakeWorkbenchBackend struct {
	projects      []domaindaemon.CatalogEntryDTO
	bots          []domainbots.EffectiveBotProfile
	threads       []domainthreads.Thread
	messages      []domainchat.Message
	approvals     []domainapprovals.ApprovalCard
	todos         []projectstate.Todo
	sentMessages  []string
	approvedIDs   []string
	dismissedIDs  []string
	threadPaused  bool
	globalPaused  bool
	openedMode    domainchat.ConversationMode
	openedDMBot   string
	stream        *fakeEventStream
}

func (f *fakeWorkbenchBackend) Health(context.Context) (domaindaemon.HealthStatus, error) {
	return domaindaemon.HealthStatus{State: domaindaemon.StateRunning, PID: 1234}, nil
}
func (f *fakeWorkbenchBackend) ReadCatalog(context.Context) (domaindaemon.CatalogResponse, error) {
	return domaindaemon.CatalogResponse{Entries: f.projects}, nil
}
func (f *fakeWorkbenchBackend) ListBots(context.Context, string, string) ([]domainbots.EffectiveBotProfile, error) {
	return f.bots, nil
}
func (f *fakeWorkbenchBackend) ListThreads(context.Context, domainthreads.ThreadFilter) ([]domainthreads.Thread, error) {
	return f.threads, nil
}
func (f *fakeWorkbenchBackend) CreateThread(_ context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error) {
	th := domainthreads.Thread{ID: "thr-new", ProjectID: req.ProjectID, Kind: req.Kind, Title: req.Title, Status: domainthreads.ThreadStatusActive}
	f.threads = append(f.threads, th)
	return appthreads.ThreadDetail{Thread: th}, nil
}
func (f *fakeWorkbenchBackend) ListWorktrees(context.Context, string, string) ([]domainthreads.WorktreeView, error) {
	return []domainthreads.WorktreeView{{Worktree: projectstate.WorktreeCache{BranchName: "feat/tui", Role: projectstate.WorktreeIntegration}}}, nil
}
func (f *fakeWorkbenchBackend) OpenGroupChat(_ context.Context, pid, tid string) (domainchat.Conversation, error) {
	f.openedMode = domainchat.ModeGroup
	return domainchat.Conversation{ID: "conv-group-" + tid, Mode: domainchat.ModeGroup, ProjectID: pid, ThreadID: tid}, nil
}
func (f *fakeWorkbenchBackend) OpenThreadDM(_ context.Context, pid, tid, botID string) (domainchat.Conversation, error) {
	f.openedMode = domainchat.ModeThreadDM
	f.openedDMBot = botID
	return domainchat.Conversation{ID: "conv-dm-" + botID, Mode: domainchat.ModeThreadDM, ProjectID: pid, ThreadID: tid, DMBotID: domainbots.BotID(botID)}, nil
}
func (f *fakeWorkbenchBackend) OpenGlobalHomeChat(_ context.Context, botID string) (domainchat.Conversation, error) {
	f.openedMode = domainchat.ModeGlobalHome
	f.openedDMBot = botID
	return domainchat.Conversation{ID: "conv-home-" + botID, Mode: domainchat.ModeGlobalHome, DMBotID: domainbots.BotID(botID)}, nil
}
func (f *fakeWorkbenchBackend) ListChatMessages(context.Context, string, int64, int) ([]domainchat.Message, error) {
	return f.messages, nil
}
func (f *fakeWorkbenchBackend) GetThreadChatSettings(context.Context, string, string) (domainchat.ThreadSettings, error) {
	return domainchat.ThreadSettings{Paused: f.threadPaused}, nil
}
func (f *fakeWorkbenchBackend) SendChatMessage(_ context.Context, _ string, req appchat.SendMessageRequest) (appchat.SendMessageResult, error) {
	f.sentMessages = append(f.sentMessages, req.Content)
	msg := domainchat.Message{ID: "m-new", AuthorKind: domainchat.AuthorHuman, AuthorID: req.AuthorID, Content: req.Content, CreatedAt: time.Now()}
	f.messages = append(f.messages, msg)
	return appchat.SendMessageResult{UserMessage: &msg}, nil
}
func (f *fakeWorkbenchBackend) PauseThreadChat(context.Context, string, string, string, bool) error {
	f.threadPaused = true
	return nil
}
func (f *fakeWorkbenchBackend) ResumeThreadChat(context.Context, string, string) (domainchat.ThreadSettings, error) {
	f.threadPaused = false
	return domainchat.ThreadSettings{Paused: false}, nil
}
func (f *fakeWorkbenchBackend) PauseGlobalChat(context.Context, string, bool) (appchat.GlobalPauseState, error) {
	f.globalPaused = true
	return appchat.GlobalPauseState{Paused: true}, nil
}
func (f *fakeWorkbenchBackend) ResumeGlobalChat(context.Context) (appchat.GlobalPauseState, error) {
	f.globalPaused = false
	return appchat.GlobalPauseState{Paused: false}, nil
}
func (f *fakeWorkbenchBackend) ListApprovals(context.Context, domainapprovals.ApprovalFilter) ([]domainapprovals.ApprovalCard, error) {
	return f.approvals, nil
}
func (f *fakeWorkbenchBackend) ApproveCard(_ context.Context, req appapprovals.ApproveRequest) (appapprovals.ResolveResult, error) {
	f.approvedIDs = append(f.approvedIDs, req.ApprovalID)
	f.approvals = nil
	return appapprovals.ResolveResult{Card: domainapprovals.ApprovalCard{ID: req.ApprovalID, Status: domainapprovals.StatusExecuted}}, nil
}
func (f *fakeWorkbenchBackend) DismissCard(_ context.Context, req appapprovals.DismissRequest) (appapprovals.ResolveResult, error) {
	f.dismissedIDs = append(f.dismissedIDs, req.ApprovalID)
	f.approvals = nil
	return appapprovals.ResolveResult{Card: domainapprovals.ApprovalCard{ID: req.ApprovalID, Status: domainapprovals.StatusDismissed}}, nil
}
func (f *fakeWorkbenchBackend) ListNotifications(context.Context, domainapprovals.NotificationFilter) ([]domainapprovals.Notification, error) {
	return nil, nil
}
func (f *fakeWorkbenchBackend) ListTodos(context.Context, string, string) ([]projectstate.Todo, error) {
	return f.todos, nil
}
func (f *fakeWorkbenchBackend) ListHandovers(context.Context, string, string, int) ([]projectstate.Handover, error) {
	return []projectstate.Handover{{Summary: "Tests green", NextStep: "Open PR"}}, nil
}
func (f *fakeWorkbenchBackend) ListCachedPullRequests(context.Context, string, string) ([]projectstate.PullRequestCache, error) {
	return nil, nil
}
func (f *fakeWorkbenchBackend) ListVerifications(context.Context, string, string) ([]projectstate.VerificationRun, error) {
	return nil, nil
}
func (f *fakeWorkbenchBackend) SubscribeEvents(context.Context, daemonclient.SubscribeOptions) (EventStreamPort, error) {
	return f.stream, nil
}
func (f *fakeWorkbenchBackend) Close() {}

func execBatch(m *WorkbenchModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			execBatch(m, sub)
		}
		return
	}
	_, next := m.Update(msg)
	if next != nil {
		// Avoid blocking forever on WS Next() or spinner Tick() in pure unit steps.
		switch msg.(type) {
		case wsConnectedMsg, wsEnvelopeMsg:
			return
		}
		// Run one level of follow-up HTTP loads.
		execOne(m, next)
	}
}

func execOne(m *WorkbenchModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			execOne(m, sub)
		}
		return
	}
	_, _ = m.Update(msg)
}

func TestDecideEventRefresh(t *testing.T) {
	if !DecideEventRefresh(domaindaemon.KindStreamResyncRequired).FullResync {
		t.Fatal("expected FullResync on stream.resync_required")
	}
	if !DecideEventRefresh("chat.message_created").ReloadChat {
		t.Fatal("expected ReloadChat on chat.message_created")
	}
	if plan := DecideEventRefresh("approval.created"); !plan.ReloadApproval || !plan.ReloadChat {
		t.Fatalf("expected ReloadApproval+ReloadChat on approval.created, got %+v", plan)
	}
	if !DecideEventRefresh("workbench.todo_updated").ReloadTodos {
		t.Fatal("expected ReloadTodos on workbench.todo_updated")
	}
}

func TestWorkbenchKeybindingsMentionsApprovalsAndPause(t *testing.T) {
	backend := &fakeWorkbenchBackend{
		projects: []domaindaemon.CatalogEntryDTO{
			{Project: domaindaemon.ProjectDTO{ID: "proj-1", Name: "conduit-go"}},
		},
		bots: []domainbots.EffectiveBotProfile{
			{ID: "coder", Name: "Coder"},
			{ID: "reviewer", Name: "Reviewer"},
		},
		threads: []domainthreads.Thread{
			{ID: "thr-1", ProjectID: "proj-1", Kind: domainthreads.ThreadKindTask, Title: "CON-21 TUI", Status: domainthreads.ThreadStatusActive},
		},
		approvals: []domainapprovals.ApprovalCard{
			{ID: "apr-1", BotID: "reviewer", ToolName: "conduit_pr_comment", Summary: "Post review comment", BindingHash: "sha256:abc", Version: 1, Status: domainapprovals.StatusPending},
		},
		todos: []projectstate.Todo{
			{ID: "td-1", Title: "Wire TUI to daemon", Status: projectstate.TodoInProgress, OwnerBotID: "coder"},
		},
		stream: &fakeEventStream{ch: make(chan domaindaemon.Envelope, 4), instID: "daemon-test"},
	}

	m := NewWorkbench(context.Background(), backend)
	defer m.Close()

	// Hydrate initial state.
	execBatch(m, m.loadBootstrapCmd())
	if m.ActiveConversation() == nil || m.ActiveConversation().ID != "conv-group-thr-1" {
		t.Fatalf("expected default group conversation for thr-1, got %+v", m.ActiveConversation())
	}

	// Render wide & narrow views to verify no panics and expected headings.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	wide := ansi.Strip(m.View().Content)
	if !strings.Contains(wide, "CONDUIT") || !strings.Contains(wide, "conduit-go") || !strings.Contains(wide, "Post review comment") {
		t.Fatalf("wide view missing expected elements:\n%s", wide)
	}

	// Switch to TODOs tab and verify TODO renders.
	m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	todosView := ansi.Strip(m.View().Content)
	if !strings.Contains(todosView, "Wire TUI to daemon") {
		t.Fatalf("expected TODO item in inspector view:\n%s", todosView)
	}

	// Compose a message with @mention Tab autocomplete and submit.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	m.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: 'h', Text: "hi"})
	_, sendCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	execBatch(m, sendCmd)
	if len(backend.sentMessages) != 1 || backend.sentMessages[0] != "@reviewer hi" {
		t.Fatalf("sentMessages = %+v, want [@reviewer hi]", backend.sentMessages)
	}

	// Toggle Thread Private DM with 'd'.
	_, dmCmd := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	execBatch(m, dmCmd)
	if backend.openedMode != domainchat.ModeThreadDM || backend.openedDMBot != "coder" {
		t.Fatalf("expected Thread DM with coder, got mode=%s bot=%s", backend.openedMode, backend.openedDMBot)
	}

	// Approve pending card with 'y'.
	_, aprCmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	execBatch(m, aprCmd)
	if len(backend.approvedIDs) != 1 || backend.approvedIDs[0] != "apr-1" {
		t.Fatalf("approvedIDs = %+v, want [apr-1]", backend.approvedIDs)
	}

	// Toggle thread Pause Bots ('p') and Global Pause ('P').
	_, pauseCmd := m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	execBatch(m, pauseCmd)
	if !m.ThreadPaused() || !backend.threadPaused {
		t.Fatalf("expected thread bots paused")
	}
	_, globalPauseCmd := m.Update(tea.KeyPressMsg{Code: 'P', Text: "P"})
	execBatch(m, globalPauseCmd)
	if !m.GlobalPaused() || !backend.globalPaused {
		t.Fatalf("expected global bots paused")
	}

	// Narrow terminal fallback + help overlay.
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	help := ansi.Strip(m.View().Content)
	if !strings.Contains(help, "Keyboard Shortcuts") {
		t.Fatalf("expected help overlay, got:\n%s", help)
	}
}
