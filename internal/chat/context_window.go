package chat

import (
	"math"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/configuration"
)

// DefaultAutoCompactThresholdPercent is the context-window occupancy percentage
// at which Conduit automatically compacts a conversation (or a hot agent in a
// group chat) after a turn completes.
const DefaultAutoCompactThresholdPercent = 85

// TurnTokenUsage carries provider-reported token counts from one bot turn.
type TurnTokenUsage struct {
	InputTokens         int64 `json:"input_tokens,omitempty"`
	OutputTokens        int64 `json:"output_tokens,omitempty"`
	CacheReadTokens     int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens    int64 `json:"cache_write_tokens,omitempty"`
	ContextTokens       int64 `json:"context_tokens,omitempty"`
	ContextWindowTokens int64 `json:"context_window_tokens,omitempty"`
}

// ContextBreakdownItem represents one category slice of a bot's context window
// (either reported natively by Claude's get_context_usage or estimated).
type ContextBreakdownItem struct {
	ID       string  `json:"id,omitempty"`
	Name     string  `json:"name"`
	Tokens   int64   `json:"tokens"`
	Percent  float64 `json:"percent"`
	Deferred bool    `json:"deferred,omitempty"`
}

// BotContextWindowView reports one bot's live context-window occupancy inside a
// direct or group conversation.
type BotContextWindowView struct {
	BotID                bots.BotID             `json:"bot_id"`
	BotName              string                 `json:"bot_name"`
	Handle               string                 `json:"handle"`
	Avatar               string                 `json:"avatar,omitempty"`
	AvatarImage          string                 `json:"avatar_image,omitempty"`
	Model                ModelSelection         `json:"model"`
	UsedTokens           int64                  `json:"used_tokens"`
	ContextLimitTokens   int64                  `json:"context_limit_tokens"`
	UsagePercent         float64                `json:"usage_percent"`
	Source               string                 `json:"source"` // "provider_report" | "provider_usage" | "estimated"
	WarmSessionActive    bool                   `json:"warm_session_active"`
	AutoCompactThreshold int                    `json:"auto_compact_threshold"`
	AutoCompactAtTokens  int64                  `json:"auto_compact_at_tokens,omitempty"`
	Breakdown            []ContextBreakdownItem `json:"breakdown,omitempty"`
	BreakdownSource      string                 `json:"breakdown_source,omitempty"` // "provider_report" | "estimated"
	LastCompactedAt      *time.Time             `json:"last_compacted_at,omitempty"`
	UpdatedAt            *time.Time             `json:"updated_at,omitempty"`
}

// ConversationContextView is the HTTP view returned by
// GET /api/v1/conversations/{conversationId}/context.
type ConversationContextView struct {
	ConversationID       string                 `json:"conversation_id"`
	Mode                 ConversationMode       `json:"mode"`
	MaxUsagePercent      float64                `json:"max_usage_percent"`
	TotalMessages        int64                  `json:"total_messages"`
	UncompactedMessages  int64                  `json:"uncompacted_messages"`
	CompactedThroughSeq  int64                  `json:"compacted_through_seq"`
	LastCompactedAt      *time.Time             `json:"last_compacted_at,omitempty"`
	AutoCompactEnabled   bool                   `json:"auto_compact_enabled"`
	AutoCompactThreshold int                    `json:"auto_compact_threshold"`
	Bots                 []BotContextWindowView `json:"bots"`
}

// ModelContextLimitTokens returns the fallback context window size in tokens
// when neither a live provider response nor the local CLI model catalog
// supplied an explicit context window.
func ModelContextLimitTokens(harnessID configuration.HarnessID, modelID string) int64 {
	m := strings.ToLower(strings.TrimSpace(modelID))
	h := configuration.HarnessID(strings.ToLower(strings.TrimSpace(string(harnessID))))

	// Explicit 1M models (Gemini, Antigravity, Claude 4.6/5.x/Fable, 1m variants).
	if strings.Contains(m, "1m") || strings.Contains(m, "gemini") || h == configuration.Antigravity {
		return 1_000_000
	}
	if strings.Contains(m, "claude") || h == configuration.Claude {
		if strings.Contains(m, "-5-") || strings.Contains(m, "-4-6") || strings.Contains(m, "fable") {
			return 1_000_000
		}
		return 200_000
	}
	if strings.Contains(m, "-sol") || strings.Contains(m, "-terra") {
		return 500_000
	}
	if strings.Contains(m, "gpt-5.4") || strings.Contains(m, "gpt-5.3") || strings.Contains(m, "gpt-5.2") {
		return 400_000
	}
	if strings.Contains(m, "astra") || strings.Contains(m, "codex") || strings.Contains(m, "gpt-6") || strings.Contains(m, "gpt-5") || h == configuration.Codex {
		return 272_000
	}
	if strings.Contains(m, "gpt-4.1") {
		return 1_000_000
	}
	if strings.Contains(m, "gpt-4o") || strings.Contains(m, "o3") || strings.Contains(m, "o4") {
		return 128_000
	}
	if strings.Contains(m, "deepseek") || strings.Contains(m, "qwen") || strings.Contains(m, "llama") {
		return 128_000
	}
	return 200_000
}

