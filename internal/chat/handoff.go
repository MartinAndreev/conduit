package chat

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/configuration"
)

// MaxHandoffSummaryBytes caps the structured handoff briefing injected on the
// first turn after switching harness/model/effort in a direct conversation.
const MaxHandoffSummaryBytes = 8192

// ModelSelection identifies a concrete harness, optional provider, model,
// reasoning effort variant, optional speed tier (e.g. fast / ultrafast), and
// optional explicit context window cap in tokens (0 = provider auto).
type ModelSelection struct {
	HarnessID           configuration.HarnessID `json:"harness_id"`
	ProviderID          string                  `json:"provider_id,omitempty"`
	ModelID             string                  `json:"model_id"`
	Variant             string                  `json:"variant,omitempty"`
	SpeedMode           string                  `json:"speed_mode,omitempty"`
	ContextWindowTokens int64                   `json:"context_window_tokens,omitempty"`
}

// Equal reports whether two normalized model selections are identical.
func (s ModelSelection) Equal(other ModelSelection) bool {
	return s.HarnessID == other.HarnessID &&
		strings.TrimSpace(s.ProviderID) == strings.TrimSpace(other.ProviderID) &&
		strings.TrimSpace(s.ModelID) == strings.TrimSpace(other.ModelID) &&
		NormalizeEffortVariant(s.Variant) == NormalizeEffortVariant(other.Variant) &&
		NormalizeSpeedMode(s.SpeedMode) == NormalizeSpeedMode(other.SpeedMode) &&
		s.ContextWindowTokens == other.ContextWindowTokens
}

// ToHarnessTarget converts ModelSelection to bots.HarnessTarget.
func (s ModelSelection) ToHarnessTarget() bots.HarnessTarget {
	return bots.HarnessTarget{
		HarnessID:           s.HarnessID,
		ProviderID:          strings.TrimSpace(s.ProviderID),
		ModelID:             strings.TrimSpace(s.ModelID),
		Variant:             NormalizeEffortVariant(s.Variant),
		SpeedMode:           NormalizeSpeedMode(s.SpeedMode),
		ContextWindowTokens: s.ContextWindowTokens,
	}
}

// ModelSelectionFromTarget converts bots.HarnessTarget to ModelSelection.
func ModelSelectionFromTarget(t bots.HarnessTarget) ModelSelection {
	return ModelSelection{
		HarnessID:           t.HarnessID,
		ProviderID:          strings.TrimSpace(t.ProviderID),
		ModelID:             strings.TrimSpace(t.ModelID),
		Variant:             NormalizeEffortVariant(t.Variant),
		SpeedMode:           NormalizeSpeedMode(t.SpeedMode),
		ContextWindowTokens: t.ContextWindowTokens,
	}
}

