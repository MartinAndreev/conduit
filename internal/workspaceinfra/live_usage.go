package workspaceinfra

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	defaultClaudeUsageURL     = "https://api.anthropic.com/api/oauth/usage"
	defaultOpenCodeGoUsageURL = "https://opencode.ai/zen/go/v1/usage"
	claudeOAuthBetaHeader     = "oauth-2025-04-20"
	liveUsageCacheTTL         = 45 * time.Second
	maxLiveUsageBodyBytes     = 1 << 20 // 1 MiB
)

type claudeOAuthCredential struct {
	AccessToken      string
	ExpiresAtMS      int64
	SubscriptionType string
	RateLimitTier    string
}

type openCodeGoCredential struct {
	Key   string
	OrgID string
}

// InvalidateUsageCache clears cached live usage probes so the next quota query
// fetches fresh remote/CLI data immediately.
func (h *HarnessInspector) InvalidateUsageCache() {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.cachedAgyUsage = nil
		h.agyCacheAt = time.Time{}
		h.cachedClaudeLive = nil
		h.claudeLiveAt = time.Time{}
		h.cachedCodexLive = nil
		h.codexLiveAt = time.Time{}
		h.cachedOCLive = nil
		h.ocLiveAt = time.Time{}
		h.cachedClaudePln = ""
		h.cachedOCPlan = ""
		h.probeCacheAt = time.Time{}
		return nil
	})
}

func (h *HarnessInspector) httpClient() *http.Client {
	if h.HTTPClient != nil {
		return h.HTTPClient
	}
	return &http.Client{Timeout: 8 * time.Second}
}

func (h *HarnessInspector) claudeUsageEndpoint() string {
	if strings.TrimSpace(h.ClaudeUsageURL) != "" {
		return strings.TrimSpace(h.ClaudeUsageURL)
	}
	return defaultClaudeUsageURL
}

func (h *HarnessInspector) openCodeGoUsageEndpoint() string {
	if strings.TrimSpace(h.OpenCodeGoUsageURL) != "" {
		return strings.TrimSpace(h.OpenCodeGoUsageURL)
	}
	return defaultOpenCodeGoUsageURL
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func parseRFC3339Ptr(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		u := t.UTC()
		return &u
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u
	}
	return nil
}

