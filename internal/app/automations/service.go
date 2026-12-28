// Package automations implements Conduit's CON-20 event-driven automation
// application service: rule CRUD, `.conduit/` repository discovery with explicit
// trust gating, deterministic loop-guard evaluation, execution audit logging,
// and global Pause All Automations synchronization.
package automations

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/automations"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

const (
	EventRuleUpdated       = "automation.rule_updated"
	EventRuleDeleted       = "automation.rule_deleted"
	EventExecutionRecorded = "automation.execution_recorded"
	EventPausedChanged     = "automation.paused_changed"
)

// ExecuteRuleRequest is passed to the consumer-side Executor when a rule passes
// all matching and loop-guard checks.
type ExecuteRuleRequest struct {
	ExecutionID string
	Rule        domain.Rule
	Event       domain.Event
	TargetBotID string
	Prompt      string
	ChainDepth  int
}

// ExecuteRuleResult captures the execution outcome and created/targeted thread
// or isolated worktree identifiers.
type ExecuteRuleResult struct {
	ThreadID   string
	WorktreeID string
	Summary    string
}

// Executor executes an allowed event-driven automation action.
type Executor interface {
	ExecuteRule(ctx context.Context, req ExecuteRuleRequest) (ExecuteRuleResult, error)
}

// Config injects all consumer-side ports into the Automations service.
type Config struct {
	Store                 domain.Store
	Executor              Executor
	Telemetry             projectstate.TelemetryStore
	PublishLive           func(kind string, payload any)
	OnGlobalPausedChanged func(ctx context.Context, paused bool)
	Now                   func() time.Time
}

// Service owns CON-20 event-driven automation rules, `.conduit/` trust gates,
// deterministic loop-guard evaluation, and execution audit logs.
type Service struct {
	store                 domain.Store
	executor              Executor
	telemetry             projectstate.TelemetryStore
	publishLive           func(kind string, payload any)
	onGlobalPausedChanged func(ctx context.Context, paused bool)
	now                   func() time.Time

	mu           sync.Mutex
	pausedLoaded bool
	globalPaused bool
}

// NewService constructs a CON-20 event-driven Automations application service.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store:                 cfg.Store,
		executor:              cfg.Executor,
		telemetry:             cfg.Telemetry,
		publishLive:           cfg.PublishLive,
		onGlobalPausedChanged: cfg.OnGlobalPausedChanged,
		now:                   nowFn,
	}
}

// CreateRuleRequest creates a new user-authored event-driven automation rule.
type CreateRuleRequest struct {
	Name               string               `json:"name"`
	Description        string               `json:"description,omitempty"`
	ProjectID          string               `json:"project_id,omitempty"`
	TriggerKind        domain.TriggerKind   `json:"trigger_kind"`
	Filter             domain.TriggerFilter `json:"filter"`
	TargetBotID        string               `json:"target_bot_id,omitempty"`
	ActionKind         domain.ActionKind    `json:"action_kind,omitempty"`
	PromptTemplate     string               `json:"prompt_template,omitempty"`
	ExecutionMode      domain.ExecutionMode `json:"execution_mode,omitempty"`
	Enabled            *bool                `json:"enabled,omitempty"`
	CooldownSeconds    int                  `json:"cooldown_seconds,omitempty"`
	MaxTriggersPerHour int                  `json:"max_triggers_per_hour,omitempty"`
	MaxChainDepth      int                  `json:"max_chain_depth,omitempty"`
}

