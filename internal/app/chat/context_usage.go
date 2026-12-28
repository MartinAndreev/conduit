package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	"github.com/MartinAndreev/conduit/internal/bots"
	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chat/rules"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const contextUsageFileName = "chat-context-usage.json"

type botContextSample struct {
	UsedTokens          int64                         `json:"used_tokens"`
	ContextLimitTokens  int64                         `json:"context_limit_tokens,omitempty"`
	AutoCompactAtTokens int64                         `json:"auto_compact_at_tokens,omitempty"`
	Source              string                        `json:"source"`
	BreakdownSource     string                        `json:"breakdown_source,omitempty"`
	Categories          []domain.ContextBreakdownItem `json:"categories,omitempty"`
	UpdatedAt           time.Time                     `json:"updated_at"`
	LastCompactedAt     *time.Time                    `json:"last_compacted_at,omitempty"`
}

type persistedContextUsage struct {
	Samples      map[string]botContextSample `json:"samples,omitempty"`
	ModelWindows map[string]int64            `json:"model_windows,omitempty"`
}

type contextUsageStore struct {
	mu                 sync.Mutex
	loaded             bool
	samples            map[string]botContextSample // key: conversationID + "\x00" + botID
	modelWindows       map[string]int64            // key: harnessID + ":" + modelID
	botBriefings       map[string]string           // key: conversationID + "\x00" + botID
	autoCompactRunning map[string]bool             // key: conversationID or conversationID + "\x00" + botID
}

func newContextUsageStore() *contextUsageStore {
	return &contextUsageStore{
		samples:            make(map[string]botContextSample),
		modelWindows:       make(map[string]int64),
		botBriefings:       make(map[string]string),
		autoCompactRunning: make(map[string]bool),
	}
}

func (s *Service) contextStore() *contextUsageStore {
	if s.contextUsage == nil {
		s.contextUsage = newContextUsageStore()
	}
	return s.contextUsage
}

func (s *Service) contextUsageFilePath() string {
	dir := strings.TrimSpace(s.DataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, contextUsageFileName)
}

func modelWindowKey(harnessID configuration.HarnessID, modelID string) string {
	h := strings.ToLower(strings.TrimSpace(string(harnessID)))
	m := strings.ToLower(strings.TrimSpace(modelID))
	if h == "" || m == "" {
		return ""
	}
	return h + ":" + m
}

// ensureLoadedLocked MUST be called while holding st.mu.
func (st *contextUsageStore) ensureLoadedLocked(path string) {
	if st.loaded {
		return
	}
	st.loaded = true
	if st.samples == nil {
		st.samples = make(map[string]botContextSample)
	}
	if st.modelWindows == nil {
		st.modelWindows = make(map[string]int64)
	}
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var disk persistedContextUsage
	if err := json.Unmarshal(raw, &disk); err != nil {
		return
	}
	for k, v := range disk.Samples {
		st.samples[k] = v
	}
	for k, v := range disk.ModelWindows {
		if v > 0 {
			st.modelWindows[k] = v
		}
	}
}

// copySnapshotLocked MUST be called while holding st.mu.
func (st *contextUsageStore) copySnapshotLocked() persistedContextUsage {
	snap := persistedContextUsage{
		Samples:      make(map[string]botContextSample, len(st.samples)),
		ModelWindows: make(map[string]int64, len(st.modelWindows)),
	}
	for k, v := range st.samples {
		snap.Samples[k] = v
	}
	for k, v := range st.modelWindows {
		snap.ModelWindows[k] = v
	}
	return snap
}

func (s *Service) persistContextUsageSnapshot(snap persistedContextUsage) {
	path := s.contextUsageFilePath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".context-usage-*.tmp")
	if err != nil {
		return
	}
	tmp := tmpFile.Name()
	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmp)
		return
	}
	_ = tmpFile.Chmod(0o600)
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