// ParseClaudeOAuthCredentialsJSON extracts the OAuth access token and plan metadata
// from a Claude Code credentials JSON document (Keychain or ~/.claude/.credentials.json).
func ParseClaudeOAuthCredentialsJSON(raw []byte) (claudeOAuthCredential, bool) {
	var doc struct {
		ClaudeAiOauth *struct {
			AccessToken      string `json:"accessToken"`
			ExpiresAt        int64  `json:"expiresAt"`
			SubscriptionType string `json:"subscriptionType"`
			RateLimitTier    string `json:"rateLimitTier"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.ClaudeAiOauth == nil {
		return claudeOAuthCredential{}, false
	}
	tok := strings.TrimSpace(doc.ClaudeAiOauth.AccessToken)
	if tok == "" {
		return claudeOAuthCredential{}, false
	}
	return claudeOAuthCredential{
		AccessToken:      tok,
		ExpiresAtMS:      doc.ClaudeAiOauth.ExpiresAt,
		SubscriptionType: strings.TrimSpace(doc.ClaudeAiOauth.SubscriptionType),
		RateLimitTier:    strings.TrimSpace(doc.ClaudeAiOauth.RateLimitTier),
	}, true
}

func (h *HarnessInspector) resolveClaudeOAuthCredential(ctx context.Context, home string, now time.Time) (claudeOAuthCredential, bool) {
	if h.ClaudeTokenLookup != nil {
		if tok, plan, ok := h.ClaudeTokenLookup(ctx); ok && strings.TrimSpace(tok) != "" {
			return claudeOAuthCredential{AccessToken: strings.TrimSpace(tok), SubscriptionType: strings.TrimSpace(plan)}, true
		}
		return claudeOAuthCredential{}, false
	}

	isolatedHome := h.HomeDir != nil
	configDir := ""
	if !isolatedHome {
		configDir = strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	}
	defaultConfigDir := filepath.Join(home, ".claude")
	if configDir == "" {
		configDir = defaultConfigDir
	}

	var keychainCred claudeOAuthCredential
	var hasKeychain bool
	if runtime.GOOS == "darwin" && !isolatedHome {
		services := make([]string, 0, 2)
		if configDir != defaultConfigDir {
			sum := sha256.Sum256([]byte(configDir))
			services = append(services, "Claude Code-credentials-"+hex.EncodeToString(sum[:])[:8])
		}
		services = append(services, "Claude Code-credentials")
		for _, svc := range services {
			kctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			out, err := exec.CommandContext(kctx, "/usr/bin/security", "find-generic-password", "-s", svc, "-w").Output()
			cancel()
			if err != nil || len(out) == 0 {
				continue
			}
			if cred, ok := ParseClaudeOAuthCredentialsJSON(out); ok {
				keychainCred = cred
				hasKeychain = true
				break
			}
		}
	}

	nowMS := now.UnixMilli()
	if hasKeychain && (keychainCred.ExpiresAtMS == 0 || keychainCred.ExpiresAtMS > nowMS) {
		return keychainCred, true
	}

	credFile := filepath.Join(configDir, ".credentials.json")
	if raw, err := os.ReadFile(credFile); err == nil && len(raw) <= maxLiveUsageBodyBytes {
		if fileCred, ok := ParseClaudeOAuthCredentialsJSON(raw); ok {
			if !hasKeychain || fileCred.ExpiresAtMS > keychainCred.ExpiresAtMS {
				return fileCred, true
			}
		}
	}

	if hasKeychain {
		return keychainCred, true
	}

	if !isolatedHome {
		if envTok := strings.TrimSpace(os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")); envTok != "" {
			return claudeOAuthCredential{AccessToken: envTok}, true
		}
	}
	return claudeOAuthCredential{}, false
}

type claudeWindowPayload struct {
	Utilization    *float64 `json:"utilization"`
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       string   `json:"resets_at"`
}

func (p *claudeWindowPayload) percent() (float64, bool) {
	if p == nil {
		return 0, false
	}
	if p.Utilization != nil {
		return clampPercent(*p.Utilization), true
	}
	if p.UsedPercentage != nil {
		return clampPercent(*p.UsedPercentage), true
	}
	return 0, false
}

func parseMoneyValue(raw json.RawMessage) (float64, string, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, "", false
	}
	var num float64
	if err := json.Unmarshal(raw, &num); err == nil && !math.IsNaN(num) && !math.IsInf(num, 0) {
		return num, "", true
	}
	var obj struct {
		AmountMinor *float64 `json:"amount_minor"`
		Exponent    *int     `json:"exponent"`
		Currency    string   `json:"currency"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.AmountMinor != nil {
		exp := 2
		if obj.Exponent != nil && *obj.Exponent >= 0 && *obj.Exponent <= 6 {
			exp = *obj.Exponent
		}
		return *obj.AmountMinor / math.Pow10(exp), strings.TrimSpace(obj.Currency), true
	}
	return 0, "", false
}

// ParseClaudeUsageJSON parses Anthropic's OAuth usage response
// (https://api.anthropic.com/api/oauth/usage) into a normalized
// HarnessQuotaSummaryView with 5h, Weekly, scoped (e.g. Fable) windows and
// optional extra usage credits.
func ParseClaudeUsageJSON(raw []byte, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	var doc struct {
		FiveHour      *claudeWindowPayload `json:"five_hour"`
		SevenDay      *claudeWindowPayload `json:"seven_day"`
		FableWeekly   *claudeWindowPayload `json:"fable_weekly"`
		FableSevenDay *claudeWindowPayload `json:"fable_seven_day"`
		SevenDayFable *claudeWindowPayload `json:"seven_day_fable"`
		Limits        []struct {
			Kind     string   `json:"kind"`
			Percent  *float64 `json:"percent"`
			ResetsAt string   `json:"resets_at"`
			Scope    *struct {
				Model *struct {
					DisplayName string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
		ExtraUsage *struct {
			IsEnabled     bool     `json:"is_enabled"`
			UsedCredits   *float64 `json:"used_credits"`
			MonthlyLimit  *float64 `json:"monthly_limit"`
			DecimalPlaces *int     `json:"decimal_places"`
			Currency      string   `json:"currency"`
			Utilization   *float64 `json:"utilization"`
		} `json:"extra_usage"`
		Spend *struct {
			Enabled bool            `json:"enabled"`
			Used    json.RawMessage `json:"used"`
			Limit   json.RawMessage `json:"limit"`
			Percent *float64        `json:"percent"`
		} `json:"spend"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return queries.HarnessQuotaSummaryView{}, false
	}

	ts := now.UTC()
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "claude",
		Installed: true,
		Source:    "oauth_usage",
		UpdatedAt: &ts,
	}

	var windows []queries.HarnessQuotaWindowView
	var headlinePct *float64
	var headlineReset *time.Time

	if pct, ok := doc.FiveHour.percent(); ok {
		p := pct
		rt := parseRFC3339Ptr(doc.FiveHour.ResetsAt)
		windows = append(windows, queries.HarnessQuotaWindowView{
			ID:            "5h",
			Label:         "5h",
			WindowMinutes: 300,
			UsedPercent:   &p,
			ResetsAt:      rt,
		})
		headlinePct = &p
		headlineReset = rt
	}

	if pct, ok := doc.SevenDay.percent(); ok {
		p := pct
		rt := parseRFC3339Ptr(doc.SevenDay.ResetsAt)
		windows = append(windows, queries.HarnessQuotaWindowView{
			ID:            "weekly",
			Label:         "Weekly",
			WindowMinutes: 10080,
			UsedPercent:   &p,
			ResetsAt:      rt,
		})
		headlinePct = &p
		headlineReset = rt
	}

	// Optional weekly scoped model buckets (e.g. Fable).
	addedFable := false
	for _, lim := range doc.Limits {
		if lim.Kind != "weekly_scoped" || lim.Percent == nil || lim.Scope == nil || lim.Scope.Model == nil {
			continue
		}
		name := strings.TrimSpace(lim.Scope.Model.DisplayName)
		if name == "" {
			continue
		}
		p := clampPercent(*lim.Percent)
		windows = append(windows, queries.HarnessQuotaWindowView{
			ID:            "weekly_" + strings.ToLower(name),
			Label:         name,
			WindowMinutes: 10080,
			UsedPercent:   &p,
			ResetsAt:      parseRFC3339Ptr(lim.ResetsAt),
		})
		if strings.EqualFold(name, "fable") {
			addedFable = true
		}
	}
	if !addedFable {
		for _, cand := range []*claudeWindowPayload{doc.FableWeekly, doc.FableSevenDay, doc.SevenDayFable} {
			if pct, ok := cand.percent(); ok {
				p := pct
				windows = append(windows, queries.HarnessQuotaWindowView{
					ID:            "weekly_fable",
					Label:         "Fable",
					WindowMinutes: 10080,
					UsedPercent:   &p,
					ResetsAt:      parseRFC3339Ptr(cand.ResetsAt),
				})
				break
			}
		}
	}

	// Extra usage / overage credits (spend or extra_usage).
	if doc.Spend != nil && doc.Spend.Enabled {
		spent, curSpent, hasSpent := parseMoneyValue(doc.Spend.Used)
		limit, curLim, hasLimit := parseMoneyValue(doc.Spend.Limit)
		if hasSpent || hasLimit {
			cur := curSpent
			if cur == "" {
				cur = curLim
			}
			if cur == "" {
				cur = "USD"
			}
			extra := &queries.HarnessExtraUsageView{
				Enabled:      true,
				Spent:        spent,
				CurrencyCode: cur,
			}
			if hasLimit && limit > 0 {
				l := limit
				extra.SpendLimit = &l
				pct := clampPercent((spent / limit) * 100.0)
				extra.UsedPercent = &pct
			} else if doc.Spend.Percent != nil {
				pct := clampPercent(*doc.Spend.Percent)
				extra.UsedPercent = &pct
			}
			summary.ExtraUsage = extra
		}
	}
	if summary.ExtraUsage == nil && doc.ExtraUsage != nil && doc.ExtraUsage.IsEnabled {
		exp := 2
		if doc.ExtraUsage.DecimalPlaces != nil && *doc.ExtraUsage.DecimalPlaces >= 0 && *doc.ExtraUsage.DecimalPlaces <= 6 {
			exp = *doc.ExtraUsage.DecimalPlaces
		}
		scale := math.Pow10(exp)
		cur := strings.TrimSpace(doc.ExtraUsage.Currency)
		if cur == "" {
			cur = "USD"
		}
		var spent float64
		if doc.ExtraUsage.UsedCredits != nil {
			spent = *doc.ExtraUsage.UsedCredits / scale
		}
		extra := &queries.HarnessExtraUsageView{
			Enabled:      true,
			Spent:        spent,
			CurrencyCode: cur,
		}
		if doc.ExtraUsage.MonthlyLimit != nil && *doc.ExtraUsage.MonthlyLimit > 0 {
			lim := *doc.ExtraUsage.MonthlyLimit / scale
			extra.SpendLimit = &lim
			pct := clampPercent((spent / lim) * 100.0)
			extra.UsedPercent = &pct
		} else if doc.ExtraUsage.Utilization != nil {
			pct := clampPercent(*doc.ExtraUsage.Utilization)
			extra.UsedPercent = &pct
		}
		summary.ExtraUsage = extra
	}

	if len(windows) == 0 && summary.ExtraUsage == nil {
		return queries.HarnessQuotaSummaryView{}, false
	}
	summary.UsedPercent = headlinePct
	summary.PrimaryResetsAt = headlineReset
	summary.Windows = windows
	return summary, true
}

// fetchClaudeLiveUsage has no problem when the summary is good.
func (h *HarnessInspector) fetchClaudeLiveUsage(ctx context.Context, home string, now time.Time) (queries.HarnessQuotaSummaryView, queries.LiveUsageProblem) {
	var cached *queries.HarnessQuotaSummaryView
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.cachedClaudeLive != nil && now.Sub(h.claudeLiveAt) < liveUsageCacheTTL {
			cp := *h.cachedClaudeLive
			cached = &cp
		}
		return nil
	})
	if cached != nil {
		return *cached, ""
	}

	cred, ok := h.resolveClaudeOAuthCredential(ctx, home, now)
	if !ok {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageSignedOut
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, h.claudeUsageEndpoint(), nil)
	if err != nil {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("anthropic-beta", claudeOAuthBetaHeader)
	req.Header.Set("Accept", "application/json")

	resp, err := h.httpClient().Do(req)
	if err != nil {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageExpired
	}
	if resp.StatusCode != http.StatusOK {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxLiveUsageBodyBytes))
	if err != nil {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageUnavailable
	}
	parsed, ok := ParseClaudeUsageJSON(body, now)
	if !ok {
		return queries.HarnessQuotaSummaryView{}, queries.LiveUsageUnavailable
	}
	if cred.SubscriptionType != "" {
		parsed.PlanType = cred.SubscriptionType
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		cp := parsed
		h.cachedClaudeLive = &cp
		h.claudeLiveAt = now
		return nil
	})
	return parsed, ""
}

// ParseOpenCodeCredentialValue extracts a bearer token and optional org ID from
// an OpenCode credential JSON entry (v2 SQLite credential.value or v1 auth.json).
// Self-hosted server credentials (metadata.server != https://opencode.ai/console)
// are rejected so private keys are never transmitted to opencode.ai.
func ParseOpenCodeCredentialValue(raw []byte) (key, orgID string, ok bool) {
	var obj struct {
		Type     string `json:"type"`
		Key      string `json:"key"`
		Access   string `json:"access"`
		Token    string `json:"token"`
		OrgID    string `json:"orgId"`
		OrgID2   string `json:"org_id"`
		Metadata *struct {
			Server string `json:"server"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", "", false
	}
	if obj.Metadata != nil && strings.TrimSpace(obj.Metadata.Server) != "" {
		if !isOfficialOpenCodeConsoleServer(obj.Metadata.Server) {
			return "", "", false
		}
	}
	org := strings.TrimSpace(obj.OrgID)
	if org == "" {
		org = strings.TrimSpace(obj.OrgID2)
	}
	switch strings.ToLower(strings.TrimSpace(obj.Type)) {
	case "api", "key":
		if k := strings.TrimSpace(obj.Key); k != "" {
			return k, org, true
		}
	case "oauth":
		if a := strings.TrimSpace(obj.Access); a != "" {
			return a, org, true
		}
	case "wellknown":
		if t := strings.TrimSpace(obj.Token); t != "" {
			return t, org, true
		}
		if k := strings.TrimSpace(obj.Key); k != "" {
			return k, org, true
		}
	default:
		for _, cand := range []string{obj.Key, obj.Access, obj.Token} {
			if c := strings.TrimSpace(cand); c != "" {
				return c, org, true
			}
		}
	}
	return "", "", false
}

func isOfficialOpenCodeConsoleServer(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "opencode.ai") {
		return false
	}
	p := strings.TrimRight(u.Path, "/")
	return p == "" || p == "/console"
}

func openCodeDataDir(home string) string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "opencode")
	}
	return filepath.Join(home, ".local", "share", "opencode")
}

func (h *HarnessInspector) resolveOpenCodeGoCredentials(ctx context.Context, home string) []openCodeGoCredential {
	if h.OpenCodeKeysLookup != nil {
		raw := h.OpenCodeKeysLookup(ctx)
		out := make([]openCodeGoCredential, 0, len(raw))
		for _, item := range raw {
			if k := strings.TrimSpace(item.Key); k != "" {
				out = append(out, openCodeGoCredential{Key: k, OrgID: strings.TrimSpace(item.OrgID)})
			}
		}
		return out
	}
	if h.OpenCodeKeyLookup != nil {
		if key, orgID, ok := h.OpenCodeKeyLookup(ctx); ok && strings.TrimSpace(key) != "" {
			return []openCodeGoCredential{{Key: strings.TrimSpace(key), OrgID: strings.TrimSpace(orgID)}}
		}
		return nil
	}

	isolatedHome := h.HomeDir != nil
	dataDir := filepath.Join(home, ".local", "share", "opencode")
	if !isolatedHome {
		dataDir = openCodeDataDir(home)
	}

	seen := make(map[string]bool)
	var goDBCreds []openCodeGoCredential
	var consoleDBCreds []openCodeGoCredential
	var fallbackCreds []openCodeGoCredential

	appendUnique := func(dst *[]openCodeGoCredential, cred openCodeGoCredential) {
		cred.Key = strings.TrimSpace(cred.Key)
		cred.OrgID = strings.TrimSpace(cred.OrgID)
		if cred.Key == "" {
			return
		}
		sig := cred.Key + "\x00" + cred.OrgID
		if seen[sig] {
			return
		}
		seen[sig] = true
		*dst = append(*dst, cred)
	}

	// 1. OpenCode v2 SQLite credential table (opencode.db, opencode-*.db).
	// Prefer active rows ordered most-recent first (matching OpenCode v2 / t3code).
	if sqliteBin, err := exec.LookPath("sqlite3"); err == nil {
		var dbPaths []string
		if p := filepath.Join(dataDir, "opencode.db"); fileExists(p) {
			dbPaths = append(dbPaths, p)
		}
		if matches, gerr := filepath.Glob(filepath.Join(dataDir, "opencode-*.db")); gerr == nil {
			sort.Strings(matches)
			dbPaths = append(dbPaths, matches...)
		}
		for _, dbPath := range dbPaths {
			rows := queryOpenCodeCredentialRows(ctx, sqliteBin, dbPath)
			for _, row := range rows {
				if row.Active != nil && *row.Active == 0 {
					continue
				}
				id := strings.ToLower(strings.TrimSpace(row.IntegrationID))
				key, orgID, ok := ParseOpenCodeCredentialValue([]byte(row.Value))
				if !ok {
					continue
				}
				if id == "opencode-go" {
					appendUnique(&goDBCreds, openCodeGoCredential{Key: key, OrgID: orgID})
				} else if id == "opencode" || id == "opencode-console" || orgID != "" {
					appendUnique(&consoleDBCreds, openCodeGoCredential{Key: key, OrgID: orgID})
				}
			}
		}
	}

	// 2. OpenCode v1 OPENCODE_AUTH_CONTENT env var.
	if !isolatedHome {
		if rawEnv := strings.TrimSpace(os.Getenv("OPENCODE_AUTH_CONTENT")); rawEnv != "" {
			if cred, ok := extractOpenCodeGoFromAuthJSON([]byte(rawEnv)); ok {
				appendUnique(&fallbackCreds, cred)
			}
		}
	}

	// 3. OpenCode v1 auth.json file.
	if rawFile, err := os.ReadFile(filepath.Join(dataDir, "auth.json")); err == nil && len(rawFile) <= maxLiveUsageBodyBytes {
		if cred, ok := extractOpenCodeGoFromAuthJSON(rawFile); ok {
			appendUnique(&fallbackCreds, cred)
		}
	}

	// 4. Explicit OPENCODE_API_KEY env var.
	if !isolatedHome {
		if envKey := strings.TrimSpace(os.Getenv("OPENCODE_API_KEY")); envKey != "" {
			appendUnique(&fallbackCreds, openCodeGoCredential{Key: envKey})
		}
	}

	out := make([]openCodeGoCredential, 0, len(goDBCreds)+len(consoleDBCreds)+len(fallbackCreds))
	out = append(out, goDBCreds...)
	out = append(out, consoleDBCreds...)
	out = append(out, fallbackCreds...)
	return out
}

type openCodeCredRow struct {
	IntegrationID string `json:"integration_id"`
	Value         string `json:"value"`
	Active        *int   `json:"active"`
}

func queryOpenCodeCredentialRows(ctx context.Context, sqliteBin, dbPath string) []openCodeCredRow {
	queriesToTry := []string{
		"SELECT integration_id, value, active FROM credential WHERE integration_id IN ('opencode', 'opencode-go', 'opencode-console') ORDER BY (active IS NOT 0) DESC, active DESC, time_created DESC, id DESC LIMIT 65;",
		"SELECT integration_id, value FROM credential LIMIT 65;",
	}
	for _, sql := range queriesToTry {
		qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		out, err := exec.CommandContext(qctx, sqliteBin, "-readonly", "-json", dbPath, sql).Output()
		cancel()
		if err != nil {
			continue
		}
		if len(out) == 0 {
			return nil
		}
		var rows []openCodeCredRow
		if json.Unmarshal(out, &rows) == nil {
			return rows
		}
	}
	return nil
}

func extractOpenCodeGoFromAuthJSON(raw []byte) (openCodeGoCredential, bool) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return openCodeGoCredential{}, false
	}
	entry, exists := doc["opencode-go"]
	if !exists {
		return openCodeGoCredential{}, false
	}
	if key, orgID, ok := ParseOpenCodeCredentialValue(entry); ok {
		return openCodeGoCredential{Key: key, OrgID: orgID}, true
	}
	return openCodeGoCredential{}, false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func parseFlexibleInt64(raw json.RawMessage) (int64, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, false
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return 0, false
		}
		s = strings.TrimSpace(unq)
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return int64(math.Round(f)), true
	}
	return 0, false
}

