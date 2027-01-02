package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	defaultPromptSuggestionTimeout = 15 * time.Second
	defaultAssistantHelperTimeout  = 45 * time.Second
	maxSuggestionContextMessages   = 8
	maxSuggestionMessageChars      = 600
	maxSuggestedPromptLen          = 220
)

// SuggestNextPromptRequest requests a lightweight ghost-text next-message
// suggestion for an idle conversation using the configured assistant model.
type SuggestNextPromptRequest struct {
	ConversationID string `json:"conversation_id"`
}

// SuggestNextPromptResult carries an optional next-message suggestion.
type SuggestNextPromptResult struct {
	Suggestion string `json:"suggestion"`
	BotID      string `json:"bot_id,omitempty"`
	ModelID    string `json:"model_id,omitempty"`
}

// RunAssistantPrompt executes a single read-only, unpooled, MCP-free prompt
// using the configured assistant bot's harness/model (falling back to the first
// enabled resolved bot if the assistant is unavailable).
func (s *Service) RunAssistantPrompt(ctx context.Context, projectID, prompt string, timeout time.Duration) (replyText, modelID, botID string, err error) {
	if s.Executor == nil || s.Bots == nil {
		return "", "", "", errors.New("assistant model executor unavailable")
	}
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		return "", "", "", fmt.Errorf("%w: prompt is required", domain.ErrInvalidRequest)
	}
	profile, err := s.resolveAssistantHelperBot(ctx, projectID, "")
	if err != nil {
		return "", "", "", err
	}
	if timeout <= 0 {
		timeout = defaultAssistantHelperTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Use an isolated synthetic global-home conversation so the helper turn is
	// strictly read-only, never touches project memory, and never collides with
	// pooled chat sessions.
	synthConv := domain.Conversation{
		ID:        "helper-" + string(profile.ID),
		ProjectID: "__global__",
		Mode:      domain.ModeGlobalHome,
		DMBotID:   profile.ID,
	}
	res, runErr := s.Executor.RunBotTurn(runCtx, BotTurnRequest{
		Conversation:   synthConv,
		Bot:            profile,
		ScopeKind:      domainmcp.ScopeGlobalHome,
		DisablePooling: true,
		DisableMCP:     true,
		DisableMemory:  true,
		ReadOnly:       true,
		Unattended:     true,
		Prompt:         trimmedPrompt,
		Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: trimmedPrompt}},
	})
	if runErr != nil {
		return "", profile.Mapping.Target.ModelID, string(profile.ID), runErr
	}
	return strings.TrimSpace(res.ReplyText), profile.Mapping.Target.ModelID, string(profile.ID), nil
}

// SuggestNextPrompt uses the assistant bot's configured model to propose a
// short, actionable next user message for the composer ghost text.
func (s *Service) SuggestNextPrompt(ctx context.Context, req SuggestNextPromptRequest) (SuggestNextPromptResult, error) {
	convID := strings.TrimSpace(req.ConversationID)
	if convID == "" {
		return SuggestNextPromptResult{}, fmt.Errorf("%w: conversation_id is required", domain.ErrInvalidRequest)
	}
	if s.Store == nil || s.Executor == nil || s.Bots == nil {
		return SuggestNextPromptResult{}, nil
	}
	conv, err := s.GetConversation(ctx, convID)
	if err != nil {
		return SuggestNextPromptResult{}, err
	}
	msgs, _, err := s.ListMessagesPage(ctx, convID, 0, maxSuggestionContextMessages)
	if err != nil {
		return SuggestNextPromptResult{}, err
	}
	if len(msgs) == 0 {
		return SuggestNextPromptResult{}, nil
	}
	// Only suggest after a bot/system reply (not when the human just spoke and is waiting).
	last := msgs[len(msgs)-1]
	if last.AuthorKind == domain.AuthorHuman {
		return SuggestNextPromptResult{}, nil
	}

	profile, err := s.resolveAssistantHelperBot(ctx, conv.ProjectID, string(conv.DMBotID))
	if err != nil {
		return SuggestNextPromptResult{}, nil
	}

	var availableHandles []string
	if conv.Mode == domain.ModeGroup {
		ref := appbots.ProjectRef{}
		if conv.ProjectID != "" && conv.ProjectID != "__global__" {
			ref.ProjectID = conv.ProjectID
		}
		if listed, lerr := s.Bots.ListBots(ctx, ref); lerr == nil {
			for _, b := range listed {
				if b.Enabled && b.Handle != "" {
					availableHandles = append(availableHandles, b.Handle)
				}
			}
		}
	}

	prompt := buildNextPromptSuggestionInstruction(conv, msgs, availableHandles)
	runCtx, cancel := context.WithTimeout(ctx, defaultPromptSuggestionTimeout)
	defer cancel()

	synthConv := domain.Conversation{
		ID:        "suggest-" + conv.ID,
		ProjectID: "__global__",
		Mode:      domain.ModeGlobalHome,
		DMBotID:   profile.ID,
	}
	res, runErr := s.Executor.RunBotTurn(runCtx, BotTurnRequest{
		Conversation:   synthConv,
		Bot:            profile,
		ScopeKind:      domainmcp.ScopeGlobalHome,
		DisablePooling: true,
		DisableMCP:     true,
		DisableMemory:  true,
		ReadOnly:       true,
		Unattended:     true,
		Prompt:         prompt,
		Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: prompt}},
	})
	if runErr != nil {
		// Suggestions are best-effort UI polish: never surface transient model errors.
		return SuggestNextPromptResult{}, nil
	}
	suggestion := sanitizeSuggestedPrompt(res.ReplyText)
	return SuggestNextPromptResult{
		Suggestion: suggestion,
		BotID:      string(profile.ID),
		ModelID:    profile.Mapping.Target.ModelID,
	}, nil
}