func contextBotKey(conversationID string, botID bots.BotID) string {
	return strings.TrimSpace(conversationID) + "\x00" + strings.TrimSpace(string(botID))
}

func formatCompactTokens(tokens int64) string {
	if tokens >= 1_000_000 {
		v := float64(tokens) / 1_000_000.0
		if v == float64(int64(v)) {
			return fmt.Sprintf("%dM", int64(v))
		}
		return fmt.Sprintf("%.1fM", v)
	}
	if tokens >= 1_000 {
		v := float64(tokens) / 1_000.0
		if v >= 100 {
			return fmt.Sprintf("%.0fk", v)
		}
		return fmt.Sprintf("%.1fk", v)
	}
	return fmt.Sprintf("%d", tokens)
}

func (s *Service) resolveModelContextLimit(
	ctx context.Context,
	sel domain.ModelSelection,
	providerReported int64,
	learnedWindow int64,
) int64 {
	if sel.ContextWindowTokens > 0 {
		if providerReported > 0 && providerReported < sel.ContextWindowTokens {
			return providerReported
		}
		return sel.ContextWindowTokens
	}
	if providerReported > 0 {
		return providerReported
	}
	if learnedWindow > 0 {
		return learnedWindow
	}
	if s.ContextLimits != nil && sel.HarnessID != "" && sel.ModelID != "" {
		if discovered := s.ContextLimits.ResolveModelContextWindow(ctx, sel.HarnessID, sel.ModelID); discovered > 0 {
			return discovered
		}
	}
	return domain.ModelContextLimitTokens(sel.HarnessID, sel.ModelID)
}

