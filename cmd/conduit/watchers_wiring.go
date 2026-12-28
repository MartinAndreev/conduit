package main

import (
	"context"
	"fmt"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	apppullrequests "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
)

type watcherChatAdapter struct {
	chat *appchat.Service
}

func (a watcherChatAdapter) WakeBot(ctx context.Context, projectID, threadID, targetBotID, prompt string) error {
	if a.chat == nil {
		return nil
	}
	orch := a.chat.AssistantOrchestrator()
	_, err := orch.DispatchTargetBot(ctx, domainassistant.DispatchTargetBotRequest{
		ProjectID:   projectID,
		ThreadID:    threadID,
		TargetBotID: domainbots.BotID(strings.TrimPrefix(strings.TrimSpace(targetBotID), "@")),
		AuthorID:    "watcher",
		Prompt:      prompt,
	})
	return err
}

func (a watcherChatAdapter) IsThreadPaused(ctx context.Context, projectID, threadID string) bool {
	if a.chat == nil {
		return false
	}
	orch := a.chat.AssistantOrchestrator()
	if orch.IsGlobalPaused() {
		return true
	}
	st, err := orch.GetThreadSettings(ctx, projectID, threadID)
	if err != nil {
		return false
	}
	return st.Paused
}

type watcherPRCIAdapter struct {
	prs *apppullrequests.Service
}

func (a watcherPRCIAdapter) CheckPRCI(ctx context.Context, projectID, threadID string, prNumber int) (string, string, error) {
	if a.prs == nil {
		return "", "", fmt.Errorf("pull requests service unavailable")
	}
	detail, err := a.prs.GetPullRequestDetail(ctx, projectID, prNumber, threadID, "")
	if err != nil {
		return "", "", err
	}
	overall := strings.TrimSpace(detail.CI.Overall)
	var failedNames []string
	for _, chk := range detail.CI.Checks {
		if strings.EqualFold(chk.Conclusion, "failure") || strings.EqualFold(chk.Status, "failed") {
			failedNames = append(failedNames, chk.Name)
		}
	}
	summary := fmt.Sprintf("%d checks (%s)", len(detail.CI.Checks), overall)
	if len(failedNames) > 0 {
		summary = fmt.Sprintf("failed checks: %s", strings.Join(failedNames, ", "))
	}
	return overall, summary, nil
}

type watcherTerminalAdapter struct {
	terminals *appterminal.Service
}

func (a watcherTerminalAdapter) CheckTerminal(ctx context.Context, terminalID, pattern string) (bool, string, error) {
	if a.terminals == nil {
		return false, "", fmt.Errorf("terminal service unavailable")
	}
	snap, err := a.terminals.ReadOutput(ctx, appterminal.ReadOutputRequest{
		TerminalID: domainterminal.ID(terminalID),
		MaxBytes:   8192,
	})
	if err != nil {
		return false, "", err
	}
	if pattern != "" {
		if strings.Contains(snap.Content, pattern) {
			return true, fmt.Sprintf("matched pattern %q in terminal %s", pattern, terminalID), nil
		}
		return false, "", nil
	}
	if snap.Status == domainterminal.StatusExited || snap.Status == domainterminal.StatusClosed {
		return true, fmt.Sprintf("terminal %s exited", terminalID), nil
	}
	return false, "", nil
}
