package automations

import (
	"context"
	"fmt"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domain "github.com/MartinAndreev/conduit/internal/automations"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

// ThreadProvisionPort provisions isolated worktree threads for action_worktree
// automations without ever touching active user worktrees.
type ThreadProvisionPort interface {
	CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error)
}

// ChatDispatchPort opens group or global bot chats and dispatches prompts.
type ChatDispatchPort interface {
	OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error)
	OpenGlobalHomeChat(ctx context.Context, rawBotID string) (domainchat.Conversation, error)
	SendMessage(ctx context.Context, req appchat.SendMessageRequest) (appchat.SendMessageResult, error)
}

// DaemonExecutor executes CON-20 event-driven automations against Conduit's
// Threads and Chat services while preserving worktree isolation and human-only merge.
type DaemonExecutor struct {
	Threads ThreadProvisionPort
	Chat    ChatDispatchPort
}

var _ Executor = (*DaemonExecutor)(nil)

func (e *DaemonExecutor) ExecuteRule(ctx context.Context, req ExecuteRuleRequest) (ExecuteRuleResult, error) {
	if e.Chat == nil {
		return ExecuteRuleResult{}, fmt.Errorf("chat service is unavailable for automation execution")
	}

	if req.Rule.ActionKind == domain.ActionNotifyThread {
		return e.executeNotify(ctx, req)
	}
	return e.executeBotTurn(ctx, req)
}

func (e *DaemonExecutor) executeNotify(ctx context.Context, req ExecuteRuleRequest) (ExecuteRuleResult, error) {
	projectID := strings.TrimSpace(firstNonEmpty(req.Event.ProjectID, req.Rule.ProjectID))
	threadID := strings.TrimSpace(req.Event.ThreadID)
	if projectID == "" || threadID == "" {
		return ExecuteRuleResult{
			Summary: fmt.Sprintf("Recorded notification for rule %q: %s", req.Rule.Name, req.Prompt),
		}, nil
	}
	conv, err := e.Chat.OpenGroupChat(ctx, projectID, threadID)
	if err != nil {
		return ExecuteRuleResult{ThreadID: threadID}, fmt.Errorf("open thread chat for automation notice: %w", err)
	}
	content := fmt.Sprintf("[Automation Notice: %s]\n%s", req.Rule.Name, req.Prompt)
	if _, err := e.Chat.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        content,
		AuthorID:       "automation",
		Origin:         appchat.OriginAutomation,
		ChainDepth:     req.ChainDepth,
	}); err != nil {
		return ExecuteRuleResult{ThreadID: threadID}, fmt.Errorf("send automation notice: %w", err)
	}
	return ExecuteRuleResult{
		ThreadID: threadID,
		Summary:  fmt.Sprintf("Posted automation notice to thread %s", threadID),
	}, nil
}

func (e *DaemonExecutor) executeBotTurn(ctx context.Context, req ExecuteRuleRequest) (ExecuteRuleResult, error) {
	botID := strings.TrimPrefix(strings.TrimSpace(req.TargetBotID), "@")
	if botID == "" {
		botID = "assistant"
	}
	projectID := strings.TrimSpace(firstNonEmpty(req.Event.ProjectID, req.Rule.ProjectID))
	threadID := strings.TrimSpace(req.Event.ThreadID)
	worktreeID := ""

	var (
		conv domainchat.Conversation
		err  error
	)

	// Isolated worktree provisioning: whenever an event rule runs in
	// action_worktree mode (or a board card has no thread yet), provision a
	// fresh task thread + isolated worktree and never mutate existing user worktrees.
	if projectID != "" && (req.Rule.ExecutionMode == domain.ModeActionWorktree || threadID == "") {
		if e.Threads == nil {
			if threadID == "" {
				return ExecuteRuleResult{}, fmt.Errorf("threads service is required to provision an automation worktree")
			}
		} else if req.Rule.ExecutionMode == domain.ModeActionWorktree || threadID == "" {
			kind := domainthreads.ThreadKindFree
			if req.Rule.ExecutionMode == domain.ModeActionWorktree {
				kind = domainthreads.ThreadKindTask
			}
			title := fmt.Sprintf("[Automation] %s", req.Rule.Name)
			if ct := strings.TrimSpace(req.Event.CardTitle); ct != "" {
				title = fmt.Sprintf("[Automation] %s", ct)
			}
			detail, terr := e.Threads.CreateThread(ctx, appthreads.CreateThreadRequest{
				ProjectID: projectID,
				Kind:      kind,
				Title:     title,
			})
			if terr != nil {
				return ExecuteRuleResult{}, fmt.Errorf("provision automation thread/worktree: %w", terr)
			}
			threadID = detail.Thread.ID
			worktreeID = detail.Thread.IntegrationWorktreeID
			if req.Rule.ExecutionMode == domain.ModeActionWorktree && worktreeID == "" {
				return ExecuteRuleResult{ThreadID: threadID}, fmt.Errorf("isolated automation worktree was not provisioned; refusing to run without isolation")
			}
		}
	}

	if projectID == "" || threadID == "" {
		conv, err = e.Chat.OpenGlobalHomeChat(ctx, botID)
		if err != nil {
			return ExecuteRuleResult{}, fmt.Errorf("open global home chat for @%s: %w", botID, err)
		}
	} else {
		conv, err = e.Chat.OpenGroupChat(ctx, projectID, threadID)
		if err != nil {
			return ExecuteRuleResult{ThreadID: threadID, WorktreeID: worktreeID}, fmt.Errorf("open automation chat: %w", err)
		}
	}

	modeInstruction := "Do NOT modify repository files or merge PRs."
	if req.Rule.ExecutionMode == domain.ModeActionWorktree {
		modeInstruction = fmt.Sprintf("Work strictly inside isolated worktree %s. Stop at Draft PR / human review (NEVER merge).", worktreeID)
	}
	content := fmt.Sprintf(
		"@%s [Automation: %s | Trigger: %s | Chain: %d]\n%s\n\n%s",
		botID,
		req.Rule.Name,
		req.Event.TriggerKind,
		req.ChainDepth,
		modeInstruction,
		req.Prompt,
	)

	sent, err := e.Chat.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        content,
		AuthorID:       "automation",
		Origin:         appchat.OriginAutomation,
		ChainDepth:     req.ChainDepth,
	})
	if err != nil {
		return ExecuteRuleResult{ThreadID: threadID, WorktreeID: worktreeID}, fmt.Errorf("dispatch automation turn to @%s: %w", botID, err)
	}
	summary := fmt.Sprintf("Triggered @%s via rule %q (%d reply/replies)", botID, req.Rule.Name, len(sent.BotMessages))
	if len(sent.BotMessages) > 0 && strings.TrimSpace(sent.BotMessages[0].Content) != "" {
		summary = strings.TrimSpace(sent.BotMessages[0].Content)
	}
	return ExecuteRuleResult{
		ThreadID:   threadID,
		WorktreeID: worktreeID,
		Summary:    summary,
	}, nil
}