// GetConversationContext returns live per-agent context window telemetry for
// both direct chats (1 bot) and group chats (all active bots in the room).
func (s *Service) GetConversationContext(ctx context.Context, conversationID string) (domain.ConversationContextView, error) {
	conv, err := s.GetConversation(ctx, conversationID)
	if err != nil {
		return domain.ConversationContextView{}, err
	}

	latestSeq, err := s.Store.LatestMessageSequence(ctx, conv.ID)
	if err != nil {
		return domain.ConversationContextView{}, err
	}

	var latestCP *domain.CompactionCheckpoint
	var compactedThrough int64
	var lastCompactedAt *time.Time
	if cp, found, err := s.Store.LatestCompaction(ctx, conv.ID); err != nil {
		return domain.ConversationContextView{}, err
	} else if found {
		latestCP = &cp
		compactedThrough = cp.ThroughSequence
		ts := cp.CreatedAt
		lastCompactedAt = &ts
	}

	var msgs []domain.Message
	if latestCP != nil {
		msgs, err = s.Store.ListMessages(ctx, conv.ID, latestCP.ThroughSequence, 500)
	} else {
		msgs, err = s.Store.ListRecentMessages(ctx, conv.ID, 500)
	}
	if err != nil {
		return domain.ConversationContextView{}, err
	}

	uncompacted := latestSeq - compactedThrough
	if uncompacted < 0 {
		uncompacted = 0
	}
	estimatedBase := domain.EstimateConversationTokens(latestCP, msgs)

	activeBots, err := s.resolveConversationActiveBots(ctx, conv)
	if err != nil {
		return domain.ConversationContextView{}, err
	}

	st := s.contextStore()
	path := s.contextUsageFilePath()
	inspector, hasInspector := s.Executor.(BotSessionInspector)

	views := make([]domain.BotContextWindowView, 0, len(activeBots))
	var maxPct float64
	for _, rawProfile := range activeBots {
		profile := s.applyConversationModelOverride(conv, rawProfile)
		sel := domain.ModelSelection{}
		if profile.Mapping.Kind == bots.MappingResolved {
			sel = domain.ModelSelectionFromTarget(profile.Mapping.Target)
		}

		var sample botContextSample
		var learnedWindow int64
		hasSample := false
		mwKey := modelWindowKey(sel.HarnessID, sel.ModelID)
		_ = lockscope.WithMutexLock(&st.mu, func() error {
			st.ensureLoadedLocked(path)
			sample, hasSample = st.samples[contextBotKey(conv.ID, profile.ID)]
			if mwKey != "" {
				learnedWindow = st.modelWindows[mwKey]
			}
			return nil
		})

		limit := s.resolveModelContextLimit(ctx, sel, sample.ContextLimitTokens, learnedWindow)

		used := estimatedBase
		source := "estimated"
		var updatedAt *time.Time
		botCompactedAt := lastCompactedAt
		if hasSample {
			if sample.LastCompactedAt != nil && (botCompactedAt == nil || sample.LastCompactedAt.After(*botCompactedAt)) {
				ts := *sample.LastCompactedAt
				botCompactedAt = &ts
			}
			if sample.UsedTokens > 0 {
				used = sample.UsedTokens
				source = sample.Source
				ts := sample.UpdatedAt
				updatedAt = &ts
			}
		}

		pct := domain.ComputeContextUsagePercent(used, limit)
		if pct > maxPct {
			maxPct = pct
		}
		warmActive := false
		if hasInspector {
			warmActive = inspector.HasConversationBotSession(conv.ID, string(profile.ID))
		}

		breakdown := sample.Categories
		breakdownSource := sample.BreakdownSource
		if len(breakdown) == 0 {
			soulTokens := int64((len(profile.Soul) + 3) / 4)
			breakdown = domain.BuildEstimatedContextBreakdown(
				used,
				limit,
				domain.DefaultAutoCompactThresholdPercent,
				estimatedBase,
				soulTokens,
			)
			breakdownSource = "estimated"
		}

		views = append(views, domain.BotContextWindowView{
			BotID:                profile.ID,
			BotName:              profile.Name,
			Handle:               profile.Handle,
			Avatar:               profile.Avatar,
			AvatarImage:          profile.AvatarImage,
			Model:                sel,
			UsedTokens:           used,
			ContextLimitTokens:   limit,
			UsagePercent:         pct,
			Source:               source,
			WarmSessionActive:    warmActive,
			AutoCompactThreshold: domain.DefaultAutoCompactThresholdPercent,
			AutoCompactAtTokens:  sample.AutoCompactAtTokens,
			Breakdown:            breakdown,
			BreakdownSource:      breakdownSource,
			LastCompactedAt:      botCompactedAt,
			UpdatedAt:            updatedAt,
		})
	}

	// Sort hottest agent first in group chats so bottlenecks are immediately visible.
	slices.SortFunc(views, func(a, b domain.BotContextWindowView) int {
		if a.UsagePercent > b.UsagePercent {
			return -1
		}
		if a.UsagePercent < b.UsagePercent {
			return 1
		}
		return strings.Compare(string(a.BotID), string(b.BotID))
	})

	return domain.ConversationContextView{
		ConversationID:       conv.ID,
		Mode:                 conv.Mode,
		MaxUsagePercent:      maxPct,
		TotalMessages:        latestSeq,
		UncompactedMessages:  uncompacted,
		CompactedThroughSeq:  compactedThrough,
		LastCompactedAt:      lastCompactedAt,
		AutoCompactEnabled:   true,
		AutoCompactThreshold: domain.DefaultAutoCompactThresholdPercent,
		Bots:                 views,
	}, nil
}

