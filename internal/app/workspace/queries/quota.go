package queries

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

// SummarizeQuotaQuery aggregates telemetry usage per harness for a UTC window.
type SummarizeQuotaQuery struct {
	ProjectID string
	Window    projectstate.QuotaWindowKind
}

// HarnessQuotaSummaryView is a snake_case read-model DTO for one harness bar.
type HarnessQuotaSummaryView struct {
	HarnessID        string `json:"harness_id"`
	EventCount       int64  `json:"event_count"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	CostMicroUSD     int64  `json:"cost_micro_usd"`
	DurationMS       int64  `json:"duration_ms"`
	HopCount         int64  `json:"hop_count"`
	ErrorCount       int64  `json:"error_count"`
}

// HarnessQuotaView is the read-model returned for the Sidebar Footer Quota Bar.
type HarnessQuotaView struct {
	Window    string                    `json:"window"`
	Since     time.Time                 `json:"since"`
	Until     time.Time                 `json:"until"`
	Summaries []HarnessQuotaSummaryView `json:"summaries"`
}

// QuotaHandler serves read-only harness usage/quota telemetry queries.
type QuotaHandler struct {
	Telemetry    projectstate.TelemetryStore
	StateService projectstatesvc.Service
	Now          func() time.Time
}

func (h QuotaHandler) SummarizeQuota(ctx context.Context, q SummarizeQuotaQuery) (HarnessQuotaView, error) {
	window := q.Window
	if window == "" {
		window = projectstate.QuotaWindowDay
	}
	now := time.Now().UTC()
	if h.Now != nil {
		now = h.Now().UTC()
	}
	if h.Telemetry == nil {
		dayStart := now.Truncate(24 * time.Hour)
		return HarnessQuotaView{
			Window:    string(window),
			Since:     dayStart,
			Until:     dayStart.Add(24 * time.Hour),
			Summaries: []HarnessQuotaSummaryView{},
		}, nil
	}
	res, err := h.StateService.SummarizeQuota(ctx, projectstatesvc.SummarizeQuotaRequest{
		ProjectID: strings.TrimSpace(q.ProjectID),
		Window: projectstate.QuotaWindowFacts{
			Kind: window,
			Now:  now,
		},
	})
	if err != nil {
		return HarnessQuotaView{}, err
	}
	if res.Window.Kind != projectstate.QuotaWindowValid {
		return HarnessQuotaView{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Window.Reason)
	}
	out := HarnessQuotaView{
		Window:    string(window),
		Since:     res.Window.Since,
		Until:     res.Window.Until,
		Summaries: make([]HarnessQuotaSummaryView, 0, len(res.Summaries)),
	}
	for _, item := range res.Summaries {
		out.Summaries = append(out.Summaries, HarnessQuotaSummaryView{
			HarnessID:        item.HarnessID,
			EventCount:       item.EventCount,
			InputTokens:      item.InputTokens,
			OutputTokens:     item.OutputTokens,
			CacheReadTokens:  item.CacheReadTokens,
			CacheWriteTokens: item.CacheWriteTokens,
			CostMicroUSD:     item.CostMicroUSD,
			DurationMS:       item.DurationMS,
			HopCount:         item.HopCount,
			ErrorCount:       item.ErrorCount,
		})
	}
	return out, nil
}
