package workspaceinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

// HarnessInspector discovers installed local CLI harnesses, their real models,
// supported permission modes, local session usage telemetry, and live
// subscription rate limits (Claude OAuth, Codex sessions, Antigravity CLI,
// OpenCode Go).
type HarnessInspector struct {
	HomeDir func() (string, error)
	Now     func() time.Time

	// Optional test hooks for deterministic live-usage unit testing.
	HTTPClient           *http.Client
	ClaudeUsageURL       string
	OpenCodeGoUsageURL   string
	ClaudeTokenLookup    func(ctx context.Context) (token, plan string, ok bool)
	OpenCodeKeyLookup    func(ctx context.Context) (key, orgID string, ok bool)
	OpenCodeKeysLookup   func(ctx context.Context) []openCodeGoCredential
	CodexRateLimitsProbe func(ctx context.Context) ([]byte, bool)

	mu               sync.Mutex
	cachedAt         time.Time
	cachedCatalog    []queries.HarnessCatalogItem
	probeCacheAt     time.Time
	agyCacheAt       time.Time
	cachedAgyUsage   *queries.HarnessQuotaSummaryView
	claudeLiveAt     time.Time
	cachedClaudeLive *queries.HarnessQuotaSummaryView
	codexLiveAt      time.Time
	cachedCodexLive  *queries.HarnessQuotaSummaryView
	ocLiveAt         time.Time
	cachedOCLive     *queries.HarnessQuotaSummaryView
	cachedClaudePln  string
	cachedOCPlan     string
}

func (h *HarnessInspector) home() string {
	if h.HomeDir != nil {
		if d, err := h.HomeDir(); err == nil && d != "" {
			return d
		}
	}
	d, _ := os.UserHomeDir()
	return d
}

func (h *HarnessInspector) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

// DiscoverHarnesses returns installed status, real discovered models, and
// accurate permission modes for Claude, Codex, OpenCode, and Antigravity.
func (h *HarnessInspector) DiscoverHarnesses(ctx context.Context) ([]queries.HarnessCatalogItem, error) {
	var cached []queries.HarnessCatalogItem
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if len(h.cachedCatalog) > 0 && h.now().Sub(h.cachedAt) < 45*time.Second {
			cached = append([]queries.HarnessCatalogItem(nil), h.cachedCatalog...)
		}
		return nil
	})
	if len(cached) > 0 {
		return cached, nil
	}

	home := h.home()
	items := []queries.HarnessCatalogItem{
		h.discoverClaude(home),
		h.discoverCodex(home),
		h.discoverOpenCode(ctx, home),
		h.discoverAntigravity(home),
	}

	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.cachedCatalog = append([]queries.HarnessCatalogItem(nil), items...)
		h.cachedAt = h.now()
		return nil
	})
	return items, nil
}

// ResolveModelContextWindow returns the discovered real context window size in
// tokens for (harnessID, modelID) from the local CLI model catalogs, or 0 if
// unknown.
func (h *HarnessInspector) ResolveModelContextWindow(
	ctx context.Context,
	harnessID configuration.HarnessID,
	modelID string,
) int64 {
	items, err := h.DiscoverHarnesses(ctx)
	if err != nil {
		return 0
	}
	hid := strings.ToLower(strings.TrimSpace(string(harnessID)))
	mid := strings.ToLower(strings.TrimSpace(modelID))
	for _, item := range items {
		if strings.ToLower(item.ID) != hid {
			continue
		}
		for _, m := range item.Models {
			if strings.ToLower(strings.TrimSpace(m.ID)) == mid && m.ContextWindowTokens > 0 {
				return m.ContextWindowTokens
			}
		}
	}
	return 0
}

func findExecutable(name string, fallbacks ...string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil && p != "" {
		return p, true
	}
	for _, candidate := range fallbacks {
		if candidate == "" {
			continue
		}
		// Adds .exe on Windows.
		if p, err := exec.LookPath(candidate); err == nil {
			return p, true
		}
	}
	return "", false
}