// UpdateRuleRequest patches an existing automation rule.
type UpdateRuleRequest struct {
	ID                 string                `json:"id"`
	Name               *string               `json:"name,omitempty"`
	Description        *string               `json:"description,omitempty"`
	TriggerKind        *domain.TriggerKind   `json:"trigger_kind,omitempty"`
	Filter             *domain.TriggerFilter `json:"filter,omitempty"`
	TargetBotID        *string               `json:"target_bot_id,omitempty"`
	ActionKind         *domain.ActionKind    `json:"action_kind,omitempty"`
	PromptTemplate     *string               `json:"prompt_template,omitempty"`
	ExecutionMode      *domain.ExecutionMode `json:"execution_mode,omitempty"`
	Enabled            *bool                 `json:"enabled,omitempty"`
	CooldownSeconds    *int                  `json:"cooldown_seconds,omitempty"`
	MaxTriggersPerHour *int                  `json:"max_triggers_per_hour,omitempty"`
	MaxChainDepth      *int                  `json:"max_chain_depth,omitempty"`
}

func (s *Service) ListRules(ctx context.Context, projectID string) ([]domain.Rule, error) {
	if s.store == nil {
		return nil, fmt.Errorf("automations store is unavailable")
	}
	return s.store.ListRules(ctx, projectID)
}

func (s *Service) GetRule(ctx context.Context, ruleID string) (domain.Rule, error) {
	if s.store == nil {
		return domain.Rule{}, fmt.Errorf("automations store is unavailable")
	}
	rule, ok, err := s.store.GetRule(ctx, ruleID)
	if err != nil {
		return domain.Rule{}, err
	}
	if !ok {
		return domain.Rule{}, domain.ErrNotFound
	}
	return rule, nil
}

