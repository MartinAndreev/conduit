package claude

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

var _ provider.ContextUsageReporter = (*session)(nil)

// GetContextUsage queries Claude Code's native `get_context_usage` control
// request for the live session's exact effective context window (honoring
// smaller configured windows such as 400k/200k vs 1M) and per-category token
// breakdown (Messages, Skills, System prompt, MCP instructions, deferred MCP tools).
func (s *session) GetContextUsage(ctx context.Context) (provider.ContextUsageReport, bool) {
	if s == nil || s.transport == nil {
		return provider.ContextUsageReport{}, false
	}
	raw, _, err := s.transport.control(ctx, map[string]any{
		"subtype": "get_context_usage",
		"detail":  "summary",
	})
	if err != nil || len(raw) == 0 {
		return provider.ContextUsageReport{}, false
	}
	return parseContextUsageResponse(raw)
}

func parseContextUsageResponse(raw json.RawMessage) (provider.ContextUsageReport, bool) {
	var payload struct {
		Model                string   `json:"model"`
		TotalTokens          *int64   `json:"totalTokens"`
		RawMaxTokens         *int64   `json:"rawMaxTokens"`
		MaxTokens            *int64   `json:"maxTokens"`
		Percentage           *float64 `json:"percentage"`
		IsAutoCompactEnabled bool     `json:"isAutoCompactEnabled"`
		AutoCompactThreshold *int64   `json:"autoCompactThreshold"`
		Categories           []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Tokens     *int64 `json:"tokens"`
			IsDeferred bool   `json:"isDeferred"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return provider.ContextUsageReport{}, false
	}
	if payload.TotalTokens == nil || *payload.TotalTokens < 0 {
		return provider.ContextUsageReport{}, false
	}
	var window int64
	if payload.RawMaxTokens != nil && *payload.RawMaxTokens > 0 {
		window = *payload.RawMaxTokens
	} else if payload.MaxTokens != nil && *payload.MaxTokens > 0 {
		window = *payload.MaxTokens
	}
	if window <= 0 {
		return provider.ContextUsageReport{}, false
	}
	used := *payload.TotalTokens
	var pct float64
	if payload.Percentage != nil && *payload.Percentage >= 0 {
		pct = math.Round((*payload.Percentage)*10) / 10
	} else {
		pct = math.Round((float64(used)/float64(window)*100.0)*10) / 10
	}
	if pct > 100 {
		pct = 100
	}

	limit := len(payload.Categories)
	if limit > 64 {
		limit = 64
	}
	cats := make([]provider.ContextUsageCategory, 0, limit)
	for i := 0; i < limit; i++ {
		c := payload.Categories[i]
		name := strings.Join(strings.Fields(strings.TrimSpace(c.Name)), " ")
		if name == "" || c.Tokens == nil || *c.Tokens < 0 {
			continue
		}
		if len(name) > 80 {
			name = name[:80]
		}
		id := strings.TrimSpace(c.ID)
		if len(id) > 48 {
			id = id[:48]
		}
		cats = append(cats, provider.ContextUsageCategory{
			ID:       id,
			Name:     name,
			Tokens:   *c.Tokens,
			Deferred: c.IsDeferred,
		})
	}

	var autoAt int64
	if payload.IsAutoCompactEnabled && payload.AutoCompactThreshold != nil && *payload.AutoCompactThreshold > 0 {
		autoAt = *payload.AutoCompactThreshold
	}

	return provider.ContextUsageReport{
		Model:               strings.TrimSpace(payload.Model),
		UsedTokens:          used,
		WindowTokens:        window,
		Percentage:          pct,
		AutoCompactEnabled:  payload.IsAutoCompactEnabled,
		AutoCompactAtTokens: autoAt,
		Categories:          cats,
	}, true
}
