package watchers

import (
	"fmt"
	"strings"
	"time"
)

type CreateFacts struct {
	ProjectID        string
	ThreadID         string
	RequestedByBotID string
	TargetBotID      string
	Kind             Kind
	Prompt           string
	DelaySeconds     int
	RunAt            *time.Time
	TTLSeconds       int
	PRNumber         int
	CICondition      CICondition
	TriggerBotID     string
	TerminalID       string
	OutputPattern    string
	ActiveInThread   int
	Now              time.Time
}

type CreateDecision struct {
	Allowed      bool
	LimitReached bool
	Reason       string
	Normalized   Watcher
}

func cleanBotRef(raw string) string {
	return strings.TrimPrefix(strings.TrimSpace(raw), "@")
}

// DecideCreateWatcher deterministically validates and normalizes a new one-shot
// watcher request, enforcing thread limits, delay bounds, and TTL caps.
func DecideCreateWatcher(f CreateFacts) CreateDecision {
	now := f.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	projectID := strings.TrimSpace(f.ProjectID)
	threadID := strings.TrimSpace(f.ThreadID)
	if projectID == "" || threadID == "" {
		return CreateDecision{Reason: "project_id and thread_id are required"}
	}
	if f.ActiveInThread >= MaxActivePerThread {
		return CreateDecision{
			LimitReached: true,
			Reason:       fmt.Sprintf("thread already has %d active watchers (max %d)", f.ActiveInThread, MaxActivePerThread),
		}
	}
	prompt := strings.TrimSpace(f.Prompt)
	if prompt == "" {
		return CreateDecision{Reason: "prompt is required"}
	}
	if len(prompt) > MaxPromptBytes {
		return CreateDecision{Reason: fmt.Sprintf("prompt exceeds %d bytes", MaxPromptBytes)}
	}

	reqBot := cleanBotRef(f.RequestedByBotID)
	targetBot := cleanBotRef(f.TargetBotID)
	if targetBot == "" {
		targetBot = reqBot
	}
	if targetBot == "" {
		return CreateDecision{Reason: "target_bot is required"}
	}

	ttl := DefaultTTL
	if f.TTLSeconds > 0 {
		ttl = time.Duration(f.TTLSeconds) * time.Second
	}
	if ttl > MaxTTL {
		ttl = MaxTTL
	}
	if ttl < time.Minute {
		ttl = time.Minute
	}

	w := Watcher{
		ProjectID:        projectID,
		ThreadID:         threadID,
		RequestedByBotID: reqBot,
		TargetBotID:      targetBot,
		Kind:             f.Kind,
		Prompt:           prompt,
		Status:           StatusActive,
		ExpiresAt:        now.Add(ttl),
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	switch f.Kind {
	case KindTimer:
		var runAt time.Time
		switch {
		case f.RunAt != nil && !f.RunAt.IsZero():
			runAt = f.RunAt.UTC()
		case f.DelaySeconds > 0:
			runAt = now.Add(time.Duration(f.DelaySeconds) * time.Second)
		default:
			return CreateDecision{Reason: "timer watcher requires delay_seconds or run_at"}
		}
		delta := runAt.Sub(now)
		if delta < MinDelay {
			return CreateDecision{Reason: fmt.Sprintf("timer delay must be at least %s", MinDelay)}
		}
		if delta > MaxDelay {
			return CreateDecision{Reason: fmt.Sprintf("timer delay exceeds max %s", MaxDelay)}
		}
		w.RunAt = &runAt
		// Ensure expiry extends cleanly past the scheduled timer.
		minExpiry := runAt.Add(15 * time.Minute)
		if w.ExpiresAt.Before(minExpiry) {
			w.ExpiresAt = minExpiry
		}

	case KindPRCI:
		if f.PRNumber <= 0 {
			return CreateDecision{Reason: "pr_ci watcher requires pr_number > 0"}
		}
		cond := f.CICondition
		if cond == "" {
			cond = CIFinished
		}
		if cond != CIFinished && cond != CIPassed && cond != CIFailed {
			return CreateDecision{Reason: fmt.Sprintf("unsupported ci_condition %q", cond)}
		}
		w.PRNumber = f.PRNumber
		w.CICondition = cond

	case KindBotTurn:
		trig := cleanBotRef(f.TriggerBotID)
		if trig == "" {
			return CreateDecision{Reason: "bot_turn watcher requires trigger_bot"}
		}
		w.TriggerBotID = trig

	case KindTerminalIdle:
		termID := strings.TrimSpace(f.TerminalID)
		if termID == "" {
			return CreateDecision{Reason: "terminal_idle watcher requires terminal_id"}
		}
		w.TerminalID = termID
		w.OutputPattern = strings.TrimSpace(f.OutputPattern)

	default:
		return CreateDecision{Reason: fmt.Sprintf("unsupported watcher kind %q (use timer, pr_ci, bot_turn, or terminal_idle)", f.Kind)}
	}

	return CreateDecision{Allowed: true, Normalized: w}
}

type EvalAction string

const (
	EvalNoop       EvalAction = "noop"
	EvalFire       EvalAction = "fire"
	EvalHoldPaused EvalAction = "hold_paused"
	EvalExpire     EvalAction = "expire"
)

type EvalDecision struct {
	Action EvalAction
	Detail string
}

// DecideTimerEval checks whether a timer watcher is due, paused, or expired.
func DecideTimerEval(w Watcher, now time.Time, paused bool) EvalDecision {
	if !w.IsOpen() {
		return EvalDecision{Action: EvalNoop}
	}
	now = now.UTC()
	if !w.ExpiresAt.IsZero() && now.After(w.ExpiresAt) {
		return EvalDecision{Action: EvalExpire, Detail: "watcher TTL expired"}
	}
	if w.Kind != KindTimer || w.RunAt == nil {
		return EvalDecision{Action: EvalNoop}
	}
	if now.Before(*w.RunAt) {
		return EvalDecision{Action: EvalNoop}
	}
	if paused {
		return EvalDecision{Action: EvalHoldPaused, Detail: "holding due timer while thread is paused"}
	}
	return EvalDecision{Action: EvalFire, Detail: "timer due"}
}

// DecidePRCIEval checks whether an observed PR CI overall state satisfies a
// pr_ci watcher ("passing" / "failing"). Pending/unknown states stay active.
func DecidePRCIEval(w Watcher, overallCI string, now time.Time, paused bool) EvalDecision {
	if !w.IsOpen() || w.Kind != KindPRCI {
		return EvalDecision{Action: EvalNoop}
	}
	now = now.UTC()
	if !w.ExpiresAt.IsZero() && now.After(w.ExpiresAt) {
		return EvalDecision{Action: EvalExpire, Detail: "PR CI watcher TTL expired"}
	}
	state := strings.ToLower(strings.TrimSpace(overallCI))
	isPass := state == "passing" || state == "success"
	isFail := state == "failing" || state == "failed" || state == "failure"
	if !isPass && !isFail {
		return EvalDecision{Action: EvalNoop}
	}
	matched := (w.CICondition == CIFinished && (isPass || isFail)) ||
		(w.CICondition == CIPassed && isPass) ||
		(w.CICondition == CIFailed && isFail)
	if !matched {
		return EvalDecision{Action: EvalNoop}
	}
	if paused {
		return EvalDecision{Action: EvalHoldPaused, Detail: fmt.Sprintf("PR #%d CI %s (waiting for resume)", w.PRNumber, state)}
	}
	return EvalDecision{Action: EvalFire, Detail: fmt.Sprintf("PR #%d CI %s", w.PRNumber, state)}
}

// DecideBotTurnEval checks whether a completed bot turn triggers a bot_turn watcher.
func DecideBotTurnEval(w Watcher, completedBotID string, now time.Time, paused bool) EvalDecision {
	if !w.IsOpen() || w.Kind != KindBotTurn {
		return EvalDecision{Action: EvalNoop}
	}
	now = now.UTC()
	if !w.ExpiresAt.IsZero() && now.After(w.ExpiresAt) {
		return EvalDecision{Action: EvalExpire, Detail: "bot_turn watcher TTL expired"}
	}
	if !strings.EqualFold(cleanBotRef(w.TriggerBotID), cleanBotRef(completedBotID)) {
		return EvalDecision{Action: EvalNoop}
	}
	if paused {
		return EvalDecision{Action: EvalHoldPaused, Detail: fmt.Sprintf("@%s finished (waiting for resume)", w.TriggerBotID)}
	}
	return EvalDecision{Action: EvalFire, Detail: fmt.Sprintf("@%s turn completed", w.TriggerBotID)}
}