func (h *HarnessInspector) discoverClaude(home string) queries.HarnessCatalogItem {
	exe, installed := findExecutable("claude", filepath.Join(home, ".local", "bin", "claude"))
	seen := make(map[string]bool)
	models := make([]queries.HarnessModelOption, 0, 8)
	addModel := func(id, label string, ctxWindow int64, effortLevels []string, defaultEffort string, speedModes []queries.HarnessSpeedMode) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if label == "" {
			label = id
		}
		models = append(models, queries.HarnessModelOption{
			ID:                  id,
			Label:               label,
			ProviderID:          "anthropic",
			ContextWindowTokens: ctxWindow,
			EffortLevels:        append([]string(nil), effortLevels...),
			DefaultEffort:       strings.TrimSpace(defaultEffort),
			SpeedModes:          append([]queries.HarnessSpeedMode(nil), speedModes...),
		})
	}
	discoveredEffortLevels := []string{"low", "medium", "high", "xhigh"}

	// 1. Read Claude Code's own local model catalog (~/.claude/cache/model-catalog/*-cc.json).
	if catalogMatches, err := filepath.Glob(filepath.Join(home, ".claude", "cache", "model-catalog", "*-cc.json")); err == nil {
		sort.Strings(catalogMatches)
		for _, p := range catalogMatches {
			raw, rerr := os.ReadFile(p)
			if rerr != nil || len(raw) > 2*1024*1024 {
				continue
			}
			var doc struct {
				Catalog struct {
					Config struct {
						Models []struct {
							ID       string `json:"id"`
							Name     string `json:"name"`
							FastMode *struct {
								Name    string `json:"name"`
								Options []struct {
									ID            string `json:"id"`
									Name          string `json:"name"`
									SelectorLabel string `json:"selector_label"`
								} `json:"options"`
							} `json:"fast_mode"`
							Runtime struct {
								MaxInputTokens int64    `json:"max_input_tokens"`
								EffortLevels   []string `json:"effort_levels"`
								DefaultEffort  string   `json:"default_effort"`
							} `json:"runtime"`
						} `json:"models"`
					} `json:"config"`
				} `json:"catalog"`
			}
			if json.Unmarshal(raw, &doc) == nil {
				for _, m := range doc.Catalog.Config.Models {
					label := m.ID
					if m.Name != "" && m.Name != m.ID {
						label = m.Name + " (" + m.ID + ")"
					}
					var speeds []queries.HarnessSpeedMode
					if m.FastMode != nil {
						for _, opt := range m.FastMode.Options {
							id := strings.ToLower(strings.TrimSpace(opt.ID))
							if id == "" || id == "off" || id == "standard" {
								continue
							}
							lbl := strings.TrimSpace(opt.SelectorLabel)
							if lbl == "" {
								lbl = strings.TrimSpace(opt.Name)
							}
							if lbl == "" {
								lbl = id
							}
							speeds = append(speeds, queries.HarnessSpeedMode{
								ID:          id,
								Label:       lbl,
								Description: "Faster responses, increased usage",
							})
						}
					}
					addModel(m.ID, label, m.Runtime.MaxInputTokens, m.Runtime.EffortLevels, m.Runtime.DefaultEffort, speeds)
					if len(m.Runtime.EffortLevels) > len(discoveredEffortLevels) {
						discoveredEffortLevels = append([]string(nil), m.Runtime.EffortLevels...)
					}
				}
			}
		}
	}

	// 2. Read configured default model from user-owned ~/.claude/settings.json.
	if raw, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); err == nil && len(raw) < 512*1024 {
		var cfg struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(raw, &cfg) == nil && cfg.Model != "" {
			addModel(cfg.Model, cfg.Model+" (configured)", 0, discoveredEffortLevels, "medium", nil)
		}
	}

	// 3. Collect recently observed Claude CLI model IDs from local project session logs.
	for _, m := range scanRecentClaudeModels(home, 8) {
		addModel(m, m, 0, discoveredEffortLevels, "medium", nil)
	}

	if len(models) == 0 {
		for _, fallback := range []string{"claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5", "default"} {
			addModel(fallback, fallback, 0, []string{"low", "medium", "high", "max"}, "high", nil)
		}
	}

	return queries.HarnessCatalogItem{
		ID:               "claude",
		Label:            "Claude",
		Installed:        installed,
		ExecutablePath:   exe,
		SupportsReadOnly: false,
		EffortLevels:     discoveredEffortLevels,
		PermissionModes: []queries.HarnessPermissionMode{
			{ID: "plan", Label: "Plan (read-only analysis)", Writable: false},
			{ID: "acceptEdits", Label: "Accept edits (approval-gated)", Writable: true},
			{ID: "auto", Label: "Auto (sandboxed tools)", Writable: true},
		},
		Models: models,
	}
}

