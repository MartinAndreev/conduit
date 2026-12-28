package schedules

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultWakeGraceSeconds bounds catch-up execution for run_on_wake schedules (24h).
	DefaultWakeGraceSeconds int64 = 24 * 60 * 60
	// missedThreshold marks an overdue task as a missed/sleep occurrence rather than
	// a normal tick jitter (e.g. > 2 minutes behind scheduled slot).
	missedThreshold = 2 * time.Minute
)

// DecisionKind classifies pure write-validation decisions.
type DecisionKind string

const (
	DecisionAllowed         DecisionKind = "allowed"
	DecisionInvalid         DecisionKind = "invalid"
	DecisionNotFound        DecisionKind = "not_found"
	DecisionVersionConflict DecisionKind = "version_conflict"
)

// WriteFacts holds all explicit inputs for DecideScheduleWrite.
type WriteFacts struct {
	IsUpdate         bool
	ExistingFound    bool
	ExistingVersion  int64
	ExpectedVersion  int64
	Scope            Scope
	ProjectID        string
	Name             string
	Prompt           string
	TargetBotID      string
	ExecutionMode    ExecutionMode
	Spec             ScheduleSpec
	WakePolicy       WakePolicy
	WakeGraceSeconds int64
}

// WriteDecision is the deterministic validation & normalization outcome for schedule writes.
type WriteDecision struct {
	Kind                     DecisionKind
	Code                     string
	Reason                   string
	NormalizedScope          Scope
	NormalizedMode           ExecutionMode
	NormalizedWakePolicy     WakePolicy
	NormalizedWakeGrace      int64
	NormalizedSpec           ScheduleSpec
	NormalizedTargetBotID    string
}

// DecideScheduleWrite validates and normalizes a scheduled task creation or update.
func DecideScheduleWrite(f WriteFacts) WriteDecision {
	if f.IsUpdate {
		if !f.ExistingFound {
			return WriteDecision{Kind: DecisionNotFound, Code: "not_found", Reason: "scheduled task does not exist"}
		}
		if f.ExpectedVersion > 0 && f.ExpectedVersion != f.ExistingVersion {
			return WriteDecision{
				Kind:   DecisionVersionConflict,
				Code:   "version_conflict",
				Reason: fmt.Sprintf("expected version %d, stored version is %d", f.ExpectedVersion, f.ExistingVersion),
			}
		}
	}

	name := strings.TrimSpace(f.Name)
	if name == "" {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_name", Reason: "schedule name is required"}
	}
	if len(name) > MaxNameBytes || !utf8.ValidString(name) {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_name", Reason: "schedule name exceeds length bound or is invalid UTF-8"}
	}
	prompt := strings.TrimSpace(f.Prompt)
	if prompt == "" {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_prompt", Reason: "schedule prompt is required"}
	}
	if len(prompt) > MaxPromptBytes || !utf8.ValidString(prompt) {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_prompt", Reason: "schedule prompt exceeds 16 KiB bound"}
	}

	scope := f.Scope
	if scope == "" {
		if strings.TrimSpace(f.ProjectID) != "" {
			scope = ScopeProject
		} else {
			scope = ScopeGlobal
		}
	}
	switch scope {
	case ScopeGlobal:
		if strings.TrimSpace(f.ProjectID) != "" {
			return WriteDecision{Kind: DecisionInvalid, Code: "invalid_scope", Reason: "global schedule must not set project_id"}
		}
	case ScopeProject:
		if strings.TrimSpace(f.ProjectID) == "" {
			return WriteDecision{Kind: DecisionInvalid, Code: "invalid_scope", Reason: "project schedule requires project_id"}
		}
	default:
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_scope", Reason: fmt.Sprintf("unsupported scope %q", scope)}
	}

	mode := f.ExecutionMode
	if mode == "" {
		mode = ModeReadOnly
	}
	if mode != ModeReadOnly && mode != ModeActionWorktree {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_mode", Reason: fmt.Sprintf("unsupported execution mode %q", mode)}
	}
	if mode == ModeActionWorktree && scope != ScopeProject {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_mode", Reason: "action_worktree mode requires a project-scoped schedule"}
	}

	wake := f.WakePolicy
	if wake == "" {
		wake = WakePolicySkip
	}
	if wake != WakePolicySkip && wake != WakePolicyRunOnWake {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_wake_policy", Reason: fmt.Sprintf("unsupported wake policy %q", wake)}
	}
	grace := f.WakeGraceSeconds
	if grace < 0 {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_wake_grace", Reason: "wake_grace_seconds must be non-negative"}
	}
	if wake == WakePolicyRunOnWake && grace == 0 {
		grace = DefaultWakeGraceSeconds
	}

	botID := strings.TrimPrefix(strings.TrimSpace(f.TargetBotID), "@")
	if botID == "" {
		botID = "assistant"
	}

	spec, err := normalizeAndValidateSpec(f.Spec)
	if err != nil {
		return WriteDecision{Kind: DecisionInvalid, Code: "invalid_schedule", Reason: err.Error()}
	}

	return WriteDecision{
		Kind:                  DecisionAllowed,
		NormalizedScope:       scope,
		NormalizedMode:        mode,
		NormalizedWakePolicy:  wake,
		NormalizedWakeGrace:   grace,
		NormalizedSpec:        spec,
		NormalizedTargetBotID: botID,
	}
}