func (s *Service) resolveAssistantHelperBot(ctx context.Context, projectID, fallbackBotID string) (bots.EffectiveBotProfile, error) {
	ref := appbots.ProjectRef{}
	if trimmed := strings.TrimSpace(projectID); trimmed != "" && trimmed != "__global__" {
		ref.ProjectID = trimmed
	}
	candidates := []string{"assistant"}
	if fb := strings.TrimSpace(fallbackBotID); fb != "" && fb != "assistant" {
		candidates = append(candidates, fb)
	}
	for _, cid := range candidates {
		if profile, err := s.Bots.GetBot(ctx, cid, ref); err == nil && profile.Enabled && profile.Mapping.Kind == bots.MappingResolved {
			return profile, nil
		}
	}
	if listed, err := s.Bots.ListBots(ctx, ref); err == nil {
		for _, b := range listed {
			if b.Enabled && b.Role == domainmcp.RoleAssistant && b.Mapping.Kind == bots.MappingResolved {
				return b, nil
			}
		}
		for _, b := range listed {
			if b.Enabled && b.Mapping.Kind == bots.MappingResolved {
				return b, nil
			}
		}
	}
	return bots.EffectiveBotProfile{}, fmt.Errorf("%w: no enabled assistant bot with a resolved harness/model", bots.ErrUnresolvedMapping)
}

func buildNextPromptSuggestionInstruction(conv domain.Conversation, msgs []domain.Message, handles []string) string {
	var b strings.Builder
	b.WriteString("You generate a single short autocomplete suggestion for the user's next chat message in a software engineering assistant.\n")
	b.WriteString("Rules:\n")
	b.WriteString("- Output ONLY the raw suggested user message (one concise line, <= 140 characters).\n")
	b.WriteString("- Match the language the user used in recent messages (e.g. Bulgarian if the user wrote in Bulgarian, English if English).\n")
	b.WriteString("- Suggest the most natural, concrete next step based on the last assistant/bot message (e.g. answering a question it asked, confirming an action, asking a specific bot to review/test/fix/open PR).\n")
	if conv.Mode == domain.ModeGroup && len(handles) > 0 {
		b.WriteString("- This is a multi-bot group chat. Available handles: ")
		b.WriteString(strings.Join(handles, ", "))
		b.WriteString(". Prefix with the right @handle when addressing a specific bot.\n")
	}
	b.WriteString("- Do NOT wrap in quotes, backticks, bullets, or explanations.\n")
	b.WriteString("- If no clear follow-up makes sense, output exactly: NONE\n\n")
	b.WriteString("Recent conversation:\n")
	for _, m := range msgs {
		if m.AuthorKind == domain.AuthorSystem {
			continue
		}
		author := "User"
		if m.AuthorKind == domain.AuthorBot {
			author = "@" + strings.TrimSpace(m.AuthorID)
		}
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		if len(text) > maxSuggestionMessageChars {
			text = text[:maxSuggestionMessageChars] + "…"
		}
		b.WriteString(author)
		b.WriteString(": ")
		b.WriteString(text)
		b.WriteString("\n---\n")
	}
	return b.String()
}

func sanitizeSuggestedPrompt(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip fenced code block wrappers if a model ignores formatting instructions.
	if strings.HasPrefix(s, "```") {
		lines := strings.Split(s, "\n")
		if len(lines) >= 3 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			s = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	// Take first non-empty line only (composer ghost text is single-line friendly).
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			s = line
			break
		}
	}
	s = strings.Trim(s, `"'`+"`")
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") || strings.EqualFold(s, "n/a") {
		return ""
	}
	if len([]rune(s)) > maxSuggestedPromptLen {
		return ""
	}
	return s
}