// ConversationModelOverride stores a per-conversation model/harness/effort
// override without mutating the bot's global or project profile.
type ConversationModelOverride struct {
	ConversationID string         `json:"conversation_id"`
	Selection      ModelSelection `json:"selection"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// ConversationModelView is the HTTP view returned by GET/PUT/DELETE
// /api/v1/conversations/{conversationId}/model.
type ConversationModelView struct {
	ConversationID string           `json:"conversation_id"`
	Mode           ConversationMode `json:"mode"`
	DirectChat     bool             `json:"direct_chat"`
	BotID          bots.BotID       `json:"bot_id,omitempty"`
	Active         ModelSelection   `json:"active"`
	Default        ModelSelection   `json:"default"`
	Overridden     bool             `json:"overridden"`
	UpdatedAt      *time.Time       `json:"updated_at,omitempty"`
	HandoffApplied bool             `json:"handoff_applied,omitempty"`
}

// HandoffSummaryRequest supplies isolated inputs for compiling a structured
// context handoff summary when switching harness/model/effort in a direct chat.
type HandoffSummaryRequest struct {
	Conversation   Conversation
	RecipientBotID bots.BotID
	From           ModelSelection
	To             ModelSelection
	Compaction     *CompactionCheckpoint
	RecentMessages []Message
	MaxBytes       int
}

var allowedEffortVariants = map[string]bool{
	"":           true,
	"none":       true,
	"minimal":    true,
	"low":        true,
	"medium":     true,
	"high":       true,
	"xhigh":      true,
	"max":        true,
	"ultra":      true,
	"persistent": true,
}

var allowedSpeedModes = map[string]bool{
	"":          true,
	"fast":      true,
	"ultrafast": true,
	"priority":  true,
	"flex":      true,
}

// NormalizeEffortVariant canonicalizes an optional reasoning effort token.
func NormalizeEffortVariant(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// NormalizeSpeedMode canonicalizes an optional speed tier ("standard"/"off" -> "").
func NormalizeSpeedMode(raw string) string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "standard" || norm == "off" || norm == "default" {
		return ""
	}
	return norm
}

// ValidateModelSelection validates and normalizes a requested model selection.
func ValidateModelSelection(sel ModelSelection, supported []configuration.HarnessID) (ModelSelection, error) {
	normalized := ModelSelection{
		HarnessID:           configuration.HarnessID(strings.ToLower(strings.TrimSpace(string(sel.HarnessID)))),
		ProviderID:          strings.TrimSpace(sel.ProviderID),
		ModelID:             strings.TrimSpace(sel.ModelID),
		Variant:             NormalizeEffortVariant(sel.Variant),
		SpeedMode:           NormalizeSpeedMode(sel.SpeedMode),
		ContextWindowTokens: sel.ContextWindowTokens,
	}
	normalized.ProviderID, normalized.ModelID = configuration.CanonicalModel(normalized.HarnessID, normalized.ProviderID, normalized.ModelID)
	if len(supported) == 0 {
		supported = configuration.Supported()
	}
	if !slices.Contains(supported, normalized.HarnessID) {
		return ModelSelection{}, fmt.Errorf("%w: unsupported harness_id %q", ErrInvalidRequest, normalized.HarnessID)
	}
	if normalized.ModelID == "" {
		return ModelSelection{}, fmt.Errorf("%w: model_id is required", ErrInvalidRequest)
	}
	if len(normalized.ModelID) > MaxIdentityBytes {
		return ModelSelection{}, fmt.Errorf("%w: model_id exceeds maximum length", ErrInvalidRequest)
	}
	if len(normalized.ProviderID) > MaxIdentityBytes {
		return ModelSelection{}, fmt.Errorf("%w: provider_id exceeds maximum length", ErrInvalidRequest)
	}
	if normalized.HarnessID == configuration.OpenCode && normalized.ProviderID == "" {
		return ModelSelection{}, fmt.Errorf("%w: provider_id is required for opencode models", ErrInvalidRequest)
	}
	if !allowedEffortVariants[normalized.Variant] {
		return ModelSelection{}, fmt.Errorf("%w: unsupported reasoning effort variant %q", ErrInvalidRequest, normalized.Variant)
	}
	if !allowedSpeedModes[normalized.SpeedMode] {
		return ModelSelection{}, fmt.Errorf("%w: unsupported speed_mode %q", ErrInvalidRequest, normalized.SpeedMode)
	}
	if normalized.ContextWindowTokens < 0 || (normalized.ContextWindowTokens > 0 && (normalized.ContextWindowTokens < 100_000 || normalized.ContextWindowTokens > 2_000_000)) {
		return ModelSelection{}, fmt.Errorf("%w: context_window_tokens must be 0 (auto) or between 100000 and 2000000", ErrInvalidRequest)
	}
	return normalized, nil
}

// FormatContextWindowLabel formats a token count such as 200000 -> "200k" or 1000000 -> "1M".
func FormatContextWindowLabel(tokens int64) string {
	if tokens <= 0 {
		return "auto"
	}
	if tokens >= 1_000_000 {
		if tokens%1_000_000 == 0 {
			return fmt.Sprintf("%dM", tokens/1_000_000)
		}
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000.0)
	}
	return fmt.Sprintf("%dk", tokens/1_000)
}

// FormatModelSelection returns a concise human-readable label such as
// "claude/claude-opus-5-6 (max)" or "codex/gpt-6.3-astra (ultra · fast)".
func FormatModelSelection(sel ModelSelection) string {
	harness := strings.TrimSpace(string(sel.HarnessID))
	model := strings.TrimSpace(sel.ModelID)
	provider := strings.TrimSpace(sel.ProviderID)
	variant := NormalizeEffortVariant(sel.Variant)
	speed := NormalizeSpeedMode(sel.SpeedMode)

	base := harness
	if provider != "" && !strings.HasPrefix(model, provider+"/") {
		if base != "" {
			base += "/" + provider
		} else {
			base = provider
		}
	}
	if model != "" {
		if base != "" {
			base += "/" + model
		} else {
			base = model
		}
	}
	if base == "" {
		base = "default"
	}
	var modifiers []string
	if variant != "" {
		modifiers = append(modifiers, variant)
	}
	if speed != "" {
		modifiers = append(modifiers, speed)
	}
	if sel.ContextWindowTokens > 0 {
		modifiers = append(modifiers, FormatContextWindowLabel(sel.ContextWindowTokens))
	}
	if len(modifiers) > 0 {
		return fmt.Sprintf("%s (%s)", base, strings.Join(modifiers, " · "))
	}
	return base
}

// BuildModelHandoffSummary compiles a bounded, structured handoff briefing for
// the first turn on a newly selected harness/model/effort while strictly
// enforcing 2-mode Private DM isolation.
func BuildModelHandoffSummary(req HandoffSummaryRequest) (string, error) {
	if strings.TrimSpace(req.Conversation.ID) == "" {
		return "", fmt.Errorf("%w: conversation_id is required for handoff", ErrInvalidRequest)
	}
	if !req.Conversation.Mode.IsPrivateDM() {
		return "", fmt.Errorf("%w: model handoff is only supported for direct chats (thread_dm or global_home)", ErrInvalidRequest)
	}
	if req.RecipientBotID == "" {
		return "", fmt.Errorf("%w: recipient bot_id is required for handoff", ErrInvalidRequest)
	}
	if req.RecipientBotID != req.Conversation.DMBotID {
		return "", fmt.Errorf("%w: conversation belongs exclusively to @%s, refused handoff for @%s",
			ErrIsolationViolation, req.Conversation.DMBotID, req.RecipientBotID)
	}
	if req.Compaction != nil && req.Compaction.ConversationID != req.Conversation.ID {
		return "", fmt.Errorf("%w: compaction checkpoint belongs to conversation %q, not %q",
			ErrIsolationViolation, req.Compaction.ConversationID, req.Conversation.ID)
	}
	for _, m := range req.RecentMessages {
		if m.ConversationID != req.Conversation.ID {
			return "", fmt.Errorf("%w: message %q belongs to conversation %q, not %q",
				ErrIsolationViolation, m.ID, m.ConversationID, req.Conversation.ID)
		}
	}

	maxBytes := req.MaxBytes
	if maxBytes <= 0 || maxBytes > MaxHandoffSummaryBytes {
		maxBytes = MaxHandoffSummaryBytes
	}

	var b strings.Builder
	fmt.Fprintf(&b, "This direct chat with @%s just switched model/harness:\n", req.Conversation.DMBotID)
	if req.From.HarnessID != "" || req.From.ModelID != "" {
		fmt.Fprintf(&b, "- Previous model: %s\n", FormatModelSelection(req.From))
	}
	fmt.Fprintf(&b, "- Active model: %s\n", FormatModelSelection(req.To))
	switch req.Conversation.Mode {
	case ModeThreadDM:
		fmt.Fprintf(&b, "- Scope: Thread Private DM (project=%s, thread=%s)\n", req.Conversation.ProjectID, req.Conversation.ThreadID)
	case ModeGlobalHome:
		b.WriteString("- Scope: Global Bot Home Chat\n")
	}
	b.WriteString("- Continuity instruction: Continue seamlessly from the established context below without resetting progress or re-asking resolved questions.\n")

	var compactedThrough int64
	if req.Compaction != nil && strings.TrimSpace(req.Compaction.Summary) != "" {
		compactedThrough = req.Compaction.ThroughSequence
		summary := strings.TrimSpace(req.Compaction.Summary)
		budget := maxBytes / 2
		if budget < 512 {
			budget = maxBytes
		}
		if len(summary) > budget {
			summary = TruncateUTF8Bytes(summary, budget-3) + "..."
		}
		fmt.Fprintf(&b, "\nPrior checkpoint (messages 1..%d):\n%s\n", compactedThrough, summary)
	}

	// Keep the most recent non-compacted user/bot turns for immediate continuity.
	recent := make([]Message, 0, len(req.RecentMessages))
	for _, m := range req.RecentMessages {
		if m.Sequence <= compactedThrough {
			continue
		}
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		recent = append(recent, m)
	}
	const maxRecentHighlights = 12
	if len(recent) > maxRecentHighlights {
		recent = recent[len(recent)-maxRecentHighlights:]
	}
	if len(recent) > 0 {
		b.WriteString("\nKey recent turns before switch:\n")
		for _, m := range recent {
			snippet := strings.ReplaceAll(strings.TrimSpace(m.Content), "\n", " ")
			if len(snippet) > 320 {
				snippet = TruncateUTF8Bytes(snippet, 317) + "..."
			}
			line := fmt.Sprintf("- #%d %s: %s\n", m.Sequence, formatAuthorLabel(m.AuthorKind, m.AuthorID), snippet)
			if b.Len()+len(line) > maxBytes {
				const tail = "... (handoff highlights bounded)\n"
				if b.Len()+len(tail) <= maxBytes {
					b.WriteString(tail)
				}
				break
			}
			b.WriteString(line)
		}
	}

	return strings.TrimSpace(TruncateUTF8Bytes(b.String(), maxBytes)), nil
}