// ParseOpenCodeGoUsageJSON parses OpenCode Go's usage response
// (https://opencode.ai/zen/go/v1/usage) supporting both the `usage.{rolling,weekly,monthly}`
// schema and the `access.meters.{fiveHour,week,month}` schema.
func ParseOpenCodeGoUsageJSON(raw []byte, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	type pctWindow struct {
		Percent  *float64 `json:"percent"`
		ResetsAt string   `json:"resetsAt"`
	}
	type meterWindow struct {
		UsedMicroCents  json.RawMessage `json:"usedMicroCents"`
		LimitMicroCents json.RawMessage `json:"limitMicroCents"`
		ResetsAt        string          `json:"resetsAt"`
	}
	var doc struct {
		Usage *struct {
			Rolling *pctWindow `json:"rolling"`
			Weekly  *pctWindow `json:"weekly"`
			Monthly *pctWindow `json:"monthly"`
		} `json:"usage"`
		Access *struct {
			Meters *struct {
				FiveHour *meterWindow `json:"fiveHour"`
				Week     *meterWindow `json:"week"`
				Month    *meterWindow `json:"month"`
			} `json:"meters"`
		} `json:"access"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return queries.HarnessQuotaSummaryView{}, false
	}

	ts := now.UTC()
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "opencode",
		Installed: true,
		Source:    "opencode_go_usage",
		PlanType:  "Go",
		UpdatedAt: &ts,
	}

	var windows []queries.HarnessQuotaWindowView
	addPctWindow := func(id, label string, mins int, w *pctWindow) {
		if w == nil || w.Percent == nil {
			return
		}
		p := clampPercent(*w.Percent)
		windows = append(windows, queries.HarnessQuotaWindowView{
			ID:            id,
			Label:         label,
			WindowMinutes: mins,
			UsedPercent:   &p,
			ResetsAt:      parseRFC3339Ptr(w.ResetsAt),
		})
	}
	addMeterWindow := func(id, label string, mins int, w *meterWindow) {
		if w == nil {
			return
		}
		used, okU := parseFlexibleInt64(w.UsedMicroCents)
		limit, okL := parseFlexibleInt64(w.LimitMicroCents)
		if !okU || !okL || limit <= 0 {
			return
		}
		p := clampPercent(float64(used) / float64(limit) * 100.0)
		windows = append(windows, queries.HarnessQuotaWindowView{
			ID:            id,
			Label:         label,
			WindowMinutes: mins,
			UsedPercent:   &p,
			ResetsAt:      parseRFC3339Ptr(w.ResetsAt),
		})
	}

	if doc.Usage != nil {
		addPctWindow("5h", "5h", 300, doc.Usage.Rolling)
		addPctWindow("weekly", "Weekly", 10080, doc.Usage.Weekly)
		addPctWindow("monthly", "Monthly", 43200, doc.Usage.Monthly)
	} else if doc.Access != nil && doc.Access.Meters != nil {
		addMeterWindow("5h", "5h", 300, doc.Access.Meters.FiveHour)
		addMeterWindow("weekly", "Weekly", 10080, doc.Access.Meters.Week)
		addMeterWindow("monthly", "Monthly", 43200, doc.Access.Meters.Month)
	}

	if len(windows) == 0 {
		return queries.HarnessQuotaSummaryView{}, false
	}

	// Headline metric prefers Monthly (matching OpenCode Go's main quota bar),
	// falling back to Weekly then 5h.
	headline := windows[len(windows)-1]
	summary.UsedPercent = headline.UsedPercent
	summary.PrimaryResetsAt = headline.ResetsAt
	summary.Windows = windows
	return summary, true
}

func (h *HarnessInspector) fetchOpenCodeGoLiveUsage(ctx context.Context, home string, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	var cached *queries.HarnessQuotaSummaryView
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.cachedOCLive != nil && now.Sub(h.ocLiveAt) < liveUsageCacheTTL {
			cp := *h.cachedOCLive
			cached = &cp
		}
		return nil
	})
	if cached != nil {
		return *cached, true
	}

	creds := h.resolveOpenCodeGoCredentials(ctx, home)
	if len(creds) == 0 {
		return queries.HarnessQuotaSummaryView{}, false
	}

	for _, cred := range creds {
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, h.openCodeGoUsageEndpoint(), nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("Authorization", "Bearer "+cred.Key)
		req.Header.Set("Accept", "application/json")
		if cred.OrgID != "" {
			req.Header.Set("x-opencode-org-id", cred.OrgID)
		}

		resp, err := h.httpClient().Do(req)
		if err != nil {
			cancel()
			return queries.HarnessQuotaSummaryView{}, false
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxLiveUsageBodyBytes))
		_ = resp.Body.Close()
		cancel()

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			// Try next candidate credential (e.g. console key vs opencode-go key vs auth.json).
			continue
		}
		if resp.StatusCode != http.StatusOK || readErr != nil {
			return queries.HarnessQuotaSummaryView{}, false
		}
		parsed, ok := ParseOpenCodeGoUsageJSON(body, now)
		if !ok {
			return queries.HarnessQuotaSummaryView{}, false
		}
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			cp := parsed
			h.cachedOCLive = &cp
			h.ocLiveAt = now
			return nil
		})
		return parsed, true
	}
	return queries.HarnessQuotaSummaryView{}, false
}

// ParseCodexRateLimitsRPCResult parses the JSON-RPC `result` object from
// `codex app-server`'s `account/rateLimits/read` method into a normalized
// HarnessQuotaSummaryView with live percentages, reset times, plan type, and
// credit balance.
func ParseCodexRateLimitsRPCResult(raw []byte, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	type codexWindow struct {
		UsedPercent        *float64 `json:"usedPercent"`
		UsedPercentSnake   *float64 `json:"used_percent"`
		WindowDurationMins *int     `json:"windowDurationMins"`
		WindowMinutesSnake *int     `json:"window_minutes"`
		ResetsAt           *int64   `json:"resetsAt"`
		ResetsAtSnake      *int64   `json:"resets_at"`
	}
	type codexSnapshot struct {
		LimitID       string       `json:"limitId"`
		LimitIDSnake  string       `json:"limit_id"`
		PlanType      string       `json:"planType"`
		PlanTypeSnake string       `json:"plan_type"`
		Primary       *codexWindow `json:"primary"`
		Secondary     *codexWindow `json:"secondary"`
		Credits       *struct {
			HasCredits *bool           `json:"hasCredits"`
			Balance    json.RawMessage `json:"balance"`
		} `json:"credits"`
	}
	var doc struct {
		RateLimits          *codexSnapshot            `json:"rateLimits"`
		RateLimitsByLimitID map[string]*codexSnapshot `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return queries.HarnessQuotaSummaryView{}, false
	}

	snap := doc.RateLimits
	if doc.RateLimitsByLimitID != nil {
		if preferred, ok := doc.RateLimitsByLimitID["codex"]; ok && preferred != nil {
			snap = preferred
		}
	}
	if snap == nil {
		return queries.HarnessQuotaSummaryView{}, false
	}
	limitID := strings.TrimSpace(snap.LimitID)
	if limitID == "" {
		limitID = strings.TrimSpace(snap.LimitIDSnake)
	}
	if limitID != "" && limitID != "codex" {
		return queries.HarnessQuotaSummaryView{}, false
	}

	plan := strings.TrimSpace(snap.PlanType)
	if plan == "" {
		plan = strings.TrimSpace(snap.PlanTypeSnake)
	}
	isMonthlyPlan := strings.EqualFold(plan, "free") || strings.EqualFold(plan, "go")

	ts := now.UTC()
	summary := queries.HarnessQuotaSummaryView{
		HarnessID: "codex",
		Installed: true,
		Source:    "codex_app_server",
		PlanType:  plan,
		UpdatedAt: &ts,
	}

	extractWindow := func(w *codexWindow, fallbackMins int) (queries.HarnessQuotaWindowView, bool) {
		if w == nil {
			return queries.HarnessQuotaWindowView{}, false
		}
		var pctPtr *float64
		if w.UsedPercent != nil {
			pctPtr = w.UsedPercent
		} else if w.UsedPercentSnake != nil {
			pctPtr = w.UsedPercentSnake
		}
		if pctPtr == nil {
			return queries.HarnessQuotaWindowView{}, false
		}
		mins := fallbackMins
		if w.WindowDurationMins != nil && *w.WindowDurationMins > 0 {
			mins = *w.WindowDurationMins
		} else if w.WindowMinutesSnake != nil && *w.WindowMinutesSnake > 0 {
			mins = *w.WindowMinutesSnake
		}
		id, label := windowLabelForMinutes(mins)
		p := clampPercent(*pctPtr)
		out := queries.HarnessQuotaWindowView{
			ID:            id,
			Label:         label,
			WindowMinutes: mins,
			UsedPercent:   &p,
		}
		var resetSec int64
		if w.ResetsAt != nil && *w.ResetsAt > 0 {
			resetSec = *w.ResetsAt
		} else if w.ResetsAtSnake != nil && *w.ResetsAtSnake > 0 {
			resetSec = *w.ResetsAtSnake
		}
		if resetSec > 0 {
			rt := time.Unix(resetSec, 0).UTC()
			out.ResetsAt = &rt
		}
		return out, true
	}

	primaryFallback := 300
	if isMonthlyPlan {
		primaryFallback = 43200
	}
	var windows []queries.HarnessQuotaWindowView
	if w, ok := extractWindow(snap.Primary, primaryFallback); ok {
		windows = append(windows, w)
		summary.UsedPercent = w.UsedPercent
		summary.PrimaryResetsAt = w.ResetsAt
	}
	if w, ok := extractWindow(snap.Secondary, 10080); ok {
		windows = append(windows, w)
		// Prefer Weekly as the headline metric when present (matches Orca/Codex UI).
		summary.UsedPercent = w.UsedPercent
		summary.PrimaryResetsAt = w.ResetsAt
	}

	if snap.Credits != nil && len(snap.Credits.Balance) > 0 {
		s := strings.Trim(strings.TrimSpace(string(snap.Credits.Balance)), `"`)
		if s != "" && s != "null" {
			if bal, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(bal) && !math.IsInf(bal, 0) {
				b := bal
				summary.CreditsBalance = &b
			}
		}
	}

	if len(windows) == 0 && summary.CreditsBalance == nil {
		return queries.HarnessQuotaSummaryView{}, false
	}
	summary.Windows = windows
	return summary, true
}