func (h *HarnessInspector) discoverCodex(home string) queries.HarnessCatalogItem {
	exe, installed := findExecutable("codex", filepath.Join(home, ".local", "bin", "codex"))
	models := make([]queries.HarnessModelOption, 0, 16)
	seen := make(map[string]bool)

	codexEffortLevels := []string{"low", "medium", "high", "xhigh"}

	// Read Codex CLI's own local models_cache.json (public model catalog, zero credentials).
	if raw, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json")); err == nil && len(raw) < 4*1024*1024 {
		var cache struct {
			Models []struct {
				Slug                     string `json:"slug"`
				DisplayName              string `json:"display_name"`
				Visibility               string `json:"visibility"`
				ContextWindow            int64  `json:"context_window"`
				DefaultReasoningLevel    string `json:"default_reasoning_level"`
				SupportedReasoningLevels []struct {
					Effort string `json:"effort"`
				} `json:"supported_reasoning_levels"`
				ServiceTiers []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"service_tiers"`
				AdditionalSpeedTiers []string `json:"additional_speed_tiers"`
			} `json:"models"`
		}
		if json.Unmarshal(raw, &cache) == nil {
			for _, m := range cache.Models {
				if m.Slug == "" || seen[m.Slug] {
					continue
				}
				if m.Visibility != "" && m.Visibility != "list" {
					continue
				}
				seen[m.Slug] = true
				label := m.DisplayName
				if label == "" {
					label = m.Slug
				}
				efforts := make([]string, 0, len(m.SupportedReasoningLevels))
				for _, r := range m.SupportedReasoningLevels {
					if e := strings.ToLower(strings.TrimSpace(r.Effort)); e != "" {
						efforts = append(efforts, e)
					}
				}
				if len(efforts) > len(codexEffortLevels) {
					codexEffortLevels = append([]string(nil), efforts...)
				}
				speedSeen := make(map[string]bool)
				var speeds []queries.HarnessSpeedMode
				for _, st := range m.ServiceTiers {
					rawID := strings.ToLower(strings.TrimSpace(st.ID))
					if rawID == "" || rawID == "default" || rawID == "standard" {
						continue
					}
					// Normalize Codex "priority" tier to "fast" when its label is Fast
					// or additional_speed_tiers includes "fast".
					normID := rawID
					if rawID == "priority" && strings.EqualFold(strings.TrimSpace(st.Name), "fast") {
						normID = "fast"
					}
					if speedSeen[normID] {
						continue
					}
					speedSeen[normID] = true
					name := strings.TrimSpace(st.Name)
					if name == "" {
						name = normID
					}
					speeds = append(speeds, queries.HarnessSpeedMode{
						ID:          normID,
						Label:       name,
						Description: strings.TrimSpace(st.Description),
					})
				}
				for _, tier := range m.AdditionalSpeedTiers {
					id := strings.ToLower(strings.TrimSpace(tier))
					if id == "" || id == "default" || id == "standard" || speedSeen[id] {
						continue
					}
					speedSeen[id] = true
					lbl := strings.ToUpper(id[:1]) + id[1:]
					if id == "ultrafast" {
						lbl = "Ultrafast"
					}
					speeds = append(speeds, queries.HarnessSpeedMode{
						ID:    id,
						Label: lbl,
					})
				}
				models = append(models, queries.HarnessModelOption{
					ID:                  m.Slug,
					Label:               label,
					ProviderID:          "openai",
					ContextWindowTokens: m.ContextWindow,
					EffortLevels:        efforts,
					DefaultEffort:       strings.ToLower(strings.TrimSpace(m.DefaultReasoningLevel)),
					SpeedModes:          speeds,
				})
			}
		}
	}

	if len(models) == 0 {
		for _, fallback := range []string{"gpt-5.3-codex", "gpt-5.2-codex", "o4-mini"} {
			models = append(models, queries.HarnessModelOption{
				ID:           fallback,
				Label:        fallback,
				ProviderID:   "openai",
				EffortLevels: []string{"low", "medium", "high", "xhigh"},
			})
		}
	}

	return queries.HarnessCatalogItem{
		ID:               "codex",
		Label:            "Codex",
		Installed:        installed,
		ExecutablePath:   exe,
		SupportsReadOnly: true,
		EffortLevels:     codexEffortLevels,
		PermissionModes: []queries.HarnessPermissionMode{
			{ID: "read-only", Label: "Read-only sandbox (safe audit)", Writable: false},
			{ID: "workspace-write", Label: "Workspace write (approval-gated)", Writable: true},
			{ID: "full-access", Label: "Full access (unrestricted)", Writable: true},
		},
		Models: models,
	}
}

func (h *HarnessInspector) discoverOpenCode(ctx context.Context, home string) queries.HarnessCatalogItem {
	exe, installed := findExecutable(
		"opencode",
		filepath.Join(home, ".opencode", "bin", "opencode"),
		filepath.Join(home, ".local", "bin", "opencode"),
	)
	models := make([]queries.HarnessModelOption, 0, 160)
	if installed {
		runCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(runCtx, exe, "models")
		if out, err := cmd.Output(); err == nil {
			seen := make(map[string]bool)
			sc := bufio.NewScanner(strings.NewReader(string(out)))
			for sc.Scan() && len(models) < 500 {
				line := strings.TrimSpace(sc.Text())
				if line == "" || strings.HasPrefix(line, "#") || strings.ContainsAny(line, " \t") {
					continue
				}
				if seen[line] {
					continue
				}
				seen[line] = true
				providerID := ""
				if parts := strings.SplitN(line, "/", 2); len(parts) == 2 {
					providerID = parts[0]
				}
				models = append(models, queries.HarnessModelOption{
					ID:         line,
					Label:      line,
					ProviderID: providerID,
				})
			}
		}
	}
	if len(models) == 0 {
		models = append(models,
			queries.HarnessModelOption{ID: "google/gemini-2.5-pro", Label: "google/gemini-2.5-pro", ProviderID: "google"},
			queries.HarnessModelOption{ID: "deepseek/deepseek-r1", Label: "deepseek/deepseek-r1", ProviderID: "deepseek"},
		)
	}

	return queries.HarnessCatalogItem{
		ID:               "opencode",
		Label:            "OpenCode",
		Installed:        installed,
		ExecutablePath:   exe,
		SupportsReadOnly: false,
		EffortLevels:     []string{"low", "medium", "high", "xhigh"},
		PermissionModes: []queries.HarnessPermissionMode{
			{ID: "ask", Label: "Ask before write (approval-gated)", Writable: true},
			{ID: "auto", Label: "Workspace write (auto)", Writable: true},
		},
		Models: models,
	}
}

func (h *HarnessInspector) discoverAntigravity(home string) queries.HarnessCatalogItem {
	exe, installed := findExecutable("agy", filepath.Join(home, ".local", "bin", "agy"))
	agyEfforts := []string{"none", "low", "medium", "high", "xhigh", "max"}
	models := []queries.HarnessModelOption{
		{ID: "gemini-neon", Label: "Gemini Neon", ProviderID: "google", ContextWindowTokens: 1_000_000, EffortLevels: agyEfforts, DefaultEffort: "high"},
		{ID: "gemini-carbon", Label: "Gemini Carbon", ProviderID: "google", ContextWindowTokens: 1_000_000, EffortLevels: agyEfforts, DefaultEffort: "high"},
		{ID: "gemini-helium", Label: "Gemini Helium", ProviderID: "google", ContextWindowTokens: 1_000_000, EffortLevels: agyEfforts, DefaultEffort: "high"},
		{ID: "gemini-hydrogen", Label: "Gemini Hydrogen", ProviderID: "google", ContextWindowTokens: 1_000_000, EffortLevels: agyEfforts, DefaultEffort: "high"},
	}
	return queries.HarnessCatalogItem{
		ID:               "antigravity",
		Label:            "Antigravity",
		Installed:        installed,
		ExecutablePath:   exe,
		SupportsReadOnly: false,
		EffortLevels:     agyEfforts,
		PermissionModes: []queries.HarnessPermissionMode{
			{ID: "plan", Label: "Plan (read-only)", Writable: false},
			{ID: "accept-edits", Label: "Accept edits (approval-gated)", Writable: true},
			{ID: "auto", Label: "Auto (full tools)", Writable: true},
		},
		Models: models,
	}
}

// ReadLocalHarnessUsage aggregates local CLI session usage telemetry together
// with live subscription quota percentages (Claude OAuth, Codex rate_limits,
// Antigravity CLI, OpenCode Go) concurrently across all detected harnesses.
func (h *HarnessInspector) ReadLocalHarnessUsage(
	ctx context.Context,
	since, until time.Time,
) ([]queries.HarnessQuotaSummaryView, error) {
	home := h.home()
	now := time.Now().UTC()
	if h.Now != nil {
		now = h.Now().UTC()
	}

	var (
		slots   [4]queries.HarnessQuotaSummaryView
		present [4]bool
		wg      sync.WaitGroup
	)

	// 0: Claude (live OAuth usage merged with local JSONL telemetry)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, claudeInstalled := findExecutable("claude", filepath.Join(home, ".local", "bin", "claude"))
		localSummary, localOK := readClaudeLocalUsage(ctx, home, now, since, until, claudeInstalled)
		liveSummary, problem := h.fetchClaudeLiveUsage(ctx, home, now)
		if problem == "" {
			merged := localSummary
			merged.HarnessID = "claude"
			merged.Installed = claudeInstalled || liveSummary.Installed
			merged.Source = liveSummary.Source
			merged.UsedPercent = liveSummary.UsedPercent
			merged.PrimaryResetsAt = liveSummary.PrimaryResetsAt
			merged.ExtraUsage = liveSummary.ExtraUsage
			merged.UpdatedAt = liveSummary.UpdatedAt
			if len(liveSummary.Windows) > 0 {
				merged.Windows = liveSummary.Windows
			}
			if liveSummary.PlanType != "" {
				merged.PlanType = liveSummary.PlanType
			} else if claudeInstalled {
				if plan := h.probeClaudePlan(ctx, home); plan != "" {
					merged.PlanType = plan
				}
			}
			slots[0] = merged
			present[0] = true
			return
		}
		if localOK {
			localSummary.LiveProblem = problem
			if claudeInstalled && localSummary.PlanType == "" {
				if plan := h.probeClaudePlan(ctx, home); plan != "" {
					localSummary.PlanType = plan
				}
			}
			slots[0] = localSummary
			present[0] = true
		}
	}()

	// 1: Codex (live app-server RPC merged with local session logs)
	wg.Add(1)
	go func() {
		defer wg.Done()
		codexExe, codexInstalled := findExecutable("codex")
		localSummary, localOK := readCodexLocalUsage(ctx, home, now, since, until, codexInstalled)
		liveSummary, liveOK := h.fetchCodexLiveRateLimits(ctx, codexExe, now)
		if liveOK {
			merged := localSummary
			merged.HarnessID = "codex"
			merged.Installed = codexInstalled || liveSummary.Installed
			merged.Source = liveSummary.Source
			merged.UsedPercent = liveSummary.UsedPercent
			merged.PrimaryResetsAt = liveSummary.PrimaryResetsAt
			merged.UpdatedAt = liveSummary.UpdatedAt
			if liveSummary.PlanType != "" {
				merged.PlanType = liveSummary.PlanType
			}
			if liveSummary.CreditsBalance != nil {
				merged.CreditsBalance = liveSummary.CreditsBalance
			}
			if len(liveSummary.Windows) > 0 {
				merged.Windows = liveSummary.Windows
			}
			slots[1] = merged
			present[1] = true
			return
		}
		if localOK {
			slots[1] = localSummary
			present[1] = true
		}
	}()

	// 2: Antigravity (official `agy usage --json`)
	wg.Add(1)
	go func() {
		defer wg.Done()
		agyExe, agyInstalled := findExecutable("agy", filepath.Join(home, ".local", "bin", "agy"))
		if agyInstalled {
			slots[2] = h.readAntigravityLocalUsage(ctx, agyExe, now)
			present[2] = true
		}
	}()

	// 3: OpenCode Go (live OpenCode Go usage merged with local opencode.db telemetry)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ocExe, openCodeInstalled := findExecutable("opencode", filepath.Join(home, ".opencode", "bin", "opencode"), filepath.Join(home, ".local", "bin", "opencode"))
		localSummary, localOK := readOpenCodeLocalUsage(ctx, home, now, since, until, openCodeInstalled)
		liveSummary, liveOK := h.fetchOpenCodeGoLiveUsage(ctx, home, now)
		if liveOK {
			merged := localSummary
			merged.HarnessID = "opencode"
			merged.Installed = openCodeInstalled || liveSummary.Installed
			merged.Source = liveSummary.Source
			merged.PlanType = liveSummary.PlanType
			merged.UsedPercent = liveSummary.UsedPercent
			merged.PrimaryResetsAt = liveSummary.PrimaryResetsAt
			merged.UpdatedAt = liveSummary.UpdatedAt
			if len(liveSummary.Windows) > 0 {
				merged.Windows = liveSummary.Windows
			}
			slots[3] = merged
			present[3] = true
			return
		}
		if localOK {
			if openCodeInstalled && localSummary.PlanType == "" {
				if plan := h.probeOpenCodePlan(ctx, ocExe); plan != "" {
					localSummary.PlanType = plan
				}
			}
			slots[3] = localSummary
			present[3] = true
		}
	}()

	wg.Wait()

	out := make([]queries.HarnessQuotaSummaryView, 0, 4)
	for i := range slots {
		if present[i] {
			out = append(out, slots[i])
		}
	}
	return out, nil
}

// ParseAntigravityUsageJSON parses the official `agy usage --json` output into a
// normalized HarnessQuotaSummaryView with live subscription used percentages
// and exact bucket reset timestamps.
func ParseAntigravityUsageJSON(raw []byte, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	var doc struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string  `json:"id"`
						Name              string  `json:"name"`
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         string  `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Command.Data.Groups) == 0 {
		return queries.HarnessQuotaSummaryView{}, false
	}

	ts := now.UTC()
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "antigravity",
		Installed: true,
		Source:    "cli_usage",
		UpdatedAt: &ts,
	}

	var headlinePct *float64
	var headlineReset *time.Time
	var headlineGroup string
	var windows []queries.HarnessQuotaWindowView

	for _, grp := range doc.Command.Data.Groups {
		shortGroup := grp.Name
		if strings.HasPrefix(strings.ToLower(shortGroup), "gemini") {
			shortGroup = "Gemini"
		} else if strings.Contains(strings.ToLower(shortGroup), "claude") {
			shortGroup = "Claude/GPT"
		}
		for _, b := range grp.Buckets {
			rem := b.RemainingFraction
			if rem < 0 {
				rem = 0
			}
			if rem > 1 {
				rem = 1
			}
			usedPct := (1.0 - rem) * 100.0
			winMins := 10080
			winLabel := shortGroup + " · Weekly"
			if strings.EqualFold(b.Window, "5h") {
				winMins = 300
				winLabel = shortGroup + " · 5h"
			}
			pctCopy := usedPct
			w := queries.HarnessQuotaWindowView{
				ID:            b.ID,
				Label:         winLabel,
				WindowMinutes: winMins,
				UsedPercent:   &pctCopy,
			}
			if strings.TrimSpace(b.ResetTime) != "" {
				if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(b.ResetTime)); err == nil && parsed.Unix() > 0 {
					// Untouched buckets report Unix epoch 0; only set resets_at for active windows.
					rt := parsed.UTC()
					w.ResetsAt = &rt
				}
			}
			windows = append(windows, w)

			// Pick the weekly bucket with highest consumption (preferring Gemini on tie).
			if strings.EqualFold(b.Window, "weekly") {
				if headlinePct == nil || usedPct > *headlinePct || (usedPct == *headlinePct && shortGroup == "Gemini") {
					p := usedPct
					headlinePct = &p
					headlineReset = w.ResetsAt
					headlineGroup = shortGroup
				}
			}
		}
	}

	if headlinePct != nil {
		summary.UsedPercent = headlinePct
		summary.PrimaryResetsAt = headlineReset
		if headlineGroup != "" {
			summary.PlanType = headlineGroup
		}
	}
	summary.Windows = windows
	return summary, true
}