// ComputeContextOccupancyTokens estimates total context window occupancy from a
// turn's provider usage counters without double-counting cached tokens on
// providers where InputTokens already includes cached reads.
func ComputeContextOccupancyTokens(harnessID configuration.HarnessID, u TurnTokenUsage) int64 {
	if u.ContextTokens > 0 {
		return u.ContextTokens
	}
	in := maxInt64(0, u.InputTokens)
	out := maxInt64(0, u.OutputTokens)
	cacheRead := maxInt64(0, u.CacheReadTokens)
	cacheWrite := maxInt64(0, u.CacheWriteTokens)

	if configuration.HarnessID(strings.ToLower(strings.TrimSpace(string(harnessID)))) == configuration.Claude {
		return in + cacheRead + cacheWrite + out
	}
	// OpenAI / Codex / Gemini report cached_read_tokens as a subset of input_tokens.
	effectiveInput := in
	if cacheRead > effectiveInput {
		effectiveInput = cacheRead
	}
	return effectiveInput + out
}

// ComputeContextUsagePercent returns a clamped 0..100 percentage rounded to 1 decimal place.
func ComputeContextUsagePercent(usedTokens, limitTokens int64) float64 {
	if usedTokens <= 0 || limitTokens <= 0 {
		return 0
	}
	pct := (float64(usedTokens) / float64(limitTokens)) * 100.0
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*10) / 10
}

// EstimateConversationTokens estimates the token footprint of a compaction
// checkpoint plus trailing uncompacted messages using a 4-bytes/token heuristic.
func EstimateConversationTokens(cp *CompactionCheckpoint, msgs []Message) int64 {
	var totalBytes int64
	var compactedThrough int64
	if cp != nil && strings.TrimSpace(cp.Summary) != "" {
		compactedThrough = cp.ThroughSequence
		totalBytes += int64(len(cp.Summary))
	}
	for _, m := range msgs {
		if m.Sequence <= compactedThrough {
			continue
		}
		totalBytes += int64(len(m.Content)) + 24
	}
	if totalBytes == 0 {
		return 0
	}
	return (totalBytes + 3) / 4
}

// BuildEstimatedContextBreakdown constructs a transparent estimated category
// breakdown when a provider does not expose native get_context_usage categories.
func BuildEstimatedContextBreakdown(
	usedTokens, limitTokens int64,
	autoCompactThresholdPct int,
	messagesTokens, systemPromptTokens int64,
) []ContextBreakdownItem {
	if limitTokens <= 0 {
		return nil
	}
	if autoCompactThresholdPct <= 0 || autoCompactThresholdPct >= 100 {
		autoCompactThresholdPct = DefaultAutoCompactThresholdPercent
	}
	bufferTokens := (limitTokens * int64(100-autoCompactThresholdPct)) / 100
	msgTok := maxInt64(0, messagesTokens)
	sysTok := maxInt64(0, systemPromptTokens)
	if usedTokens > msgTok+sysTok {
		// Attribute remaining measured provider prompt tokens (tool outputs, etc.) to Messages.
		msgTok = usedTokens - sysTok
	}
	if usedTokens <= 0 {
		msgTok = 0
		sysTok = 0
	}
	freeTokens := limitTokens - msgTok - sysTok - bufferTokens
	if freeTokens < 0 {
		freeTokens = 0
	}

	items := []ContextBreakdownItem{
		{
			ID:      "messages",
			Name:    "Messages",
			Tokens:  msgTok,
			Percent: ComputeContextUsagePercent(msgTok, limitTokens),
		},
		{
			ID:      "free_space",
			Name:    "Free space",
			Tokens:  freeTokens,
			Percent: ComputeContextUsagePercent(freeTokens, limitTokens),
		},
		{
			ID:      "autocompact_buffer",
			Name:    "Autocompact buffer",
			Tokens:  bufferTokens,
			Percent: ComputeContextUsagePercent(bufferTokens, limitTokens),
		},
	}
	if sysTok > 0 {
		items = append(items, ContextBreakdownItem{
			ID:      "system_prompt",
			Name:    "System prompt & SOUL",
			Tokens:  sysTok,
			Percent: ComputeContextUsagePercent(sysTok, limitTokens),
		})
	}
	return items
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
