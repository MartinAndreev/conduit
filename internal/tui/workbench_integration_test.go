package tui_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	workspacecmds "github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/tui"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

type testDaemonLocker struct{ paths lock.Paths }

func (l testDaemonLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

type noopApprovalExecutor struct {
	executed []string
}

func (e *noopApprovalExecutor) ExecuteApprovedAction(_ context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
	e.executed = append(e.executed, card.ID)
	return domainapprovals.ActionExecutionResult{
		Summary:    "Approved from TUI",
		OutputJSON: `{"ok":true}`,
	}, nil
}

// TestSimultaneousTUIAndGUILiveSyncAgainstSingleDaemon verifies CON-21's core
// acceptance criterion: both the lightweight TUI and a simulated Desktop GUI
// client connect to the same live Go daemon over HTTP+WS and stay synchronized
// across chat messages, Pause Bots, TODOs, and 1-click approval cards.
func TestSimultaneousTUIAndGUILiveSyncAgainstSingleDaemon(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir, err := os.MkdirTemp(testtemp.Root(), "cnd-tui-*")
	if err != nil {
		homeDir = t.TempDir()
	} else {
		t.Cleanup(func() { _ = os.RemoveAll(homeDir) })
	}

	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("resolve paths: %v", err)
	}
	if err := os.MkdirAll(paths.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}

	store, err := turso.Open(ctx, filepath.Join(paths.DataDir, "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	projectsSvc := projects.Service{
		Repository:  catalog.Store{Path: filepath.Join(paths.DataDir, "catalog.db")},
		Directories: projectinfra.Directories{},
	}
	repoDir := filepath.Join(homeDir, "demo-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	regOut, err := projectsSvc.RegisterLocalProject(ctx, repoDir, homeDir)
	if err != nil {
		t.Fatalf("register project: %v", err)
	}
	projectID := string(regOut.Project.ID)

	var daemonSvc *appdaemon.Service
	publishLive := func(kind string, payload any) {
		if daemonSvc != nil {
			_, _ = daemonSvc.Bus().Publish(kind, payload)
		}
	}

	botsSvc := appbots.Service{
		Local:       botsinfra.NewLocalStore(paths.DataDir),
		Repo:        botsinfra.RepoLoader{},
		History:     store.BotMemoryHistory(),
		Trust:       store.BotTrust(),
		PublishLive: publishLive,
	}
	threadsSvc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		Git:           worktreeinfra.GitAdapter{},
		DataDir:       paths.DataDir,
		PublishLive:   publishLive,
	})
	chatSvc := appchat.NewService(appchat.Service{
		Store:          store.Chat(),
		Blobs:          chatinfra.NewAttachmentStore(paths.DataDir),
		Bots:           botsSvc,
		Worktrees:      threadsSvc,
		ApprovalsStore: store.Approvals(),
		PublishLive:    publishLive,
	})
	approvalExec := &noopApprovalExecutor{}
	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register("conduit_pr_comment", approvalExec)
	approvalsSvc := &appapprovals.Service{
		Store:       store.Approvals(),
		Executor:    execReg,
		ChatCards:   chatSvc,
		PublishLive: publishLive,
	}
	wbSvc := appworkspace.NewWorkbench(appworkspace.Config{
		FS:            workspaceinfra.FSAdapter{},
		Git:           workspaceinfra.GitDiffAdapter{},
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
		Telemetry:     store.Telemetry(),
		CrossLinks:    store.CrossLinks(),
		StateService: projectstatesvc.Service{
			Todos:         store.Todos(),
			Handovers:     store.Handovers(),
			Notes:         store.Notes(),
			Verifications: store.Verifications(),
			Telemetry:     store.Telemetry(),
			WorktreeCache: store.WorktreeCache(),
			CrossLinks:    store.CrossLinks(),
		},
		PublishLive: publishLive,
	})

	daemonSvc, err = appdaemon.New(appdaemon.Config{
		Locker:    testDaemonLocker{paths: paths},
		Projects:  projectsSvc,
		Bots:      botsSvc,
		Chat:      chatSvc,
		Approvals: approvalsSvc,
		Threads:   threadsSvc,
		Workbench: wbSvc,
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	srv := httpapi.NewServer(daemonSvc, httpapi.Options{})
	info, err := daemonSvc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	defer func() { _ = daemonSvc.Shutdown(context.Background()) }()

	// Seed a thread, a TODO item, and a pending approval card via daemon services.
	thDetail, err := threadsSvc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: projectID,
		Kind:      domainthreads.ThreadKindFree,
		Title:     "Shared Thread",
	})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}
	threadID := thDetail.Thread.ID

	if _, err := wbSvc.Commands.Todos.CreateTodo(ctx, workspacecmds.CreateTodoCommand{
		ProjectID:  projectID,
		ThreadID:   threadID,
		Title:      "Verify live sync",
		OwnerBotID: "coder",
	}); err != nil {
		t.Fatalf("create todo: %v", err)
	}

	argsJSON, _ := json.Marshal(map[string]any{"provider": "github", "pr_id": "42", "body": "LGTM"})
	bindingHash := domainmcp.ComputeApprovalBindingHash(domainmcp.ToolPRComment, string(argsJSON), projectID, threadID, "reviewer")
	pending, err := approvalsSvc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         projectID,
		ThreadID:          threadID,
		BotID:             "reviewer",
		ToolName:          domainmcp.ToolPRComment,
		CanonicalArgsJSON: string(argsJSON),
		BindingHash:       bindingHash,
		AgentRationale:    "Comment on PR #42",
	})
	if err != nil {
		t.Fatalf("request approval: %v", err)
	}
	approvalID := pending.ApprovalID

	// Client 1: Simulated Desktop GUI client (loopback HTTP + WS ticket).
	guiClient, err := daemonclient.New(info, daemonclient.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("new gui client: %v", err)
	}
	defer guiClient.Close()
	guiStream, err := guiClient.SubscribeEvents(ctx, daemonclient.SubscribeOptions{UseTicket: true})
	if err != nil {
		t.Fatalf("gui subscribe events: %v", err)
	}
	defer guiStream.Close()

	// Client 2: Lightweight TUI connected to the SAME daemon (Unix socket preferred).
	tuiClient, err := daemonclient.Discover(ctx, paths.DescriptorFile, daemonclient.Options{PreferUnixSocket: true})
	if err != nil {
		t.Fatalf("discover daemon for tui: %v", err)
	}
	defer tuiClient.Close()

	model := tui.NewWorkbench(ctx, tui.NewDaemonBackend(tuiClient))
	defer model.Close()

	// Drive initial bootstrap & WS connection synchronously.
	runCmds := func(cmd tea.Cmd) {
		var queue []tea.Cmd
		if cmd != nil {
			queue = append(queue, cmd)
		}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			msg := cur()
			if msg == nil {
				continue
			}
			if batch, ok := msg.(tea.BatchMsg); ok {
				queue = append(queue, batch...)
				continue
			}
			_, next := model.Update(msg)
			if next != nil {
				// Don't recurse into blocking Next() or spinner.Tick().
				switch msg.(type) {
				case tea.KeyPressMsg:
					queue = append(queue, next)
				default:
					// Check if it's a one-shot load follow-up by running non-blocking types.
					if _, isTick := msg.(struct{}); !isTick {
						queue = append(queue, next)
					}
				}
			}
		}
	}

	// Open TUI WS stream manually to deterministically assert live event delivery.
	tuiStream, err := tuiClient.SubscribeEvents(ctx, daemonclient.SubscribeOptions{})
	if err != nil {
		t.Fatalf("tui subscribe events: %v", err)
	}
	defer tuiStream.Close()

	// Bootstrap TUI from daemon HTTP API (bypassing blocking Init() WS read loop).
	// Trigger manual refresh via 'r' which executes bootstrap + conversation + inspector.
	_, refreshCmd := model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	runCmds(refreshCmd)

	if directTodos, tdErr := guiClient.ListTodos(ctx, projectID, threadID); tdErr != nil || len(directTodos) != 1 {
		t.Fatalf("direct ListTodos = (%+v, %v), want 1", directTodos, tdErr)
	}
	if len(model.Todos()) != 1 || model.Todos()[0].Title != "Verify live sync" {
		t.Fatalf("TUI todos = %+v (conv=%+v), want [Verify live sync]", model.Todos(), model.ActiveConversation())
	}
	if len(model.Approvals()) != 1 || model.Approvals()[0].ID != approvalID {
		t.Fatalf("TUI approvals = %+v, want [%s]", model.Approvals(), approvalID)
	}

	// 1. Desktop GUI sends a chat message -> TUI receives WS event and updates live!
	guiConv, err := guiClient.OpenGroupChat(ctx, projectID, threadID)
	if err != nil {
		t.Fatalf("gui open group chat: %v", err)
	}
	if _, err := guiClient.SendChatMessage(ctx, guiConv.ID, appchat.SendMessageRequest{
		AuthorID: "human-gui",
		Content:  "Hello from Desktop GUI",
	}); err != nil {
		t.Fatalf("gui send message: %v", err)
	}

	// Wait for TUI's real WS stream to receive chat.message_created.
	waitEvent(t, ctx, tuiStream, "chat.message_created")
	// Refresh TUI messages as handleEnvelope does on chat.* event.
	_, r2 := model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	runCmds(r2)

	foundGUIMsg := false
	for _, msg := range model.Messages() {
		if msg.Content == "Hello from Desktop GUI" {
			foundGUIMsg = true
		}
	}
	if !foundGUIMsg {
		t.Fatalf("TUI did not sync GUI chat message; messages=%+v", model.Messages())
	}

	// 2. TUI approves pending approval card ('y') -> Daemon executes & GUI sees live update!
	_, aprCmd := model.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	runCmds(aprCmd)

	waitEvent(t, ctx, guiStream, appapprovals.EventApprovalUpdated)
	guiCard, err := guiClient.GetApproval(ctx, approvalID)
	if err != nil {
		t.Fatalf("gui get approval: %v", err)
	}
	if guiCard.Status != domainapprovals.StatusExecuted {
		t.Fatalf("GUI saw approval status = %q, want executed", guiCard.Status)
	}
	if len(model.Approvals()) != 0 {
		t.Fatalf("TUI pending approvals should be empty after approval, got %d", len(model.Approvals()))
	}

	// 3. TUI toggles Pause Thread Bots ('p') -> GUI sees thread paused identically!
	_, pauseCmd := model.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	runCmds(pauseCmd)
	if !model.ThreadPaused() {
		t.Fatal("expected TUI ThreadPaused == true")
	}
	guiSettings, err := guiClient.GetThreadChatSettings(ctx, projectID, threadID)
	if err != nil {
		t.Fatalf("gui get chat settings: %v", err)
	}
	if !guiSettings.Paused {
		t.Fatal("GUI did not observe thread pause triggered by TUI")
	}
}

func waitEvent(t *testing.T, ctx context.Context, stream *daemonclient.EventStream, wantKind string) domaindaemon.Envelope {
	t.Helper()
	deadlineCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		env, err := stream.Next(deadlineCtx)
		if err != nil {
			t.Fatalf("timed out waiting for WS event %q: %v", wantKind, err)
		}
		if env.Kind == wantKind {
			return env
		}
	}
}
