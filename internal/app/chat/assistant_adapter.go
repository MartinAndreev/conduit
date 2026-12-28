package chat

import (
	"context"
	"fmt"
	"strings"

	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domain "github.com/MartinAndreev/conduit/internal/chat"
)

// AssistantOrchestrator returns a domainassistant.ChatOrchestratorPort backed
// by this chat Service without introducing an app/assistant -> app/chat cycle.
func (s *Service) AssistantOrchestrator() domainassistant.ChatOrchestratorPort {
	return assistantChatAdapter{chat: s}
}

type assistantChatAdapter struct {
	chat *Service
}

var _ domainassistant.ChatOrchestratorPort = assistantChatAdapter{}

func (a assistantChatAdapter) OpenGroupChat(ctx context.Context, projectID, threadID string) (domain.Conversation, error) {
	return a.chat.OpenGroupChat(ctx, projectID, threadID)
}

func (a assistantChatAdapter) GetThreadSnapshot(ctx context.Context, projectID, threadID string, messageLimit int) (domainassistant.ThreadChatView, error) {
	snap, err := a.chat.GetThreadSnapshot(ctx, projectID, threadID, messageLimit)
	if err != nil {
		return domainassistant.ThreadChatView{}, err
	}
	return domainassistant.ThreadChatView{
		Conversation:     snap.GroupConversation,
		Settings:         snap.Settings,
		LatestCompaction: snap.LatestCompaction,
		Messages:         snap.Messages,
		ActiveThreadBots: snap.ActiveThreadBots,
	}, nil
}

func (a assistantChatAdapter) GetThreadSettings(ctx context.Context, projectID, threadID string) (domain.ThreadSettings, error) {
	return a.chat.GetThreadSettings(ctx, projectID, threadID)
}

func (a assistantChatAdapter) PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domain.ThreadSettings, int, error) {
	return a.chat.PauseThread(ctx, projectID, threadID, reason, cancelActive)
}

func (a assistantChatAdapter) ResumeThread(ctx context.Context, projectID, threadID string) (domain.ThreadSettings, error) {
	return a.chat.ResumeThread(ctx, projectID, threadID)
}

func (a assistantChatAdapter) IsGlobalPaused() bool {
	if a.chat == nil || a.chat.Runtime == nil {
		return false
	}
	return a.chat.Runtime.GlobalState().Paused
}

func (a assistantChatAdapter) DispatchTargetBot(ctx context.Context, req domainassistant.DispatchTargetBotRequest) (domain.Message, error) {
	conv, err := a.chat.OpenGroupChat(ctx, req.ProjectID, req.ThreadID)
	if err != nil {
		return domain.Message{}, err
	}
	text := strings.TrimSpace(req.Prompt)
	handle := req.TargetBotID.Handle()
	if handle != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(handle)) {
		text = fmt.Sprintf("%s %s", handle, text)
	}
	origin := OriginAssistant
	if strings.EqualFold(strings.TrimSpace(req.AuthorID), "watcher") {
		origin = OriginWatcher
	}
	res, err := a.chat.SendMessage(ctx, SendMessageRequest{
		ConversationID:  conv.ID,
		AuthorID:        req.AuthorID,
		Origin:          origin,
		Content:         text,
		ExplicitTargets: []string{string(req.TargetBotID)},
	})
	if err != nil {
		return domain.Message{}, err
	}
	if len(res.BotMessages) > 0 {
		return res.BotMessages[len(res.BotMessages)-1], nil
	}
	if res.UserMessage != nil {
		return *res.UserMessage, nil
	}
	return domain.Message{}, nil
}
