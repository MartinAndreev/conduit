package assistant_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type fakeBotExecutor struct {
	mu      sync.Mutex
	calls   []domainbots.BotID
	prompts []string
	failBot domainbots.BotID
}

func (f *fakeBotExecutor) RunBotTurn(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req.Bot.ID)
	f.prompts = append(f.prompts, req.Prompt)
	shouldFail := f.failBot == req.Bot.ID
	f.mu.Unlock()
	if shouldFail {
		return appchat.BotTurnResult{}, errors.New("simulated coder failure")
	}
	return appchat.BotTurnResult{
		ReplyText: "Reply from " + req.Bot.Handle + " for: " + req.Prompt,
	}, nil
}

func setupAssistantStack(t *testing.T, clock *time.Time) (*appchat.Service, *appapprovals.Service, *appassistant.Service, *fakeBotExecutor) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	localBots := botsinfra.NewLocalStore(dataDir)
	if err := localBots.WriteLocalMappings(ctx, domainbots.LocalMappingConfig{
		SchemaVersion: domainbots.CurrentMappingSchemaVersion,
		Tiers: map[domainbots.ModelTier]domainbots.LocalMappingEntry{
			domainbots.TierFast:      {HarnessID: configuration.Codex, ModelID: "gpt-5-mini"},
			domainbots.TierBalanced:  {HarnessID: configuration.Codex, ModelID: "gpt-5"},
			domainbots.TierReasoning: {HarnessID: configuration.Codex, ModelID: "gpt-5"},
		},
	}); err != nil {
		t.Fatalf("WriteLocalMappings: %v", err)
	}
	botsSvc := appbots.Service{
		Local:   localBots,
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
	}

	exec := &fakeBotExecutor{}
	nowFn := func() time.Time { return *clock }
	chatSvc := appchat.NewService(appchat.Service{
		Store:          store.Chat(),
		Blobs:          chatinfra.NewAttachmentStore(dataDir),
		Bots:           botsSvc,
		Executor:       exec,
		ApprovalsStore: store.Approvals(),
		DeferredStore:  store.Assistant(),
		Now:            nowFn,
	})
	approvalsSvc := &appapprovals.Service{
		Store:     store.Approvals(),
		Executor:  domainapprovals.NewExecutorRegistry(),
		ChatCards: chatSvc,
		Now:       nowFn,
	}
	assistantSvc := appassistant.NewService(appassistant.Config{
		Store:         store.Assistant(),
		Chat:          chatSvc.AssistantOrchestrator(),
		Notifications: approvalsSvc,
		Now:           nowFn,
	})
	chatSvc.OnBotTurnFinished = func(hookCtx context.Context, projectID, threadID string, botID domainbots.BotID, success bool, errText string) {
		_, _ = assistantSvc.OnBotTurnCompleted(hookCtx, appassistant.BotTurnOutcome{
			ProjectID: projectID,
			ThreadID:  threadID,
			BotID:     botID,
			Success:   success,
			ErrorText: errText,
		})
	}
	chatSvc.OnThreadResumed = func(hookCtx context.Context, projectID, threadID string) {
		_, _ = assistantSvc.OnThreadResumed(hookCtx, projectID, threadID)
	}
	chatSvc.OnGlobalResumed = func(hookCtx context.Context) {
		_, _ = assistantSvc.OnGlobalResumed(hookCtx)
	}
	t.Cleanup(func() {
		_ = assistantSvc.Shutdown(context.Background())
		_ = chatSvc.Shutdown(context.Background())
	})
	return chatSvc, approvalsSvc, assistantSvc, exec
}

func TestDeferredTaskAfterBotTurnRunsReviewerWhenCoderFinishes(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	chatSvc, approvalsSvc, assistantSvc, exec := setupAssistantStack(t, &now)

	groupConv, err := chatSvc.OpenGroupChat(ctx, "proj-1", "thread-1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	// Defer: "after @coder finishes, run @reviewer".
	task, err := assistantSvc.DeferTask(ctx, appassistant.DeferTaskRequest{
		ProjectID:        "proj-1",
		ThreadID:         "thread-1",
		RequestedByActor: domainassistant.ActorBot,
		RequestedByID:    "assistant",
		TriggerKind:      domainassistant.TriggerAfterBotTurn,
		TriggerBotID:     "coder",
		TargetBotID:      "reviewer",
		Prompt:           "Review the auth refactor changes",
	})
	if err != nil {
		t.Fatalf("DeferTask: %v", err)
	}

	// Send human message to @coder; once @coder finishes, @reviewer must trigger automatically.
	if _, err := chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		AuthorID:       "martin",
		Content:        "@coder implement auth refactor",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := assistantSvc.WaitIdle(waitCtx); err != nil {
		t.Fatalf("WaitIdle: %v", err)
	}

	updated, err := assistantSvc.GetDeferredTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetDeferredTask: %v", err)
	}
	if updated.Status != domainassistant.StatusCompleted || updated.ResultMessageID == "" {
		t.Fatalf("expected completed deferred task with result message, got %+v", updated)
	}

	exec.mu.Lock()
	calls := append([]domainbots.BotID(nil), exec.calls...)
	exec.mu.Unlock()
	if len(calls) != 2 || calls[0] != "coder" || calls[1] != "reviewer" {
		t.Fatalf("expected coder then reviewer execution, got %v", calls)
	}

	notifs, err := approvalsSvc.ListNotifications(ctx, domainapprovals.NotificationFilter{ProjectID: "proj-1"})
	if err != nil || len(notifs) == 0 || notifs[0].Kind != domainapprovals.NotificationDeferredTaskTriggered {
		t.Fatalf("expected deferred_task_triggered notification, got (%+v, %v)", notifs, err)
	}
}