func (h *HarnessInspector) readAntigravityLocalUsage(ctx context.Context, exe string, now time.Time) queries.HarnessQuotaSummaryView {
	var cached *queries.HarnessQuotaSummaryView
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.cachedAgyUsage != nil && now.Sub(h.agyCacheAt) < liveUsageCacheTTL {
			cp := *h.cachedAgyUsage
			cached = &cp
		}
		return nil
	})
	if cached != nil {
		return *cached
	}

	ts := now
	fallback := queries.HarnessQuotaSummaryView{
		HarnessID: "antigravity",
		Installed: true,
		Source:    "local_cli",
		UpdatedAt: &ts,
	}
	if exe == "" {
		return fallback
	}

	runCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, exe, "usage", "--json").Output()
	if err != nil {
		return fallback
	}
	parsed, ok := ParseAntigravityUsageJSON(out, now)
	if !ok {
		return fallback
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		cp := parsed
		h.cachedAgyUsage = &cp
		h.agyCacheAt = now
		return nil
	})
	return parsed
}

func (h *HarnessInspector) probeClaudePlan(ctx context.Context, home string) string {
	now := h.now()
	var cached string
	var fresh bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if !h.probeCacheAt.IsZero() && now.Sub(h.probeCacheAt) < 60*time.Second && h.cachedClaudePln != "" {
			cached = h.cachedClaudePln
			fresh = true
		}
		return nil
	})
	if fresh {
		return cached
	}
	exe, ok := findExecutable("claude", filepath.Join(home, ".local", "bin", "claude"))
	if !ok {
		return ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, exe, "auth", "status").Output()
	if err != nil {
		return ""
	}
	var doc struct {
		LoggedIn         bool   `json:"loggedIn"`
		SubscriptionType string `json:"subscriptionType"`
		PlanTier         string `json:"planTier"`
	}
	if json.Unmarshal(out, &doc) != nil || !doc.LoggedIn {
		return ""
	}
	plan := strings.TrimSpace(doc.SubscriptionType)
	if plan == "" {
		plan = strings.TrimSpace(doc.PlanTier)
	}
	if plan != "" {
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			h.cachedClaudePln = plan
			h.probeCacheAt = now
			return nil
		})
	}
	return plan
}

