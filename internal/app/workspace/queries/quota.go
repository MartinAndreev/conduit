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
	ProjectID    string
	Window       projectstate.QuotaWindowKind
	ForceRefresh bool
}

// HarnessExtraUsageView describes spend-based overage/extra usage credits
// (such as Claude Max Usage credits "$10.83 / $10.00").
type HarnessExtraUsageView struct {
	Enabled      bool     `json:"enabled"`
	Spent        float64  `json:"spent"`
	SpendLimit   *float64 `json:"spend_limit,omitempty"`
	UsedPercent  *float64 `json:"used_percent,omitempty"`
	CurrencyCode string   `json:"currency_code,omitempty"`
}

// HarnessQuotaWindowView describes a rolling usage or rate-limit window
// (such as 5h or Weekly) rendered inside the Usage popover detail card.
type HarnessQuotaWindowView struct {
	ID            string     `json:"id"`
	Label         string     `json:"label"`
	WindowMinutes int        `json:"window_minutes,omitempty"`
	UsedPercent   *float64   `json:"used_percent,omitempty"`
	ResetsAt      *time.Time `json:"resets_at,omitempty"`
	EventCount    int64      `json:"event_count,omitempty"`
	InputTokens   int64      `json:"input_tokens,omitempty"`
	OutputTokens  int64      `json:"output_tokens,omitempty"`
	CacheTokens   int64      `json:"cache_tokens,omitempty"`
}

// LiveUsageProblem is why a summary has no percentages of the subscription.
type LiveUsageProblem string

const (
	LiveUsageSignedOut   LiveUsageProblem = "signed_out"
	LiveUsageExpired     LiveUsageProblem = "expired"
	LiveUsageUnavailable LiveUsageProblem = "unavailable"
)

// HarnessQuotaSummaryView is a snake_case read-model DTO for one harness bar.
type HarnessQuotaSummaryView struct {
	HarnessID        string                   `json:"harness_id"`
	Installed        bool                     `json:"installed"`
	EventCount       int64                    `json:"event_count"`
	InputTokens      int64                    `json:"input_tokens"`
	OutputTokens     int64                    `json:"output_tokens"`
	CacheReadTokens  int64                    `json:"cache_read_tokens"`
	CacheWriteTokens int64                    `json:"cache_write_tokens"`
	CostMicroUSD     int64                    `json:"cost_micro_usd"`
	DurationMS       int64                    `json:"duration_ms"`
	HopCount         int64                    `json:"hop_count"`
	ErrorCount       int64                    `json:"error_count"`
	Source           string                   `json:"source,omitempty"`
	PlanType         string                   `json:"plan_type,omitempty"`
	UsedPercent      *float64                 `json:"used_percent,omitempty"`
	PrimaryResetsAt  *time.Time               `json:"primary_resets_at,omitempty"`
	CreditsBalance   *float64                 `json:"credits_balance,omitempty"`
	ExtraUsage       *HarnessExtraUsageView   `json:"extra_usage,omitempty"`
	UpdatedAt        *time.Time               `json:"updated_at,omitempty"`
	Windows          []HarnessQuotaWindowView `json:"windows,omitempty"`
	LiveProblem      LiveUsageProblem         `json:"live_problem,omitempty"`
}

// HarnessQuotaView is the read-model returned for the Sidebar Footer Quota Bar.
type HarnessQuotaView struct {
	Window    string                    `json:"window"`
	Since     time.Time                 `json:"since"`
	Until     time.Time                 `json:"until"`
	Summaries []HarnessQuotaSummaryView `json:"summaries"`
}

// LocalHarnessUsagePort reads local harness CLI session usage and live
// subscription rate-limit snapshots.
type LocalHarnessUsagePort interface {
	ReadLocalHarnessUsage(ctx context.Context, since, until time.Time) ([]HarnessQuotaSummaryView, error)
}

// RefreshableLocalHarnessUsagePort is an optional extension implemented by
// LocalHarnessUsagePort adapters that cache live probes and support explicit
// user-triggered cache invalidation.
type RefreshableLocalHarnessUsagePort interface {
	InvalidateUsageCache()
}

// QuotaHandler serves read-only harness usage/quota telemetry queries.
type QuotaHandler struct {
	Telemetry    projectstate.TelemetryStore
	StateService projectstatesvc.Service
	LocalUsage   LocalHarnessUsagePort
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

	var since, until time.Time
	summaries := make([]HarnessQuotaSummaryView, 0, 4)

	if h.Telemetry != nil {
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
		since, until = res.Window.Since, res.Window.Until
		for _, item := range res.Summaries {
			summaries = append(summaries, HarnessQuotaSummaryView{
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
				Source:           "conduit",
			})
		}
	} else {
		if window == projectstate.QuotaWindowMonth {
			until = now
			since = now.Add(-30 * 24 * time.Hour)
		} else {
			since = now.Truncate(24 * time.Hour)
			until = since.Add(24 * time.Hour)
		}
	}

	// Merge read-only local CLI harness usage (e.g. ~/.claude/projects, ~/.codex/sessions)
	// when no Conduit telemetry exists yet for that harness (or attach rate_limits).
	if h.LocalUsage != nil {
		if q.ForceRefresh {
			if ref, ok := h.LocalUsage.(RefreshableLocalHarnessUsagePort); ok {
				ref.InvalidateUsageCache()
			}
		}
		if localItems, lerr := h.LocalUsage.ReadLocalHarnessUsage(ctx, since, until); lerr == nil {
			byID := make(map[string]int, len(summaries))
			for idx, s := range summaries {
				byID[s.HarnessID] = idx
			}
			for _, loc := range localItems {
				if idx, exists := byID[loc.HarnessID]; exists {
					summaries[idx].Installed = summaries[idx].Installed || loc.Installed
					summaries[idx].LiveProblem = loc.LiveProblem
					if summaries[idx].UsedPercent == nil && loc.UsedPercent != nil {
						summaries[idx].UsedPercent = loc.UsedPercent
					}
					if summaries[idx].PrimaryResetsAt == nil && loc.PrimaryResetsAt != nil {
						summaries[idx].PrimaryResetsAt = loc.PrimaryResetsAt
					}
					if summaries[idx].PlanType == "" && loc.PlanType != "" {
						summaries[idx].PlanType = loc.PlanType
					}
					if summaries[idx].CreditsBalance == nil && loc.CreditsBalance != nil {
						summaries[idx].CreditsBalance = loc.CreditsBalance
					}
					if summaries[idx].ExtraUsage == nil && loc.ExtraUsage != nil {
						summaries[idx].ExtraUsage = loc.ExtraUsage
					}
					if summaries[idx].UpdatedAt == nil && loc.UpdatedAt != nil {
						summaries[idx].UpdatedAt = loc.UpdatedAt
					}
					if len(summaries[idx].Windows) == 0 && len(loc.Windows) > 0 {
						summaries[idx].Windows = loc.Windows
					}
				} else {
					summaries = append(summaries, loc)
				}
			}
		}
	}

	return HarnessQuotaView{
		Window:    string(window),
		Since:     since,
		Until:     until,
		Summaries: summaries,
	}, nil
}