func TestDeferredTaskCancelsOnTriggerFailureAndHoldsDuringPause(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	chatSvc, approvalsSvc, assistantSvc, exec := setupAssistantStack(t, &now)

	groupConv, err := chatSvc.OpenGroupChat(ctx, "proj-1", "thread-fail")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	taskFail, err := assistantSvc.DeferTask(ctx, appassistant.DeferTaskRequest{
		ProjectID:    "proj-1",
		ThreadID:     "thread-fail",
		TriggerKind:  domainassistant.TriggerAfterBotTurn,
		TriggerBotID: "coder",
		TargetBotID:  "reviewer",
		Prompt:       "Review after coder",
	})
	if err != nil {
		t.Fatalf("DeferTask: %v", err)
	}
	exec.mu.Lock()
	exec.failBot = "coder"
	exec.mu.Unlock()

	// @coder turn fails -> dependent deferred task must cancel + notify, @reviewer must NOT run.
	_, _ = chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		AuthorID:       "martin",
		Content:        "@coder break build",
	})
	gotFail, err := assistantSvc.GetDeferredTask(ctx, taskFail.ID)
	if err != nil || gotFail.Status != domainassistant.StatusCancelled {
		t.Fatalf("expected cancelled task on trigger bot failure, got (%+v, %v)", gotFail, err)
	}
	notifs, _ := approvalsSvc.ListNotifications(ctx, domainapprovals.NotificationFilter{ProjectID: "proj-1", ThreadID: "thread-fail"})
	if len(notifs) == 0 || notifs[0].Kind != domainapprovals.NotificationDeferredTaskFailed {
		t.Fatalf("expected deferred_task_failed notification, got %+v", notifs)
	}

	// Now test at_time holding during pause and firing on ResumeThread!
	exec.mu.Lock()
	exec.failBot = ""
	exec.calls = nil
	exec.mu.Unlock()

	runAt := now.Add(2 * time.Minute)
	timedTask, err := assistantSvc.DeferTask(ctx, appassistant.DeferTaskRequest{
		ProjectID:   "proj-1",
		ThreadID:    "thread-pause",
		TriggerKind: domainassistant.TriggerAtTime,
		RunAt:       &runAt,
		TargetBotID: "tester",
		Prompt:      "Run nightly smoke tests",
	})
	if err != nil {
		t.Fatalf("DeferTask at_time: %v", err)
	}

	// Pause thread before run_at arrives.
	if _, _, err := assistantSvc.PauseThread(ctx, "proj-1", "thread-pause", "user investigating", false); err != nil {
		t.Fatalf("PauseThread: %v", err)
	}

	// Advance clock past run_at and poll -> must transition to waiting_resume (NOT dispatch!).
	now = now.Add(5 * time.Minute)
	if _, err := assistantSvc.ProcessDueTimedTasks(ctx); err != nil {
		t.Fatalf("ProcessDueTimedTasks: %v", err)
	}
	held, err := assistantSvc.GetDeferredTask(ctx, timedTask.ID)
	if err != nil || held.Status != domainassistant.StatusWaitingResume {
		t.Fatalf("expected waiting_resume while paused, got (%+v, %v)", held, err)
	}

	// ResumeThread -> waiting_resume task immediately dispatches @tester!
	if _, err := chatSvc.ResumeThread(ctx, "proj-1", "thread-pause"); err != nil {
		t.Fatalf("ResumeThread: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := assistantSvc.WaitIdle(waitCtx); err != nil {
		t.Fatalf("WaitIdle: %v", err)
	}
	doneTask, err := assistantSvc.GetDeferredTask(ctx, timedTask.ID)
	if err != nil || doneTask.Status != domainassistant.StatusCompleted {
		t.Fatalf("expected completed task after ResumeThread, got (%+v, %v)", doneTask, err)
	}
}

func TestAssistantSummarizeThreadExcludesPrivateDM(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	chatSvc, _, assistantSvc, _ := setupAssistantStack(t, &now)

	groupConv, _ := chatSvc.OpenGroupChat(ctx, "proj-1", "thread-sum")
	dmConv, _ := chatSvc.OpenThreadDM(ctx, "proj-1", "thread-sum", "architect")

	_, _ = chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		AuthorID:       "martin",
		Content:        "@coder Public architecture decision: use Turso v6",
	})
	_, _ = chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		AuthorID:       "martin",
		Content:        "PRIVATE_DM_SECRET_NOTE_DO_NOT_LEAK",
	})

	sum, err := assistantSvc.SummarizeThread(ctx, "proj-1", "thread-sum", 20)
	if err != nil {
		t.Fatalf("SummarizeThread: %v", err)
	}
	if !strings.Contains(sum.Summary, "Turso v6") {
		t.Fatalf("expected group message in summary, got %q", sum.Summary)
	}
	if strings.Contains(sum.Summary, "PRIVATE_DM_SECRET_NOTE_DO_NOT_LEAK") {
		t.Fatalf("Thread Private DM leaked into @assistant summary: %q", sum.Summary)
	}
}