func (h *HarnessInspector) probeOpenCodePlan(ctx context.Context, exe string) string {
	now := h.now()
	var cached string
	var fresh bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if !h.probeCacheAt.IsZero() && now.Sub(h.probeCacheAt) < 60*time.Second && h.cachedOCPlan != "" {
			cached = h.cachedOCPlan
			fresh = true
		}
		return nil
	})
	if fresh {
		return cached
	}
	if exe == "" {
		return ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(runCtx, exe, "auth", "list").Output()
	if err != nil {
		return ""
	}
	lower := strings.ToLower(string(out))
	plan := ""
	if strings.Contains(lower, "opencode") && strings.Contains(lower, "stored") {
		plan = "Go"
	}
	if plan != "" {
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			h.cachedOCPlan = plan
			h.probeCacheAt = now
			return nil
		})
	}
	return plan
}

type timedFile struct {
	path    string
	modTime time.Time
}

func collectRecentJSONL(root string, since time.Time, maxFiles int) []string {
	var files []timedFile
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		if !since.IsZero() && info.ModTime().Before(since) {
			return nil
		}
		files = append(files, timedFile{path: p, modTime: info.ModTime()})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].modTime.After(files[j].modTime) })
	if len(files) > maxFiles {
		files = files[:maxFiles]
	}
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.path)
	}
	return paths
}

