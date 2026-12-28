package schedules

import (
	"context"
	"fmt"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	apppr "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domain "github.com/MartinAndreev/conduit/internal/schedules"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

// ThreadProvisionPort creates dedicated Automation threads and isolated worktrees.
type ThreadProvisionPort interface {
	CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error)
}

// ChatDispatchPort opens conversations and dispatches scheduled prompts to target bots.
type ChatDispatchPort interface {
	OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error)
	OpenGlobalHomeChat(ctx context.Context, rawBotID string) (domainchat.Conversation, error)
	SendMessage(ctx context.Context, req appchat.SendMessageRequest) (appchat.SendMessageResult, error)
}

// DraftPRPort creates/updates Draft PRs from isolated automation worktrees (never merges).
type DraftPRPort interface {
	CreateOrUpdatePullRequest(ctx context.Context, req apppr.CreateOrUpdatePRRequest) (apppr.PullRequestDetail, error)
}

// DaemonExecutor implements Executor by dispatching scheduled tasks into Conduit's
// real Threads, Chat, and Draft PR services with strict worktree isolation.
type DaemonExecutor struct {
	Threads ThreadProvisionPort
	Chat    ChatDispatchPort
	PRs     DraftPRPort
}

var _ Executor = (*DaemonExecutor)(nil)

// ExecuteReadOnlyDigest runs a Read-only / Digest schedule in either the target
// project thread (or a dedicated "[Automation]" thread) or the bot's Global Home Chat.
func (e *DaemonExecutor) ExecuteReadOnlyDigest(ctx context.Context, req RunExecutionRequest) (RunExecutionResult, error) {
	if e.Chat == nil {
		return RunExecutionResult{}, fmt.Errorf("chat service is unavailable for digest schedule")
	}
	task := req.Task
	botID := strings.TrimPrefix(strings.TrimSpace(task.TargetBotID), "@")
	if botID == "" {
		botID = "assistant"
	}

	var conv domainchat.Conversation
	var threadID string
	var err error

	if task.Scope == domain.ScopeGlobal || strings.TrimSpace(task.ProjectID) == "" {
		conv, err = e.Chat.OpenGlobalHomeChat(ctx, botID)
		if err != nil {
			return RunExecutionResult{}, fmt.Errorf("open global home chat for @%s: %w", botID, err)
		}
	} else {
		threadID = strings.TrimSpace(task.TargetThreadID)
		if threadID == "" && e.Threads != nil {
			detail, terr := e.Threads.CreateThread(ctx, appthreads.CreateThreadRequest{
				ProjectID: task.ProjectID,
				Kind:      domainthreads.ThreadKindFree,
				Title:     "[Automation Digest] " + task.Name,
			})
			if terr != nil {
				return RunExecutionResult{}, fmt.Errorf("create automation digest thread: %w", terr)
			}
			threadID = detail.Thread.ID
		}
		if threadID == "" {
			return RunExecutionResult{}, fmt.Errorf("no target thread available for project digest schedule")
		}
		conv, err = e.Chat.OpenGroupChat(ctx, task.ProjectID, threadID)
		if err != nil {
			return RunExecutionResult{}, fmt.Errorf("open automation digest chat: %w", err)
		}
	}

	promptText := fmt.Sprintf(
		"@%s [Scheduled Read-Only Digest: %s]\nDo NOT modify repository files or create commits. Produce a concise digest for the following request:\n\n%s",
		botID,
		task.Name,
		task.Prompt,
	)
	sent, err := e.Chat.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        promptText,
		AuthorID:       "scheduler",
		Origin:         appchat.OriginSchedule,
	})
	if err != nil {
		return RunExecutionResult{ThreadID: threadID}, fmt.Errorf("dispatch digest message: %w", err)
	}
	summary := fmt.Sprintf("Dispatched read-only digest to @%s (%d bot reply/replies)", botID, len(sent.BotMessages))
	if len(sent.BotMessages) > 0 && strings.TrimSpace(sent.BotMessages[0].Content) != "" {
		summary = strings.TrimSpace(sent.BotMessages[0].Content)
	}
	return RunExecutionResult{
		ThreadID: threadID,
		Summary:  summary,
	}, nil
}