func (s *Service) CreateRule(ctx context.Context, req CreateRuleRequest) (domain.Rule, error) {
	if s.store == nil {
		return domain.Rule{}, fmt.Errorf("automations store is unavailable")
	}
	now := s.now().UTC()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	ruleID, err := id.New("auto")
	if err != nil {
		return domain.Rule{}, fmt.Errorf("generate automation rule id: %w", err)
	}
	candidate := domain.Rule{
		ID:                 ruleID,
		Name:               req.Name,
		Description:        req.Description,
		ProjectID:          req.ProjectID,
		TriggerKind:        req.TriggerKind,
		Filter:             req.Filter,
		TargetBotID:        req.TargetBotID,
		ActionKind:         req.ActionKind,
		PromptTemplate:     req.PromptTemplate,
		ExecutionMode:      req.ExecutionMode,
		Enabled:            enabled,
		Trusted:            true,
		Source:             domain.SourceUser,
		CooldownSeconds:    req.CooldownSeconds,
		MaxTriggersPerHour: req.MaxTriggersPerHour,
		MaxChainDepth:      req.MaxChainDepth,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	dec := domain.DecideRuleWrite(candidate)
	if dec.Kind != domain.RuleWriteValid {
		return domain.Rule{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}
	saved, err := s.store.UpsertRule(ctx, dec.Normalized)
	if err != nil {
		return domain.Rule{}, err
	}
	s.publish(EventRuleUpdated, map[string]any{"rule": saved})
	return saved, nil
}

func (s *Service) UpdateRule(ctx context.Context, req UpdateRuleRequest) (domain.Rule, error) {
	if s.store == nil {
		return domain.Rule{}, fmt.Errorf("automations store is unavailable")
	}
	existing, ok, err := s.store.GetRule(ctx, req.ID)
	if err != nil {
		return domain.Rule{}, err
	}
	if !ok {
		return domain.Rule{}, domain.ErrNotFound
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.TriggerKind != nil {
		existing.TriggerKind = *req.TriggerKind
	}
	if req.Filter != nil {
		existing.Filter = *req.Filter
	}
	if req.TargetBotID != nil {
		existing.TargetBotID = *req.TargetBotID
	}
	if req.ActionKind != nil {
		existing.ActionKind = *req.ActionKind
	}
	if req.PromptTemplate != nil {
		existing.PromptTemplate = *req.PromptTemplate
	}
	if req.ExecutionMode != nil {
		existing.ExecutionMode = *req.ExecutionMode
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.CooldownSeconds != nil {
		existing.CooldownSeconds = *req.CooldownSeconds
	}
	if req.MaxTriggersPerHour != nil {
		existing.MaxTriggersPerHour = *req.MaxTriggersPerHour
	}
	if req.MaxChainDepth != nil {
		existing.MaxChainDepth = *req.MaxChainDepth
	}
	existing.UpdatedAt = s.now().UTC()

	dec := domain.DecideRuleWrite(existing)
	if dec.Kind != domain.RuleWriteValid {
		if strings.Contains(dec.Reason, "explicit trust") {
			return domain.Rule{}, fmt.Errorf("%w: %s", domain.ErrUntrustedRule, dec.Reason)
		}
		return domain.Rule{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}
	saved, err := s.store.UpsertRule(ctx, dec.Normalized)
	if err != nil {
		return domain.Rule{}, err
	}
	s.publish(EventRuleUpdated, map[string]any{"rule": saved})
	return saved, nil
}

// TrustRule records explicit human approval for a repository `.conduit/`
// automation rule so it can be enabled and executed.
func (s *Service) TrustRule(ctx context.Context, ruleID string, enable bool) (domain.Rule, error) {
	if s.store == nil {
		return domain.Rule{}, fmt.Errorf("automations store is unavailable")
	}
	existing, ok, err := s.store.GetRule(ctx, ruleID)
	if err != nil {
		return domain.Rule{}, err
	}
	if !ok {
		return domain.Rule{}, domain.ErrNotFound
	}
	existing.Trusted = true
	if enable {
		existing.Enabled = true
	}
	existing.UpdatedAt = s.now().UTC()
	saved, err := s.store.UpsertRule(ctx, existing)
	if err != nil {
		return domain.Rule{}, err
	}
	s.publish(EventRuleUpdated, map[string]any{"rule": saved})
	return saved, nil
}

func (s *Service) DeleteRule(ctx context.Context, ruleID string) error {
	if s.store == nil {
		return fmt.Errorf("automations store is unavailable")
	}
	deleted, err := s.store.DeleteRule(ctx, ruleID)
	if err != nil {
		return err
	}
	if !deleted {
		return domain.ErrNotFound
	}
	s.publish(EventRuleDeleted, map[string]any{"rule_id": ruleID})
	return nil
}

func (s *Service) ListExecutions(ctx context.Context, ruleID string, limit int) ([]domain.Execution, error) {
	if s.store == nil {
		return nil, fmt.Errorf("automations store is unavailable")
	}
	return s.store.ListExecutions(ctx, ruleID, limit)
}

// GlobalPaused returns the durable global Pause All Automations state.
func (s *Service) GlobalPaused(ctx context.Context) (bool, error) {
	var (
		loaded bool
		paused bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		loaded = s.pausedLoaded
		paused = s.globalPaused
		return nil
	})
	if loaded || s.store == nil {
		return paused, nil
	}
	stored, err := s.store.GetGlobalPaused(ctx)
	if err != nil {
		return false, err
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.pausedLoaded = true
		s.globalPaused = stored
		return nil
	})
	return stored, nil
}

// SetGlobalPaused toggles the global Pause All Automations state, persists it
// in Turso, notifies the scheduler callback so scheduled tasks stay in sync,
// and publishes a live event.
func (s *Service) SetGlobalPaused(ctx context.Context, paused bool) error {
	if s.store != nil {
		if err := s.store.SetGlobalPaused(ctx, paused); err != nil {
			return err
		}
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.pausedLoaded = true
		s.globalPaused = paused
		return nil
	})
	if s.onGlobalPausedChanged != nil {
		s.onGlobalPausedChanged(ctx, paused)
	}
	s.publish(EventPausedChanged, map[string]any{"paused": paused})
	return nil
}

// DispatchEvent evaluates all matching event-driven automation rules for ev,
// enforces DecideAutomationLoopGuard, executes allowed actions, and persists an
// audit execution record for every evaluated rule.
func (s *Service) DispatchEvent(ctx context.Context, ev domain.Event) ([]domain.Execution, error) {
	if s.store == nil {
		return nil, fmt.Errorf("automations store is unavailable")
	}
	if !domain.ValidTriggerKind(ev.TriggerKind) {
		return nil, fmt.Errorf("%w: unsupported trigger kind %q", domain.ErrInvalidRequest, ev.TriggerKind)
	}
	now := ev.OccurredAt.UTC()
	if now.IsZero() {
		now = s.now().UTC()
		ev.OccurredAt = now
	}
	rules, err := s.store.ListRules(ctx, ev.ProjectID)
	if err != nil {
		return nil, err
	}
	globalPaused, err := s.GlobalPaused(ctx)
	if err != nil {
		return nil, err
	}
	entityKey := domain.NormalizeEntityKey(ev)

	var results []domain.Execution
	for _, rule := range rules {
		if !domain.RuleMatchesEvent(rule, ev) {
			continue
		}
		// Explicitly disabled trusted rules stay quiet without cluttering run logs.
		if !rule.Enabled && rule.Trusted {
			continue
		}

		targetBot := strings.TrimPrefix(strings.TrimSpace(rule.TargetBotID), "@")
		if targetBot == "" && ev.TriggerKind == domain.TriggerBoardColumnChanged {
			targetBot = strings.TrimPrefix(strings.TrimSpace(ev.AssignedBotID), "@")
		}

		count, lastAt, err := s.store.RecentRuleEntityStats(ctx, rule.ID, entityKey, now.Add(-time.Hour))
		if err != nil {
			return results, err
		}

		// For untrusted repo rules (which are stored enabled=false by invariant),
		// pass RuleEnabled=true so DecideAutomationLoopGuard classifies them as
		// skipped_untrusted rather than silently disabled.
		effectiveEnabled := rule.Enabled || !rule.Trusted
		guard := domain.DecideAutomationLoopGuard(domain.LoopGuardFacts{
			Now:                    now,
			GlobalPaused:           globalPaused,
			RuleEnabled:            effectiveEnabled,
			RuleTrusted:            rule.Trusted,
			TriggerKind:            ev.TriggerKind,
			SourceBotID:            ev.SourceBotID,
			TargetBotID:            targetBot,
			ChainDepth:             ev.ChainDepth,
			MaxChainDepth:          rule.MaxChainDepth,
			CooldownSeconds:        rule.CooldownSeconds,
			MaxTriggersPerHour:     rule.MaxTriggersPerHour,
			RecentEntityExecutions: count,
			LastEntityExecutionAt:  lastAt,
		})

		execID, err := id.New("aexec")
		if err != nil {
			return results, fmt.Errorf("generate automation execution id: %w", err)
		}
		if guard.Kind != domain.LoopGuardAllow {
			fin := s.now().UTC()
			rec, recErr := s.store.RecordExecution(ctx, domain.Execution{
				ID:          execID,
				RuleID:      rule.ID,
				ProjectID:   firstNonEmpty(ev.ProjectID, rule.ProjectID),
				TriggerKind: ev.TriggerKind,
				EntityKey:   entityKey,
				ChainDepth:  ev.ChainDepth,
				Status:      guard.Status,
				Reason:      guard.Reason,
				ThreadID:    ev.ThreadID,
				StartedAt:   now,
				FinishedAt:  &fin,
			})
			if recErr != nil {
				return results, recErr
			}
			results = append(results, rec)
			s.publish(EventExecutionRecorded, map[string]any{"execution": rec, "rule_name": rule.Name})
			continue
		}

		// Persist a running row BEFORE execution so concurrent events see active
		// executions in cooldown/hourly-cap checks even if the turn is slow or fails.
		runningRec := domain.Execution{
			ID:          execID,
			RuleID:      rule.ID,
			ProjectID:   firstNonEmpty(ev.ProjectID, rule.ProjectID),
			TriggerKind: ev.TriggerKind,
			EntityKey:   entityKey,
			ChainDepth:  ev.ChainDepth,
			Status:      domain.ExecRunning,
			ThreadID:    ev.ThreadID,
			StartedAt:   now,
		}
		_, _ = s.store.RecordExecution(ctx, runningRec)

		prompt := domain.RenderPromptTemplate(rule.PromptTemplate, ev)
		execRes, execErr := s.executeSafely(ctx, ExecuteRuleRequest{
			ExecutionID: execID,
			Rule:        rule,
			Event:       ev,
			TargetBotID: targetBot,
			Prompt:      prompt,
			ChainDepth:  ev.ChainDepth + 1,
		})

		fin := s.now().UTC()
		status := domain.ExecExecuted
		reason := ""
		summary := sanitizeText(execRes.Summary, 4096)
		if execErr != nil {
			status = domain.ExecFailed
			reason = sanitizeText(execErr.Error(), 2048)
		}
		// Persist execution outcome with a fresh detached context so timeouts/cancellations
		// during the bot turn never lose the audit row or corrupt cooldown accounting.
		persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		rec, recErr := s.store.RecordExecution(persistCtx, domain.Execution{
			ID:          execID,
			RuleID:      rule.ID,
			ProjectID:   firstNonEmpty(ev.ProjectID, rule.ProjectID),
			TriggerKind: ev.TriggerKind,
			EntityKey:   entityKey,
			ChainDepth:  ev.ChainDepth,
			Status:      status,
			Reason:      reason,
			Summary:     summary,
			WorktreeID:  execRes.WorktreeID,
			ThreadID:    firstNonEmpty(execRes.ThreadID, ev.ThreadID),
			StartedAt:   now,
			FinishedAt:  &fin,
		})
		if recErr != nil {
			cancelPersist()
			return results, recErr
		}
		results = append(results, rec)

		if status == domain.ExecExecuted {
			// Re-read the latest rule row before updating LastTriggeredAt so a
			// mid-run disable or delete by the user is never overwritten.
			if latestRule, found, gerr := s.store.GetRule(persistCtx, rule.ID); gerr == nil && found {
				latestRule.LastTriggeredAt = &now
				latestRule.UpdatedAt = fin
				if updatedRule, uerr := s.store.UpsertRule(persistCtx, latestRule); uerr == nil {
					s.publish(EventRuleUpdated, map[string]any{"rule": updatedRule})
				}
			}
		}

		s.recordTelemetry(persistCtx, rule, rec)
		cancelPersist()
		s.publish(EventExecutionRecorded, map[string]any{"execution": rec, "rule_name": rule.Name})
	}
	return results, nil
}

// DryRunResult describes what one automation rule would do for a synthetic
// event without executing any bot turn or mutating execution history.
type DryRunResult struct {
	RuleID         string                 `json:"rule_id"`
	RuleName       string                 `json:"rule_name"`
	TargetBotID    string                 `json:"target_bot_id"`
	ExecutionMode  domain.ExecutionMode   `json:"execution_mode"`
	GuardStatus    domain.ExecutionStatus `json:"guard_status"`
	GuardReason    string                 `json:"guard_reason"`
	WouldExecute   bool                   `json:"would_execute"`
	RenderedPrompt string                 `json:"rendered_prompt"`
}

// DryRunEvent evaluates all matching automation rules against ev (including
// filters, loop guards, cooldown, and prompt rendering) with zero side effects.
func (s *Service) DryRunEvent(ctx context.Context, ev domain.Event) ([]DryRunResult, error) {
	if s.store == nil {
		return nil, fmt.Errorf("automations store is not configured")
	}
	now := s.now().UTC()
	globalPaused, err := s.GlobalPaused(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.store.ListRules(ctx, "")
	if err != nil {
		return nil, err
	}
	entityKey := domain.NormalizeEntityKey(ev)

	out := make([]DryRunResult, 0)
	for _, rule := range rules {
		if !domain.RuleMatchesEvent(rule, ev) {
			continue
		}
		targetBot := strings.TrimPrefix(strings.TrimSpace(rule.TargetBotID), "@")
		if targetBot == "" && ev.TriggerKind == domain.TriggerBoardColumnChanged {
			targetBot = strings.TrimPrefix(strings.TrimSpace(ev.AssignedBotID), "@")
		}
		count, lastAt, err := s.store.RecentRuleEntityStats(ctx, rule.ID, entityKey, now.Add(-time.Hour))
		if err != nil {
			return out, err
		}
		effectiveEnabled := rule.Enabled || !rule.Trusted
		guard := domain.DecideAutomationLoopGuard(domain.LoopGuardFacts{
			Now:                    now,
			GlobalPaused:           globalPaused,
			RuleEnabled:            effectiveEnabled,
			RuleTrusted:            rule.Trusted,
			TriggerKind:            ev.TriggerKind,
			SourceBotID:            ev.SourceBotID,
			TargetBotID:            targetBot,
			ChainDepth:             ev.ChainDepth,
			MaxChainDepth:          rule.MaxChainDepth,
			CooldownSeconds:        rule.CooldownSeconds,
			MaxTriggersPerHour:     rule.MaxTriggersPerHour,
			RecentEntityExecutions: count,
			LastEntityExecutionAt:  lastAt,
		})
		status := guard.Status
		reason := guard.Reason
		wouldExec := guard.Kind == domain.LoopGuardAllow && rule.Enabled
		if !rule.Enabled && rule.Trusted {
			status = domain.ExecSkippedPaused
			reason = "rule is disabled"
			wouldExec = false
		}
		if wouldExec {
			status = domain.ExecExecuted
			if reason == "" {
				reason = "would execute"
			}
		}
		out = append(out, DryRunResult{
			RuleID:         rule.ID,
			RuleName:       rule.Name,
			TargetBotID:    targetBot,
			ExecutionMode:  rule.ExecutionMode,
			GuardStatus:    status,
			GuardReason:    reason,
			WouldExecute:   wouldExec,
			RenderedPrompt: domain.RenderPromptTemplate(rule.PromptTemplate, ev),
		})
	}
	return out, nil
}

func (s *Service) executeSafely(ctx context.Context, req ExecuteRuleRequest) (res ExecuteRuleResult, err error) {
	if s.executor == nil {
		return ExecuteRuleResult{}, fmt.Errorf("automation executor is unavailable")
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("automation executor panicked: %v", r)
		}
	}()
	return s.executor.ExecuteRule(ctx, req)
}

func (s *Service) recordTelemetry(ctx context.Context, rule domain.Rule, rec domain.Execution) {
	if s.telemetry == nil || strings.TrimSpace(rec.ProjectID) == "" {
		return
	}
	durMs := int64(0)
	if rec.FinishedAt != nil {
		durMs = max(0, rec.FinishedAt.Sub(rec.StartedAt).Milliseconds())
	}
	evID, _ := id.New("tel")
	_, _ = s.telemetry.Record(ctx, projectstate.TelemetryEvent{
		ID:                     evID,
		ProjectID:              rec.ProjectID,
		ThreadID:               rec.ThreadID,
		BotID:                  rule.TargetBotID,
		EventKind:              projectstate.TelemetryBotHop,
		DurationMS:             durMs,
		HopCount:               int64(rec.ChainDepth + 1),
		RedactionPolicyVersion: "v1",
		ObservedAt:             rec.StartedAt,
	})
}

func (s *Service) publish(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func sanitizeText(raw string, maxBytes int) string {
	clean := strings.TrimSpace(redaction.Policy{}.Redact(raw).Text)
	if maxBytes > 0 && len(clean) > maxBytes {
		return clean[:maxBytes]
	}
	return clean
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