func scanRecentClaudeModels(home string, maxFiles int) []string {
	paths := collectRecentJSONL(filepath.Join(home, ".claude", "projects"), time.Time{}, maxFiles)
	seen := make(map[string]bool)
	var models []string
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if !strings.Contains(line, `"model"`) {
				continue
			}
			var obj struct {
				Message struct {
					Model string `json:"model"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(line), &obj) == nil {
				m := strings.TrimSpace(obj.Message.Model)
				if m != "" && !strings.HasPrefix(m, "<") && !seen[m] {
					seen[m] = true
					models = append(models, m)
				}
			}
		}
		_ = f.Close()
	}
	return models
}

func windowLabelForMinutes(mins int) (string, string) {
	switch {
	case mins <= 0:
		return "primary", "Quota"
	case mins <= 360:
		h := mins / 60
		if h <= 0 {
			h = 1
		}
		return strconv.Itoa(h) + "h", strconv.Itoa(h) + "h"
	case mins <= 1500:
		return "24h", "24h"
	case mins >= 9000 && mins <= 11520:
		return "weekly", "Weekly"
	default:
		days := mins / (60 * 24)
		if days >= 1 {
			return strconv.Itoa(days) + "d", strconv.Itoa(days) + "d"
		}
		return strconv.Itoa(mins) + "m", strconv.Itoa(mins) + "m"
	}
}

func readClaudeLocalUsage(ctx context.Context, home string, now, since, until time.Time, installed bool) (queries.HarnessQuotaSummaryView, bool) {
	scanSince := since
	weekAgo := now.Add(-7 * 24 * time.Hour)
	fiveHoursAgo := now.Add(-5 * time.Hour)
	if weekAgo.Before(scanSince) {
		scanSince = weekAgo
	}

	paths := collectRecentJSONL(filepath.Join(home, ".claude", "projects"), scanSince, 60)
	tsNow := now
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "claude",
		Installed: installed,
		Source:    "local_cli",
		UpdatedAt: &tsNow,
	}
	win5h := queries.HarnessQuotaWindowView{ID: "5h", Label: "5h", WindowMinutes: 300}
	winWeek := queries.HarnessQuotaWindowView{ID: "weekly", Label: "Weekly", WindowMinutes: 10080}

	type claudeDedupeEntry struct {
		ts         time.Time
		hasTS      bool
		inTok      int64
		outTok     int64
		cacheRead  int64
		cacheWrite int64
	}
	deduped := make(map[string]*claudeDedupeEntry)
	var anonEntries []claudeDedupeEntry

	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if !strings.Contains(line, `"usage"`) || !strings.Contains(line, `"input_tokens"`) {
				continue
			}
			var obj struct {
				Timestamp string `json:"timestamp"`
				RequestID string `json:"requestId"`
				Message   struct {
					ID    string `json:"id"`
					Model string `json:"model"`
					Usage *struct {
						InputTokens              int64 `json:"input_tokens"`
						OutputTokens             int64 `json:"output_tokens"`
						CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
						CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(line), &obj) != nil || obj.Message.Usage == nil {
				continue
			}
			if strings.TrimSpace(obj.Message.Model) == "<synthetic>" {
				continue
			}
			u := obj.Message.Usage
			ts, tsErr := time.Parse(time.RFC3339Nano, obj.Timestamp)
			entry := claudeDedupeEntry{
				ts:         ts,
				hasTS:      tsErr == nil,
				inTok:      u.InputTokens,
				outTok:     u.OutputTokens,
				cacheRead:  u.CacheReadInputTokens,
				cacheWrite: u.CacheCreationInputTokens,
			}

			// Claude repeats usage across streamed assistant content blocks for the same
			// message.id:requestId; count each turn once taking the max per token channel.
			msgID := strings.TrimSpace(obj.Message.ID)
			reqID := strings.TrimSpace(obj.RequestID)
			if msgID != "" || reqID != "" {
				key := msgID + ":" + reqID
				if prev, exists := deduped[key]; exists {
					if entry.inTok > prev.inTok {
						prev.inTok = entry.inTok
					}
					if entry.outTok > prev.outTok {
						prev.outTok = entry.outTok
					}
					if entry.cacheRead > prev.cacheRead {
						prev.cacheRead = entry.cacheRead
					}
					if entry.cacheWrite > prev.cacheWrite {
						prev.cacheWrite = entry.cacheWrite
					}
					if entry.hasTS && (!prev.hasTS || entry.ts.After(prev.ts)) {
						prev.ts = entry.ts
						prev.hasTS = true
					}
					continue
				}
				cp := entry
				deduped[key] = &cp
			} else {
				anonEntries = append(anonEntries, entry)
			}
		}
		_ = f.Close()
	}

	applyEntry := func(e claudeDedupeEntry) {
		if e.hasTS {
			if !e.ts.Before(fiveHoursAgo) && !e.ts.After(now.Add(time.Minute)) {
				win5h.EventCount++
				win5h.InputTokens += e.inTok
				win5h.OutputTokens += e.outTok
				win5h.CacheTokens += e.cacheRead + e.cacheWrite
			}
			if !e.ts.Before(weekAgo) && !e.ts.After(now.Add(time.Minute)) {
				winWeek.EventCount++
				winWeek.InputTokens += e.inTok
				winWeek.OutputTokens += e.outTok
				winWeek.CacheTokens += e.cacheRead + e.cacheWrite
			}
			if e.ts.Before(since) || e.ts.After(until) {
				return
			}
		}
		summary.EventCount++
		summary.InputTokens += e.inTok
		summary.OutputTokens += e.outTok
		summary.CacheReadTokens += e.cacheRead
		summary.CacheWriteTokens += e.cacheWrite
	}
	for _, e := range deduped {
		applyEntry(*e)
	}
	for _, e := range anonEntries {
		applyEntry(e)
	}
	summary.Windows = []queries.HarnessQuotaWindowView{win5h, winWeek}
	return summary, installed || summary.EventCount > 0 || winWeek.EventCount > 0
}

func readCodexLocalUsage(ctx context.Context, home string, now, since, until time.Time, installed bool) (queries.HarnessQuotaSummaryView, bool) {
	scanSince := since
	weekAgo := now.Add(-7 * 24 * time.Hour)
	fiveHoursAgo := now.Add(-5 * time.Hour)
	if weekAgo.Before(scanSince) {
		scanSince = weekAgo
	}

	paths := collectRecentJSONL(filepath.Join(home, ".codex", "sessions"), scanSince, 50)
	if len(paths) == 0 {
		// Fall back to the most recent rollout files just for live rate_limits snapshot.
		paths = collectRecentJSONL(filepath.Join(home, ".codex", "sessions"), time.Time{}, 3)
	}

	tsNow := now
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "codex",
		Installed: installed,
		Source:    "local_cli",
		UpdatedAt: &tsNow,
	}

	type codexBucket struct {
		UsedPercent   float64 `json:"used_percent"`
		WindowMinutes int     `json:"window_minutes"`
		ResetsAt      int64   `json:"resets_at"`
	}

	var latestRateLimitTS time.Time
	var latestPrimary *codexBucket
	var latestSecondary *codexBucket
	hasRateLimit := false

	win5h := queries.HarnessQuotaWindowView{ID: "5h", Label: "5h", WindowMinutes: 300}
	winWeek := queries.HarnessQuotaWindowView{ID: "weekly", Label: "Weekly", WindowMinutes: 10080}

	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if !strings.Contains(line, `"token_count"`) {
				continue
			}
			var obj struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Payload   struct {
					Type string `json:"type"`
					Info *struct {
						LastTokenUsage *struct {
							InputTokens           int64 `json:"input_tokens"`
							CachedInputTokens     int64 `json:"cached_input_tokens"`
							CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
							OutputTokens          int64 `json:"output_tokens"`
						} `json:"last_token_usage"`
					} `json:"info"`
					RateLimits *struct {
						PlanType  string       `json:"plan_type"`
						Primary   *codexBucket `json:"primary"`
						Secondary *codexBucket `json:"secondary"`
						Credits   *struct {
							HasCredits bool   `json:"has_credits"`
							Balance    string `json:"balance"`
						} `json:"credits"`
					} `json:"rate_limits"`
				} `json:"payload"`
			}
			if json.Unmarshal([]byte(line), &obj) != nil || obj.Payload.Type != "token_count" {
				continue
			}
			ts, tsErr := time.Parse(time.RFC3339Nano, obj.Timestamp)
			if obj.Payload.RateLimits != nil && (tsErr != nil || ts.After(latestRateLimitTS)) {
				if tsErr == nil {
					latestRateLimitTS = ts
					snapTS := ts.UTC()
					summary.UpdatedAt = &snapTS
				}
				if obj.Payload.RateLimits.PlanType != "" {
					summary.PlanType = obj.Payload.RateLimits.PlanType
				}
				if obj.Payload.RateLimits.Primary != nil {
					cp := *obj.Payload.RateLimits.Primary
					latestPrimary = &cp
					hasRateLimit = true
				}
				if obj.Payload.RateLimits.Secondary != nil {
					cp := *obj.Payload.RateLimits.Secondary
					latestSecondary = &cp
					hasRateLimit = true
				}
				if obj.Payload.RateLimits.Credits != nil && obj.Payload.RateLimits.Credits.Balance != "" {
					if bal, perr := strconv.ParseFloat(obj.Payload.RateLimits.Credits.Balance, 64); perr == nil {
						summary.CreditsBalance = &bal
					}
				}
			}
			if obj.Payload.Info != nil && obj.Payload.Info.LastTokenUsage != nil {
				u := obj.Payload.Info.LastTokenUsage
				if tsErr == nil {
					if !ts.Before(fiveHoursAgo) && !ts.After(now.Add(time.Minute)) {
						win5h.EventCount++
						win5h.InputTokens += u.InputTokens
						win5h.OutputTokens += u.OutputTokens
						win5h.CacheTokens += u.CachedInputTokens + u.CacheWriteInputTokens
					}
					if !ts.Before(weekAgo) && !ts.After(now.Add(time.Minute)) {
						winWeek.EventCount++
						winWeek.InputTokens += u.InputTokens
						winWeek.OutputTokens += u.OutputTokens
						winWeek.CacheTokens += u.CachedInputTokens + u.CacheWriteInputTokens
					}
				}
				if tsErr == nil && (ts.Before(since) || ts.After(until)) {
					continue
				}
				summary.EventCount++
				summary.InputTokens += u.InputTokens
				summary.OutputTokens += u.OutputTokens
				summary.CacheReadTokens += u.CachedInputTokens
				summary.CacheWriteTokens += u.CacheWriteInputTokens
			}
		}
		_ = f.Close()
	}

	var windows []queries.HarnessQuotaWindowView
	appendCodexBucket := func(b *codexBucket) {
		if b == nil {
			return
		}
		id, label := windowLabelForMinutes(b.WindowMinutes)
		pct := b.UsedPercent
		w := queries.HarnessQuotaWindowView{
			ID:            id,
			Label:         label,
			WindowMinutes: b.WindowMinutes,
			UsedPercent:   &pct,
		}
		if b.ResetsAt > 0 {
			rt := time.Unix(b.ResetsAt, 0).UTC()
			w.ResetsAt = &rt
		}
		if id == "5h" {
			w.EventCount = win5h.EventCount
			w.InputTokens = win5h.InputTokens
			w.OutputTokens = win5h.OutputTokens
			w.CacheTokens = win5h.CacheTokens
		} else if id == "weekly" {
			w.EventCount = winWeek.EventCount
			w.InputTokens = winWeek.InputTokens
			w.OutputTokens = winWeek.OutputTokens
			w.CacheTokens = winWeek.CacheTokens
		}
		windows = append(windows, w)
	}
	appendCodexBucket(latestPrimary)
	appendCodexBucket(latestSecondary)

	// Prefer the longer (Weekly) bucket as headline summary % when both exist, else Primary.
	headline := latestPrimary
	if latestSecondary != nil && (headline == nil || latestSecondary.WindowMinutes > headline.WindowMinutes) {
		headline = latestSecondary
	}
	if headline != nil {
		pct := headline.UsedPercent
		summary.UsedPercent = &pct
		if headline.ResetsAt > 0 {
			rt := time.Unix(headline.ResetsAt, 0).UTC()
			summary.PrimaryResetsAt = &rt
		}
	}
	if len(windows) == 0 {
		windows = []queries.HarnessQuotaWindowView{win5h, winWeek}
	}
	summary.Windows = windows
	return summary, installed || summary.EventCount > 0 || hasRateLimit
}

func readOpenCodeLocalUsage(ctx context.Context, home string, now, since, until time.Time, installed bool) (queries.HarnessQuotaSummaryView, bool) {
	tsNow := now
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "opencode",
		Installed: installed,
		Source:    "local_cli",
		UpdatedAt: &tsNow,
	}

	dbPath := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if _, err := os.Stat(dbPath); err != nil {
		return summary, installed
	}
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		return summary, installed
	}

	sinceMS := since.UnixMilli()
	untilMS := until.UnixMilli()
	fiveH := now.Add(-5 * time.Hour).UnixMilli()
	week := now.Add(-7 * 24 * time.Hour).UnixMilli()
	minMS := sinceMS
	if week < minMS {
		minMS = week
	}

	// Strictly read-only aggregate on session_message token counters; never queries
	// account, credential, or env_secret tables.
	sql := "SELECT " +
		"SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN 1 ELSE 0 END) AS ev_win, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.input') AS INTEGER),0) ELSE 0 END),0) AS in_win, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.output') AS INTEGER),0) + COALESCE(CAST(json_extract(data,'$.tokens.reasoning') AS INTEGER),0) ELSE 0 END),0) AS out_win, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.cache.read') AS INTEGER),0) ELSE 0 END),0) AS cr_win, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.cache.write') AS INTEGER),0) ELSE 0 END),0) AS cw_win, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(sinceMS, 10) + " AND time_created <= " + strconv.FormatInt(untilMS, 10) + " THEN COALESCE(CAST(json_extract(data,'$.cost') AS REAL),0) ELSE 0 END),0) AS cost_usd, " +
		"SUM(CASE WHEN time_created >= " + strconv.FormatInt(fiveH, 10) + " THEN 1 ELSE 0 END) AS ev_5h, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(fiveH, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.input') AS INTEGER),0) ELSE 0 END),0) AS in_5h, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(fiveH, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.output') AS INTEGER),0) + COALESCE(CAST(json_extract(data,'$.tokens.reasoning') AS INTEGER),0) ELSE 0 END),0) AS out_5h, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(fiveH, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.cache.read') AS INTEGER),0) ELSE 0 END),0) AS c_5h, " +
		"SUM(CASE WHEN time_created >= " + strconv.FormatInt(week, 10) + " THEN 1 ELSE 0 END) AS ev_wk, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(week, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.input') AS INTEGER),0) ELSE 0 END),0) AS in_wk, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(week, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.output') AS INTEGER),0) + COALESCE(CAST(json_extract(data,'$.tokens.reasoning') AS INTEGER),0) ELSE 0 END),0) AS out_wk, " +
		"COALESCE(SUM(CASE WHEN time_created >= " + strconv.FormatInt(week, 10) + " THEN COALESCE(CAST(json_extract(data,'$.tokens.cache.read') AS INTEGER),0) ELSE 0 END),0) AS c_wk " +
		"FROM session_message WHERE time_created >= " + strconv.FormatInt(minMS, 10) + " AND json_extract(data,'$.tokens') IS NOT NULL;"

	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(qctx, sqliteBin, "-readonly", "-json", dbPath, sql).Output()
	if err != nil {
		return summary, installed
	}
	var rows []struct {
		EvWin   int64   `json:"ev_win"`
		InWin   int64   `json:"in_win"`
		OutWin  int64   `json:"out_win"`
		CRWin   int64   `json:"cr_win"`
		CWWin   int64   `json:"cw_win"`
		CostUSD float64 `json:"cost_usd"`
		Ev5h    int64   `json:"ev_5h"`
		In5h    int64   `json:"in_5h"`
		Out5h   int64   `json:"out_5h"`
		C5h     int64   `json:"c_5h"`
		EvWk    int64   `json:"ev_wk"`
		InWk    int64   `json:"in_wk"`
		OutWk   int64   `json:"out_wk"`
		CWk     int64   `json:"c_wk"`
	}
	if json.Unmarshal(out, &rows) == nil && len(rows) > 0 {
		r := rows[0]
		summary.EventCount = r.EvWin
		summary.InputTokens = r.InWin
		summary.OutputTokens = r.OutWin
		summary.CacheReadTokens = r.CRWin
		summary.CacheWriteTokens = r.CWWin
		summary.CostMicroUSD = int64(r.CostUSD * 1_000_000)
		summary.Windows = []queries.HarnessQuotaWindowView{
			{ID: "5h", Label: "5h", WindowMinutes: 300, EventCount: r.Ev5h, InputTokens: r.In5h, OutputTokens: r.Out5h, CacheTokens: r.C5h},
			{ID: "weekly", Label: "Weekly", WindowMinutes: 10080, EventCount: r.EvWk, InputTokens: r.InWk, OutputTokens: r.OutWk, CacheTokens: r.CWk},
		}
	}
	return summary, installed || summary.EventCount > 0
}