// ExecuteActionWorktree creates a brand-new dedicated Automation thread and
// isolated worktree (never touching any existing user worktree), runs the target
// bot inside that isolated worktree, and stops at a Draft PR (never merges).
func (e *DaemonExecutor) ExecuteActionWorktree(ctx context.Context, req RunExecutionRequest) (RunExecutionResult, error) {
	if e.Threads == nil || e.Chat == nil {
		return RunExecutionResult{}, fmt.Errorf("threads and chat services are required for action_worktree schedule")
	}
	task := req.Task
	if strings.TrimSpace(task.ProjectID) == "" {
		return RunExecutionResult{}, fmt.Errorf("action_worktree schedule requires a project_id")
	}
	botID := strings.TrimPrefix(strings.TrimSpace(task.TargetBotID), "@")
	if botID == "" {
		botID = "coder"
	}

	// Provision a brand-new task thread with its own fresh isolated worktree.
	// Existing user threads and active worktrees are strictly untouched.
	shortRun := req.RunID
	if len(shortRun) > 10 {
		shortRun = shortRun[len(shortRun)-10:]
	}
	detail, err := e.Threads.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: task.ProjectID,
		Kind:      domainthreads.ThreadKindTask,
		Title:     fmt.Sprintf("[Automation] %s (%s)", task.Name, shortRun),
	})
	if err != nil {
		return RunExecutionResult{}, fmt.Errorf("provision isolated automation worktree: %w", err)
	}
	threadID := detail.Thread.ID
	worktreeID := detail.Thread.IntegrationWorktreeID
	if worktreeID == "" {
		return RunExecutionResult{ThreadID: threadID}, fmt.Errorf("isolated automation worktree was not provisioned; refusing to run action schedule without isolation")
	}

	conv, err := e.Chat.OpenGroupChat(ctx, task.ProjectID, threadID)
	if err != nil {
		return RunExecutionResult{ThreadID: threadID, WorktreeID: worktreeID}, fmt.Errorf("open automation chat: %w", err)
	}

	promptText := fmt.Sprintf(
		"@%s [Scheduled Action Run: %s | Isolated Worktree: %s]\nWork strictly inside this isolated worktree. Run verification checks and stop at Draft PR / human review (NEVER merge):\n\n%s",
		botID,
		task.Name,
		worktreeID,
		task.Prompt,
	)
	sent, err := e.Chat.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        promptText,
		AuthorID:       "scheduler",
		Origin:         appchat.OriginSchedule,
	})
	if err != nil {
		return RunExecutionResult{ThreadID: threadID, WorktreeID: worktreeID}, fmt.Errorf("dispatch action schedule: %w", err)
	}

	draftPRURL := ""
	if e.PRs != nil {
		body := fmt.Sprintf("Automated Draft PR created by scheduled task **%s** (`%s`).\n\nRequires human review and explicit human merge.", task.Name, req.RunID)
		if prRes, perr := e.PRs.CreateOrUpdatePullRequest(ctx, apppr.CreateOrUpdatePRRequest{
			ProjectID:  task.ProjectID,
			ThreadID:   threadID,
			WorktreeID: worktreeID,
			Title:      "[Automation] " + task.Name,
			Body:       &body,
			Draft:      true,
		}); perr == nil && prRes.PR.URL != "" {
			draftPRURL = prRes.PR.URL
		}
	}

	summary := fmt.Sprintf("Ran isolated worktree %s with @%s", worktreeID, botID)
	if draftPRURL != "" {
		summary += " -> Draft PR " + draftPRURL
	} else if len(sent.BotMessages) > 0 && strings.TrimSpace(sent.BotMessages[0].Content) != "" {
		summary = strings.TrimSpace(sent.BotMessages[0].Content)
	}
	return RunExecutionResult{
		ThreadID:   threadID,
		WorktreeID: worktreeID,
		DraftPRURL: draftPRURL,
		Summary:    summary,
	}, nil
}