func (s *Service) resolveConversationActiveBots(ctx context.Context, conv domain.Conversation) ([]bots.EffectiveBotProfile, error) {
	if s.Bots == nil {
		return nil, nil
	}
	ref := appbots.ProjectRef{}
	if conv.Mode != domain.ModeGlobalHome && conv.ProjectID != "" {
		wsDir, _ := s.resolveWorkspace(ctx, conv.ProjectID, "")
		ref = appbots.ProjectRef{ProjectID: conv.ProjectID, RepoRoot: wsDir}
	}
	if conv.Mode.IsPrivateDM() {
		if conv.DMBotID == "" {
			return nil, nil
		}
		profile, err := s.Bots.GetBot(ctx, string(conv.DMBotID), ref)
		if err != nil {
			return nil, nil
		}
		return []bots.EffectiveBotProfile{profile}, nil
	}

	allBots, err := s.Bots.ListBots(ctx, ref)
	if err != nil {
		return nil, err
	}
	settings, _ := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
	var allowedSet map[bots.BotID]bool
	if len(settings.ActiveBots) > 0 {
		allowedSet = make(map[bots.BotID]bool, len(settings.ActiveBots))
		for _, id := range settings.ActiveBots {
			allowedSet[id] = true
		}
	}
	out := make([]bots.EffectiveBotProfile, 0, len(allBots))
	for _, b := range allBots {
		if !b.Enabled || !b.EnabledForProject(conv.ProjectID) {
			continue
		}
		if allowedSet != nil && !allowedSet[b.ID] {
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

// recordBotTurnContextUsage updates the tracked context window for (conv, bot)
// after a completed turn (preferring a native provider ContextUsageReport when
// available) and schedules automatic compaction if usage reaches threshold.
func (s *Service) recordBotTurnContextUsage(
	ctx context.Context,
	conv domain.Conversation,
	botProfile bots.EffectiveBotProfile,
	usage domain.TurnTokenUsage,
	report *provider.ContextUsageReport,
	historyTokens int64,
	replyBytes int,
	wsDir string,
) {
	sel := domain.ModelSelection{}
	if botProfile.Mapping.Kind == bots.MappingResolved {
		sel = domain.ModelSelectionFromTarget(botProfile.Mapping.Target)
	}

	var used int64
	var providerWindow int64
	var autoCompactAt int64
	var source string
	var breakdownSource string
	var categories []domain.ContextBreakdownItem

	if report != nil && report.WindowTokens > 0 {
		used = report.UsedTokens
		providerWindow = report.WindowTokens
		autoCompactAt = report.AutoCompactAtTokens
		source = "provider_report"
		if len(report.Categories) > 0 {
			breakdownSource = "provider_report"
			categories = make([]domain.ContextBreakdownItem, 0, len(report.Categories))
			for _, c := range report.Categories {
				categories = append(categories, domain.ContextBreakdownItem{
					ID:       c.ID,
					Name:     c.Name,
					Tokens:   c.Tokens,
					Percent:  domain.ComputeContextUsagePercent(c.Tokens, report.WindowTokens),
					Deferred: c.Deferred,
				})
			}
		}
	} else {
		providerWindow = usage.ContextWindowTokens
		used = domain.ComputeContextOccupancyTokens(sel.HarnessID, usage)
		source = "provider_usage"
		if used <= 0 {
			source = "estimated"
			used = historyTokens + int64((replyBytes+3)/4) + 256
		}
	}

	now := s.now()
	st := s.contextStore()
	path := s.contextUsageFilePath()
	key := contextBotKey(conv.ID, botProfile.ID)
	mwKey := modelWindowKey(sel.HarnessID, sel.ModelID)
	var learnedWindow int64
	var snap persistedContextUsage
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		prev := st.samples[key]
		ctxWin := providerWindow
		if ctxWin <= 0 {
			ctxWin = prev.ContextLimitTokens
		}
		if ctxWin > 0 && mwKey != "" && sel.ContextWindowTokens == 0 {
			st.modelWindows[mwKey] = ctxWin
		}
		if mwKey != "" {
			learnedWindow = st.modelWindows[mwKey]
		}
		st.samples[key] = botContextSample{
			UsedTokens:          used,
			ContextLimitTokens:  ctxWin,
			AutoCompactAtTokens: autoCompactAt,
			Source:              source,
			BreakdownSource:     breakdownSource,
			Categories:          categories,
			UpdatedAt:           now,
			LastCompactedAt:     prev.LastCompactedAt,
		}
		snap = st.copySnapshotLocked()
		return nil
	})
	s.persistContextUsageSnapshot(snap)

	limit := s.resolveModelContextLimit(ctx, sel, providerWindow, learnedWindow)
	pct := domain.ComputeContextUsagePercent(used, limit)
	s.emit(EventChatContextUpdated, map[string]any{
		"conversation_id": conv.ID,
		"bot_id":          botProfile.ID,
		"used_tokens":     used,
		"limit_tokens":    limit,
		"usage_percent":   pct,
		"source":          source,
	})

	if pct >= float64(domain.DefaultAutoCompactThresholdPercent) {
		s.triggerAutoCompact(ctx, conv, botProfile.ID, used, limit, pct, wsDir)
	}
}

func (s *Service) triggerAutoCompact(
	ctx context.Context,
	conv domain.Conversation,
	botID bots.BotID,
	usedTokens, limitTokens int64,
	pct float64,
	wsDir string,
) {
	st := s.contextStore()
	lockKey := conv.ID
	if conv.Mode == domain.ModeGroup {
		lockKey = contextBotKey(conv.ID, botID)
	}
	acquired := false
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		if !st.autoCompactRunning[lockKey] {
			st.autoCompactRunning[lockKey] = true
			acquired = true
		}
		return nil
	})
	if !acquired {
		return
	}

	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	go func() {
		defer cancel()
		defer func() {
			_ = lockscope.WithMutexLock(&st.mu, func() error {
				delete(st.autoCompactRunning, lockKey)
				return nil
			})
		}()
		req := CompactRequest{
			ConversationID: conv.ID,
			Explicit:       false,
			AutoTriggered:  true,
			Announce:       true,
			WorkspaceDir:   wsDir,
			TriggerPercent: pct,
			TriggerUsed:    usedTokens,
			TriggerLimit:   limitTokens,
		}
		if conv.Mode == domain.ModeGroup {
			req.TargetBotID = botID
		}
		_, _ = s.CompactConversation(bgCtx, req)
	}()
}