func (h *HarnessInspector) fetchCodexLiveRateLimits(ctx context.Context, codexExe string, now time.Time) (queries.HarnessQuotaSummaryView, bool) {
	var cached *queries.HarnessQuotaSummaryView
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.cachedCodexLive != nil && now.Sub(h.codexLiveAt) < liveUsageCacheTTL {
			cp := *h.cachedCodexLive
			cached = &cp
		}
		return nil
	})
	if cached != nil {
		return *cached, true
	}

	var rawResult []byte
	if h.CodexRateLimitsProbe != nil {
		res, ok := h.CodexRateLimitsProbe(ctx)
		if !ok || len(res) == 0 {
			return queries.HarnessQuotaSummaryView{}, false
		}
		rawResult = res
	} else {
		// Keep tests with overridden HomeDir hermetic; only spawn host codex app-server
		// for the real user environment.
		if h.HomeDir != nil || codexExe == "" {
			return queries.HarnessQuotaSummaryView{}, false
		}
		res, ok := probeCodexAppServerRateLimits(ctx, codexExe)
		if !ok || len(res) == 0 {
			return queries.HarnessQuotaSummaryView{}, false
		}
		rawResult = res
	}

	parsed, ok := ParseCodexRateLimitsRPCResult(rawResult, now)
	if !ok {
		return queries.HarnessQuotaSummaryView{}, false
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		cp := parsed
		h.cachedCodexLive = &cp
		h.codexLiveAt = now
		return nil
	})
	return parsed, true
}

func probeCodexAppServerRateLimits(ctx context.Context, codexExe string) ([]byte, bool) {
	runCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, codexExe, "app-server")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, false
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false
	}
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// 1. Send initialize request.
	if _, err := io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"conduit","version":"codex-app-server/1"},"capabilities":{"experimentalApi":true}}}`+"\n"); err != nil {
		return nil, false
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	sentRead := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var env struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(line), &env) != nil || env.ID == nil {
			continue
		}
		if *env.ID == 1 && !sentRead {
			if len(env.Error) > 0 && string(env.Error) != "null" {
				return nil, false
			}
			sentRead = true
			if _, err := io.WriteString(stdin, `{"jsonrpc":"2.0","method":"initialized"}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"account/rateLimits/read","params":{}}`+"\n"); err != nil {
				return nil, false
			}
			continue
		}
		if *env.ID == 2 {
			if len(env.Error) > 0 && string(env.Error) != "null" {
				return nil, false
			}
			return env.Result, len(env.Result) > 0
		}
	}
	return nil, false
}