func normalizeAndValidateSpec(spec ScheduleSpec) (ScheduleSpec, error) {
	tz := strings.TrimSpace(spec.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	if len(tz) > MaxTimezoneBytes {
		return ScheduleSpec{}, fmt.Errorf("timezone exceeds max length")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return ScheduleSpec{}, fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	spec.Timezone = tz

	switch spec.Kind {
	case KindOnce:
		if spec.RunAt == nil || spec.RunAt.IsZero() {
			return ScheduleSpec{}, fmt.Errorf("once schedule requires run_at timestamp")
		}
		t := spec.RunAt.UTC()
		spec.RunAt = &t
	case KindInterval:
		if spec.IntervalMinutes < 1 || spec.IntervalMinutes > 365*24*60 {
			return ScheduleSpec{}, fmt.Errorf("interval_minutes must be between 1 and %d", 365*24*60)
		}
	case KindDaily:
		if err := validateHourMinute(spec.Hour, spec.Minute); err != nil {
			return ScheduleSpec{}, err
		}
	case KindWeekly:
		if err := validateHourMinute(spec.Hour, spec.Minute); err != nil {
			return ScheduleSpec{}, err
		}
		if len(spec.Weekdays) == 0 {
			return ScheduleSpec{}, fmt.Errorf("weekly schedule requires at least one weekday (0-6)")
		}
		dedup := make([]int, 0, len(spec.Weekdays))
		for _, wd := range spec.Weekdays {
			if wd < 0 || wd > 6 {
				return ScheduleSpec{}, fmt.Errorf("weekday %d out of range [0,6]", wd)
			}
			if !slices.Contains(dedup, wd) {
				dedup = append(dedup, wd)
			}
		}
		slices.Sort(dedup)
		spec.Weekdays = dedup
	case KindMonthly:
		if err := validateHourMinute(spec.Hour, spec.Minute); err != nil {
			return ScheduleSpec{}, err
		}
		if spec.DayOfMonth < 1 || spec.DayOfMonth > 31 {
			return ScheduleSpec{}, fmt.Errorf("day_of_month must be between 1 and 31")
		}
	case KindYearly:
		if err := validateHourMinute(spec.Hour, spec.Minute); err != nil {
			return ScheduleSpec{}, err
		}
		if spec.Month < 1 || spec.Month > 12 {
			return ScheduleSpec{}, fmt.Errorf("month must be between 1 and 12")
		}
		if spec.DayOfMonth < 1 || spec.DayOfMonth > 31 {
			return ScheduleSpec{}, fmt.Errorf("day_of_month must be between 1 and 31")
		}
	case KindCron:
		expr := strings.TrimSpace(spec.CronExpr)
		if expr == "" || len(expr) > MaxCronBytes {
			return ScheduleSpec{}, fmt.Errorf("cron_expr is required")
		}
		if _, err := ParseCron(expr); err != nil {
			return ScheduleSpec{}, err
		}
		spec.CronExpr = expr
	default:
		return ScheduleSpec{}, fmt.Errorf("unsupported schedule kind %q", spec.Kind)
	}
	return spec, nil
}

func validateHourMinute(hour, minute int) error {
	if hour < 0 || hour > 23 {
		return fmt.Errorf("hour %d out of range [0,23]", hour)
	}
	if minute < 0 || minute > 59 {
		return fmt.Errorf("minute %d out of range [0,59]", minute)
	}
	return nil
}

// ComputeNextOccurrence computes the next UTC run time strictly after `after`
// honoring IANA timezones, DST transitions, and leap years (e.g. Feb 29).
// For one-shot (`once`) schedules already in the past, returns ok=false.
func ComputeNextOccurrence(spec ScheduleSpec, after time.Time) (time.Time, bool, error) {
	norm, err := normalizeAndValidateSpec(spec)
	if err != nil {
		return time.Time{}, false, err
	}
	loc, err := time.LoadLocation(norm.Timezone)
	if err != nil {
		return time.Time{}, false, err
	}
	base := after.UTC()
	localBase := base.In(loc)

	switch norm.Kind {
	case KindOnce:
		if norm.RunAt.After(base) {
			return norm.RunAt.UTC(), true, nil
		}
		return time.Time{}, false, nil

	case KindInterval:
		step := time.Duration(norm.IntervalMinutes) * time.Minute
		next := base.Truncate(time.Second).Add(step)
		return next.UTC(), true, nil

	case KindDaily:
		candidate := wallClockInLoc(localBase.Year(), localBase.Month(), localBase.Day(), norm.Hour, norm.Minute, loc)
		if !candidate.After(base) {
			nextDay := localBase.AddDate(0, 0, 1)
			candidate = wallClockInLoc(nextDay.Year(), nextDay.Month(), nextDay.Day(), norm.Hour, norm.Minute, loc)
		}
		return candidate.UTC(), true, nil

	case KindWeekly:
		for offset := 0; offset <= 8; offset++ {
			day := localBase.AddDate(0, 0, offset)
			if !slices.Contains(norm.Weekdays, int(day.Weekday())) {
				continue
			}
			candidate := wallClockInLoc(day.Year(), day.Month(), day.Day(), norm.Hour, norm.Minute, loc)
			if candidate.After(base) {
				return candidate.UTC(), true, nil
			}
		}
		return time.Time{}, false, fmt.Errorf("could not find next weekly occurrence")

	case KindMonthly:
		year, month := localBase.Year(), localBase.Month()
		for i := 0; i < 48; i++ {
			d := clampDayOfMonth(year, month, norm.DayOfMonth)
			candidate := wallClockInLoc(year, month, d, norm.Hour, norm.Minute, loc)
			if candidate.After(base) {
				return candidate.UTC(), true, nil
			}
			month++
			if month > time.December {
				month = time.January
				year++
			}
		}
		return time.Time{}, false, fmt.Errorf("could not find next monthly occurrence")

	case KindYearly:
		year := localBase.Year()
		for i := 0; i < 8; i++ {
			targetMonth := time.Month(norm.Month)
			d := clampDayOfMonth(year, targetMonth, norm.DayOfMonth)
			candidate := wallClockInLoc(year, targetMonth, d, norm.Hour, norm.Minute, loc)
			if candidate.After(base) {
				return candidate.UTC(), true, nil
			}
			year++
		}
		return time.Time{}, false, fmt.Errorf("could not find next yearly occurrence")

	case KindCron:
		parsed, err := ParseCron(norm.CronExpr)
		if err != nil {
			return time.Time{}, false, err
		}
		next, ok := parsed.Next(base, loc)
		return next, ok, nil

	default:
		return time.Time{}, false, fmt.Errorf("unsupported schedule kind %q", norm.Kind)
	}
}

// wallClockInLoc constructs a timezone-aware wall-clock timestamp. If the
// requested HH:MM falls inside a DST spring-forward gap (non-existent local
// time), Go's time.Date shifts forward consistently into the valid post-gap hour.
func wallClockInLoc(year int, month time.Month, day, hour, minute int, loc *time.Location) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, loc)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func clampDayOfMonth(year int, month time.Month, day int) int {
	maxDay := daysInMonth(year, month)
	if day > maxDay {
		return maxDay
	}
	if day < 1 {
		return 1
	}
	return day
}

// MissedRunKind classifies DecideMissedRunPolicy outcomes.
type MissedRunKind string

const (
	MissedSkip              MissedRunKind = "skip"
	MissedRunOnceOnWake     MissedRunKind = "run_once_on_wake"
	MissedExpiredPastGrace  MissedRunKind = "expired_past_grace"
)

// MissedRunFacts captures all inputs for DecideMissedRunPolicy.
type MissedRunFacts struct {
	Policy           WakePolicy
	ScheduledFor     time.Time
	Now              time.Time
	WakeGraceSeconds int64
}

// MissedRunDecision reports whether a missed schedule slot should be skipped or
// executed once upon wake/startup.
type MissedRunDecision struct {
	Kind   MissedRunKind
	Reason string
}

// DecideMissedRunPolicy deterministically decides how to handle a missed
// schedule slot after sleep or daemon downtime (Spec 021).
func DecideMissedRunPolicy(f MissedRunFacts) MissedRunDecision {
	if f.Policy != WakePolicyRunOnWake {
		return MissedRunDecision{
			Kind:   MissedSkip,
			Reason: "wake policy is skip; missed occurrence skipped",
		}
	}
	overdue := f.Now.UTC().Sub(f.ScheduledFor.UTC())
	if f.WakeGraceSeconds > 0 {
		grace := time.Duration(f.WakeGraceSeconds) * time.Second
		if overdue > grace {
			return MissedRunDecision{
				Kind:   MissedExpiredPastGrace,
				Reason: fmt.Sprintf("missed run overdue by %s exceeds wake grace window %s", overdue.Round(time.Second), grace),
			}
		}
	}
	return MissedRunDecision{
		Kind:   MissedRunOnceOnWake,
		Reason: fmt.Sprintf("wake policy run_on_wake triggered single catch-up run (overdue %s)", overdue.Round(time.Second)),
	}
}

// DueDecisionKind classifies DecideScheduleDue outcomes.
type DueDecisionKind string

const (
	DueNotEnabled      DueDecisionKind = "not_enabled"
	DueNotYet          DueDecisionKind = "not_yet"
	DueRunNow          DueDecisionKind = "run_now"
	DueMissedRunOnWake DueDecisionKind = "missed_run_on_wake"
	DueMissedSkip      DueDecisionKind = "missed_skip"
	DueCompletedOnce   DueDecisionKind = "completed_once"
)

// DueFacts captures all explicit inputs for DecideScheduleDue.
type DueFacts struct {
	Task          ScheduledTask
	Now           time.Time
	LastHeartbeat time.Time
	GlobalPaused  bool
}

// DueDecision tells the scheduler loop whether to run, skip, or wait, and the
// exact next_run_at to persist.
type DueDecision struct {
	Kind         DueDecisionKind
	TriggerKind  TriggerKind
	ScheduledFor *time.Time
	NextRunAt    *time.Time
	DisableAfter bool
	Reason       string
}

// DecideScheduleDue evaluates a single ScheduledTask at `Now` cleanly without
// reading clocks or performing I/O. It detects machine sleep / daemon downtime
// gaps, applies DecideMissedRunPolicy, and guarantees run_on_wake runs at most
// ONCE per wake cycle while advancing NextRunAt strictly into the future.
func DecideScheduleDue(f DueFacts) DueDecision {
	now := f.Now.UTC()
	if f.GlobalPaused {
		return DueDecision{Kind: DueNotEnabled, NextRunAt: f.Task.NextRunAt, Reason: "all automations globally paused"}
	}
	if !f.Task.Enabled {
		return DueDecision{Kind: DueNotEnabled, NextRunAt: f.Task.NextRunAt, Reason: "schedule is disabled"}
	}

	var dueAt time.Time
	if f.Task.NextRunAt != nil && !f.Task.NextRunAt.IsZero() {
		dueAt = f.Task.NextRunAt.UTC()
	} else {
		// Initialize next occurrence if absent.
		next, ok, err := ComputeNextOccurrence(f.Task.Spec, now)
		if err != nil || !ok {
			return DueDecision{
				Kind:         DueCompletedOnce,
				DisableAfter: f.Task.Spec.Kind == KindOnce,
				Reason:       "no future occurrence for schedule",
			}
		}
		return DueDecision{
			Kind:      DueNotYet,
			NextRunAt: &next,
			Reason:    "initialized next occurrence",
		}
	}

	if now.Before(dueAt) {
		return DueDecision{Kind: DueNotYet, NextRunAt: &dueAt, Reason: "scheduled time not reached yet"}
	}

	// Compute the subsequent future run time strictly after `now` (never replays a burst).
	var nextPtr *time.Time
	disableAfter := false
	if f.Task.Spec.Kind == KindOnce {
		disableAfter = true
	} else if next, ok, err := ComputeNextOccurrence(f.Task.Spec, now); err == nil && ok {
		n := next.UTC()
		nextPtr = &n
	}

	scheduledFor := dueAt
	// Determine whether this slot was missed across sleep/downtime.
	overdue := now.Sub(dueAt)
	sleptPastDue := overdue > missedThreshold || (!f.LastHeartbeat.IsZero() && now.Sub(f.LastHeartbeat.UTC()) > missedThreshold && dueAt.Before(now.Add(-time.Minute)))
	if sleptPastDue {
		missed := DecideMissedRunPolicy(MissedRunFacts{
			Policy:           f.Task.WakePolicy,
			ScheduledFor:     dueAt,
			Now:              now,
			WakeGraceSeconds: f.Task.WakeGraceSeconds,
		})
		if missed.Kind == MissedRunOnceOnWake {
			return DueDecision{
				Kind:         DueMissedRunOnWake,
				TriggerKind:  TriggerWakeCatchup,
				ScheduledFor: &scheduledFor,
				NextRunAt:    nextPtr,
				DisableAfter: disableAfter,
				Reason:       missed.Reason,
			}
		}
		return DueDecision{
			Kind:         DueMissedSkip,
			TriggerKind:  TriggerScheduled,
			ScheduledFor: &scheduledFor,
			NextRunAt:    nextPtr,
			DisableAfter: disableAfter,
			Reason:       missed.Reason,
		}
	}

	return DueDecision{
		Kind:         DueRunNow,
		TriggerKind:  TriggerScheduled,
		ScheduledFor: &scheduledFor,
		NextRunAt:    nextPtr,
		DisableAfter: disableAfter,
		Reason:       "schedule is due",
	}
}