// compactBotContext compacts and resets warm session context strictly for one
// bot inside a group chat (or direct chat) without disrupting sibling bots.
func (s *Service) compactBotContext(
	ctx context.Context,
	conv domain.Conversation,
	rawBotID bots.BotID,
	req CompactRequest,
) (CompactResult, error) {
	bid, ok := botsrules.NormalizeBotID(string(rawBotID))
	if !ok {
		return CompactResult{}, fmt.Errorf("%w: invalid target bot_id %q", domain.ErrInvalidRequest, rawBotID)
	}

	// Capture previous token reading for transparent before -> after notice.
	st := s.contextStore()
	path := s.contextUsageFilePath()
	key := contextBotKey(conv.ID, bid)
	var beforeTokens int64
	var prevLimit int64
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		beforeTokens = st.samples[key].UsedTokens
		prevLimit = st.samples[key].ContextLimitTokens
		return nil
	})

	var latestCP *domain.CompactionCheckpoint
	if cp, found, err := s.Store.LatestCompaction(ctx, conv.ID); err != nil {
		return CompactResult{}, err
	} else if found {
		latestCP = &cp
	}
	var msgs []domain.Message
	var err error
	if latestCP != nil {
		msgs, err = s.Store.ListMessages(ctx, conv.ID, latestCP.ThroughSequence, 120)
	} else {
		msgs, err = s.Store.ListRecentMessages(ctx, conv.ID, 120)
	}
	if err != nil {
		return CompactResult{}, err
	}
	if beforeTokens <= 0 {
		beforeTokens = domain.EstimateConversationTokens(latestCP, msgs)
	}

	// Evict strictly this bot's warm session so sibling agents remain untouched.
	if inspector, ok := s.Executor.(BotSessionInspector); ok {
		inspector.EvictConversationBotSession(conv.ID, string(bid))
	} else if steerable, ok := s.Executor.(SteerableBotExecutor); ok && conv.Mode.IsPrivateDM() {
		steerable.EvictConversationSessions(conv.ID)
	}

	summary := domain.BuildExtractiveCompactionSummary(latestCP, msgs, domain.MaxHandoffSummaryBytes)
	redacted := strings.TrimSpace(s.redactor().Redact(summary).Text)
	briefing := ""
	if redacted != "" {
		briefing = fmt.Sprintf("Context for @%s was compacted to free context window space. Continue seamlessly from this summary:\n\n%s", bid, redacted)
	}

	afterTokens := int64((len(briefing) + 3) / 4)
	if afterTokens < 128 && len(msgs) > 0 {
		afterTokens = 128
	}
	now := s.now()
	var snap persistedContextUsage
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		ts := now
		st.samples[key] = botContextSample{
			UsedTokens:         afterTokens,
			ContextLimitTokens: prevLimit,
			Source:             "estimated",
			UpdatedAt:          now,
			LastCompactedAt:    &ts,
		}
		if briefing != "" {
			st.botBriefings[key] = briefing
		} else {
			delete(st.botBriefings, key)
		}
		snap = st.copySnapshotLocked()
		return nil
	})
	s.persistContextUsageSnapshot(snap)

	reason := fmt.Sprintf("compacted context for @%s (%s → %s tokens)", bid, formatCompactTokens(beforeTokens), formatCompactTokens(afterTokens))
	if req.Announce {
		notice := fmt.Sprintf("Compacted context for @%s (%s → %s tokens)", bid, formatCompactTokens(beforeTokens), formatCompactTokens(afterTokens))
		if req.AutoTriggered && req.TriggerPercent > 0 {
			notice = fmt.Sprintf("Auto-compacted context for @%s at %.0f%% (%s → %s tokens)", bid, req.TriggerPercent, formatCompactTokens(beforeTokens), formatCompactTokens(afterTokens))
		}
		_, _ = s.appendSystemMessage(ctx, conv.ID, notice)
	}

	s.emit(EventChatContextUpdated, map[string]any{
		"conversation_id": conv.ID,
		"bot_id":          bid,
		"used_tokens":     afterTokens,
		"compacted":       true,
	})

	return CompactResult{
		Decision: domain.CompactionDecision{
			Kind:   rules.CompactApply,
			Reason: reason,
		},
		TargetBotID:  bid,
		BeforeTokens: beforeTokens,
		AfterTokens:  afterTokens,
	}, nil
}

