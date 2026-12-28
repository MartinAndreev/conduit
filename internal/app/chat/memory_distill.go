package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/memory"
)

const (
	// EventMemoryProposalsExtracted is emitted on the live event bus when
	// thread memory distillation adds one or more proposals to the review queue.
	EventMemoryProposalsExtracted = "memory.proposals_extracted"

	defaultMemoryDistillTimeout = 60 * time.Second
	maxDistillMessages          = 40
	maxDistillMessageChars      = 1200
	maxDistillTranscriptChars   = 24000
	maxDistillProposals         = 5
)

// ExtractThreadMemoriesRequest requests assistant-assisted distillation of
// durable project memories from a thread's conversation history.
type ExtractThreadMemoriesRequest struct {
	ProjectID      string `json:"project_id"`
	ThreadID       string `json:"thread_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	Trigger        string `json:"trigger,omitempty"`
}

// ExtractThreadMemoriesResult summarizes the outcome of one distillation pass.
type ExtractThreadMemoriesResult struct {
	ProjectID string `json:"project_id"`
	ThreadID  string `json:"thread_id,omitempty"`
	Created   int    `json:"created"`
	Skipped   int    `json:"skipped"`
	ModelID   string `json:"model_id,omitempty"`
	BotID     string `json:"bot_id,omitempty"`
	Summary   string `json:"summary"`
}

// ExtractThreadMemories inspects a project thread's conversation history, asks
// the assistant bot to distill 0-5 durable, non-obvious Project Memory
// proposals, and persists them into the human review queue (agent_claim).
func (s *Service) ExtractThreadMemories(ctx context.Context, req ExtractThreadMemoriesRequest) (ExtractThreadMemoriesResult, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	threadID := strings.TrimSpace(req.ThreadID)
	convID := strings.TrimSpace(req.ConversationID)
	trigger := strings.TrimSpace(req.Trigger)
	if trigger == "" {
		trigger = "manual"
	}

	if projectID == "" || projectID == "__global__" {
		return ExtractThreadMemoriesResult{}, fmt.Errorf("%w: project_id is required for memory extraction", domain.ErrInvalidRequest)
	}
	if s.MemoryDistill == nil {
		return ExtractThreadMemoriesResult{}, errors.New("memory distillation store is not configured")
	}
	if s.Store == nil {
		return ExtractThreadMemoriesResult{}, errors.New("chat store is not configured")
	}

	// Collect messages from the requested conversation or all conversations in
	// the thread (group chat first, then any DMs).
	var msgs []domain.Message
	if convID != "" {
		conv, found, err := s.Store.GetConversation(ctx, convID)
		if err != nil {
			return ExtractThreadMemoriesResult{}, err
		}
		if !found {
			return ExtractThreadMemoriesResult{}, fmt.Errorf("%w: conversation %s", domain.ErrNotFound, convID)
		}
		if conv.ProjectID != "" && conv.ProjectID != projectID {
			return ExtractThreadMemoriesResult{}, fmt.Errorf("%w: conversation does not belong to project %s", domain.ErrInvalidRequest, projectID)
		}
		if threadID == "" {
			threadID = conv.ThreadID
		}
		loaded, err := s.Store.ListRecentMessages(ctx, conv.ID, maxDistillMessages)
		if err != nil {
			return ExtractThreadMemoriesResult{}, err
		}
		msgs = loaded
	} else if threadID != "" {
		convs, err := s.Store.ListThreadConversations(ctx, projectID, threadID)
		if err != nil {
			return ExtractThreadMemoriesResult{}, err
		}
		for _, c := range convs {
			loaded, err := s.Store.ListRecentMessages(ctx, c.ID, maxDistillMessages)
			if err != nil {
				return ExtractThreadMemoriesResult{}, err
			}
			msgs = append(msgs, loaded...)
		}
	} else {
		return ExtractThreadMemoriesResult{}, fmt.Errorf("%w: thread_id or conversation_id is required", domain.ErrInvalidRequest)
	}

	// Filter to substantive human/bot turns (skip approval boilerplate and empty notices).
	red := s.redactor()
	transcript := buildDistillTranscript(msgs, func(v string) string { return red.Redact(v).Text })
	if transcript.messageCount < 2 {
		return ExtractThreadMemoriesResult{
			ProjectID: projectID,
			ThreadID:  threadID,
			Summary:   "Not enough conversation activity in this thread to extract durable project memories.",
		}, nil
	}

	existing, _ := s.MemoryDistill.ListProjectMemorySummaries(ctx, projectID)
	prompt := buildMemoryDistillPrompt(transcript.text, existing)
	reply, modelID, botID, err := s.RunAssistantPrompt(ctx, projectID, prompt, defaultMemoryDistillTimeout)
	if err != nil {
		return ExtractThreadMemoriesResult{
			ProjectID: projectID,
			ThreadID:  threadID,
			ModelID:   modelID,
			BotID:     botID,
		}, fmt.Errorf("distill thread memories: %w", err)
	}

	parsed := parseDistilledMemoryProposals(reply, existing)
	if len(parsed) == 0 {
		return ExtractThreadMemoriesResult{
			ProjectID: projectID,
			ThreadID:  threadID,
			ModelID:   modelID,
			BotID:     botID,
			Summary:   "No new durable project memories found in this thread.",
		}, nil
	}

	author := strings.TrimSpace(botID)
	if author == "" {
		author = "assistant"
	}
	created, skipped, err := s.MemoryDistill.RecordDistilledProposals(ctx, projectID, threadID, author, parsed)
	if err != nil {
		return ExtractThreadMemoriesResult{
			ProjectID: projectID,
			ThreadID:  threadID,
			Created:   created,
			Skipped:   skipped,
			ModelID:   modelID,
			BotID:     botID,
		}, err
	}

	summary := fmt.Sprintf("Extracted %d memory proposal(s) for review in the Memory tab.", created)
	if created == 0 {
		summary = "All candidate memories were already present or skipped."
	}
	res := ExtractThreadMemoriesResult{
		ProjectID: projectID,
		ThreadID:  threadID,
		Created:   created,
		Skipped:   skipped,
		ModelID:   modelID,
		BotID:     botID,
		Summary:   summary,
	}
	if created > 0 {
		s.emit(EventMemoryProposalsExtracted, map[string]any{
			"project_id": projectID,
			"thread_id":  threadID,
			"created":    created,
			"skipped":    skipped,
			"trigger":    trigger,
		})
	}
	return res, nil
}

type distillTranscript struct {
	text         string
	messageCount int
}

func buildDistillTranscript(msgs []domain.Message, redactFn func(string) string) distillTranscript {
	var b strings.Builder
	count := 0
	for _, m := range msgs {
		if m.AuthorKind == domain.AuthorSystem {
			continue
		}
		raw := strings.TrimSpace(m.Content)
		if raw == "" {
			continue
		}
		if redactFn != nil {
			raw = redactFn(raw)
		}
		if len(raw) > maxDistillMessageChars {
			raw = raw[:maxDistillMessageChars] + "…"
		}
		author := "User"
		if m.AuthorKind == domain.AuthorBot {
			author = "@" + strings.TrimSpace(m.AuthorID)
		}
		entry := author + ": " + raw + "\n---\n"
		if b.Len()+len(entry) > maxDistillTranscriptChars {
			break
		}
		b.WriteString(entry)
		count++
	}
	return distillTranscript{text: b.String(), messageCount: count}
}

func buildMemoryDistillPrompt(transcript string, existing []string) string {
	var b strings.Builder
	b.WriteString("You distill durable, high-signal Project Memory proposals from a completed software engineering thread.\n")
	b.WriteString("Output STRICTLY valid JSON (no markdown commentary before or after) in this exact shape:\n")
	b.WriteString(`{"proposals":[{"category":"decision|convention|constraint|fact|gotcha","content":"concise factual statement","file_path":"optional/relative/path"}]}` + "\n\n")
	b.WriteString("Rules:\n")
	b.WriteString("- Return 0 to 5 proposals. Quality over quantity: return {\"proposals\":[]} if nothing genuinely durable was learned.\n")
	b.WriteString("- Allowed categories ONLY: decision, convention, constraint, fact, gotcha.\n")
	b.WriteString("- Focus on non-obvious knowledge that will save future tasks time: architectural decisions & trade-offs, domain invariants, tooling/CI/git-hook gotchas, sandbox or test-runner quirks, and codebase conventions.\n")
	b.WriteString("- NEVER include transient PR/ticket status, commit SHAs, TODO checklists, obvious code descriptions, or secrets/tokens/URLs with credentials.\n")
	b.WriteString("- Keep each content self-contained, specific, and concise (1-3 sentences).\n")
	b.WriteString("- Do NOT duplicate or rephrase anything already covered in Existing Project Memories.\n")
	if len(existing) > 0 {
		b.WriteString("\nExisting Project Memories (do not repeat):\n")
		limit := len(existing)
		if limit > 30 {
			limit = 30
		}
		for _, ex := range existing[:limit] {
			line := strings.TrimSpace(ex)
			if len(line) > 220 {
				line = line[:220] + "…"
			}
			if line != "" {
				b.WriteString("- " + line + "\n")
			}
		}
	}
	b.WriteString("\nThread Transcript:\n")
	b.WriteString(transcript)
	return b.String()
}

func parseDistilledMemoryProposals(raw string, existing []string) []MemoryDistillProposal {
	cleaned := extractJSONPayload(raw)
	if cleaned == "" {
		return nil
	}
	var envelope struct {
		Proposals []MemoryDistillProposal `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(cleaned), &envelope); err != nil {
		// Also accept a top-level JSON array if the model omitted the wrapper.
		var arr []MemoryDistillProposal
		if arrErr := json.Unmarshal([]byte(cleaned), &arr); arrErr != nil {
			return nil
		}
		envelope.Proposals = arr
	}

	existingNorm := make(map[string]bool, len(existing))
	for _, ex := range existing {
		if k := normalizeDistillDedupKey(ex); k != "" {
			existingNorm[k] = true
		}
	}

	seen := make(map[string]bool)
	out := make([]MemoryDistillProposal, 0, min(len(envelope.Proposals), maxDistillProposals))
	for _, item := range envelope.Proposals {
		if len(out) >= maxDistillProposals {
			break
		}
		content := strings.TrimSpace(item.Content)
		if content == "" {
			continue
		}
		cat := normalizeDistillCategory(item.Category)
		if cat == "" {
			cat = string(memory.CategoryFact)
		}
		key := normalizeDistillDedupKey(content)
		if key == "" || seen[key] || existingNorm[key] {
			continue
		}
		seen[key] = true
		out = append(out, MemoryDistillProposal{
			Category: cat,
			Content:  content,
			FilePath: strings.TrimSpace(item.FilePath),
		})
	}
	return out
}

func extractJSONPayload(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip fenced code block if present.
	if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			s = strings.TrimSpace(rest[:end])
		}
	}
	startObj := strings.IndexByte(s, '{')
	endObj := strings.LastIndexByte(s, '}')
	if startObj >= 0 && endObj > startObj {
		return strings.TrimSpace(s[startObj : endObj+1])
	}
	startArr := strings.IndexByte(s, '[')
	endArr := strings.LastIndexByte(s, ']')
	if startArr >= 0 && endArr > startArr {
		return strings.TrimSpace(s[startArr : endArr+1])
	}
	return ""
}

func normalizeDistillCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "decision", "architecture", "design", "tradeoff", "trade-off":
		return string(memory.CategoryDecision)
	case "convention", "workflow", "style", "practice", "pattern":
		return string(memory.CategoryConvention)
	case "constraint", "rule", "requirement", "limit", "invariant":
		return string(memory.CategoryConstraint)
	case "fact":
		return string(memory.CategoryFact)
	case "gotcha", "pitfall", "caveat", "trap", "bug", "warning":
		return string(memory.CategoryGotcha)
	default:
		return ""
	}
}

func normalizeDistillDedupKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}