func (s *Service) resetConversationContextUsage(conversationID string, afterTokens int64, markCompacted bool) {
	st := s.contextStore()
	path := s.contextUsageFilePath()
	prefix := strings.TrimSpace(conversationID) + "\x00"
	now := s.now()
	var snap persistedContextUsage
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		for k, sample := range st.samples {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			if afterTokens >= 0 {
				sample.UsedTokens = afterTokens
				sample.Source = "estimated"
				sample.BreakdownSource = ""
				sample.Categories = nil
				sample.UpdatedAt = now
				if markCompacted {
					ts := now
					sample.LastCompactedAt = &ts
				}
				st.samples[k] = sample
			} else {
				delete(st.samples, k)
			}
		}
		snap = st.copySnapshotLocked()
		return nil
	})
	s.persistContextUsageSnapshot(snap)
	s.emit(EventChatContextUpdated, map[string]any{
		"conversation_id": conversationID,
		"used_tokens":     afterTokens,
		"compacted":       markCompacted,
	})
}

func (s *Service) peekBotCompactionBriefing(conversationID string, botID bots.BotID) string {
	st := s.contextStore()
	var text string
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		text = st.botBriefings[contextBotKey(conversationID, botID)]
		return nil
	})
	return text
}

func (s *Service) clearBotCompactionBriefing(conversationID string, botID bots.BotID) {
	st := s.contextStore()
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		delete(st.botBriefings, contextBotKey(conversationID, botID))
		return nil
	})
}
