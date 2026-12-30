package automations

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RuleWriteKind classifies the pure validation result of DecideRuleWrite.
type RuleWriteKind string

const (
	RuleWriteValid   RuleWriteKind = "valid"
	RuleWriteInvalid RuleWriteKind = "invalid"
)

// RuleWriteDecision is the normalized outcome of DecideRuleWrite.
type RuleWriteDecision struct {
	Kind       RuleWriteKind
	Reason     string
	Normalized Rule
}

// DecideRuleWrite validates and normalizes a rule before persistence, enforcing
// default loop-guard bounds and the repository `.conduit/` trust invariant.
func DecideRuleWrite(in Rule) RuleWriteDecision {
	r := in
	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.ProjectID = strings.TrimSpace(r.ProjectID)
	r.TargetBotID = strings.TrimPrefix(strings.TrimSpace(r.TargetBotID), "@")
	r.PromptTemplate = strings.TrimSpace(r.PromptTemplate)
	r.Filter.SourceBotID = strings.TrimPrefix(strings.TrimSpace(r.Filter.SourceBotID), "@")
	r.Filter.TargetColumn = strings.TrimSpace(r.Filter.TargetColumn)
	r.Filter.BranchPrefix = strings.TrimSpace(r.Filter.BranchPrefix)

	if r.Name == "" {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: "rule name is required"}
	}
	if !ValidTriggerKind(r.TriggerKind) {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: fmt.Sprintf("unsupported trigger kind %q", r.TriggerKind)}
	}
	if r.ActionKind == "" {
		r.ActionKind = ActionRunBotTurn
	}
	if !ValidActionKind(r.ActionKind) {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: fmt.Sprintf("unsupported action kind %q", r.ActionKind)}
	}
	if r.ExecutionMode == "" {
		r.ExecutionMode = ModeReadOnly
	}
	if !ValidExecutionMode(r.ExecutionMode) {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: fmt.Sprintf("unsupported execution mode %q", r.ExecutionMode)}
	}
	if r.ActionKind == ActionRunBotTurn && r.TargetBotID == "" && r.TriggerKind != TriggerBoardColumnChanged {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: "target_bot_id is required for run_bot_turn rules"}
	}
	if r.TriggerKind == TriggerTaskCompleted && r.Filter.SourceBotID != "" && strings.EqualFold(r.Filter.SourceBotID, r.TargetBotID) {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: "on_task_completed rule cannot target the same bot as source_bot_id"}
	}
	if r.Source == "" {
		r.Source = SourceUser
	}
	if r.Source == SourceUser {
		r.Trusted = true
	}
	if !r.Trusted && r.Enabled {
		return RuleWriteDecision{Kind: RuleWriteInvalid, Reason: ErrUntrustedRule.Error()}
	}
	if r.CooldownSeconds <= 0 {
		r.CooldownSeconds = DefaultCooldownSeconds
	}
	if r.MaxTriggersPerHour <= 0 {
		r.MaxTriggersPerHour = DefaultMaxTriggersPerHour
	}
	if r.MaxTriggersPerHour > MaxAllowedTriggersPerHour {
		r.MaxTriggersPerHour = MaxAllowedTriggersPerHour
	}
	if r.MaxChainDepth <= 0 {
		r.MaxChainDepth = DefaultMaxChainDepth
	}
	if r.MaxChainDepth > MaxAllowedChainDepth {
		r.MaxChainDepth = MaxAllowedChainDepth
	}
	return RuleWriteDecision{Kind: RuleWriteValid, Normalized: r}
}

// NormalizeEntityKey derives a stable entity key for loop-guard cooldown and
// hourly-cap accounting (e.g. PR number, Kanban card, or thread+bot).
func NormalizeEntityKey(ev Event) string {
	if k := strings.TrimSpace(ev.EntityKey); k != "" {
		return k
	}
	pid := strings.TrimSpace(ev.ProjectID)
	switch ev.TriggerKind {
	case TriggerCIFailed, TriggerPRComment:
		if ev.PRNumber > 0 {
			return fmt.Sprintf("%s:pr:%d", pid, ev.PRNumber)
		}
		if b := strings.TrimSpace(ev.Branch); b != "" {
			return fmt.Sprintf("%s:branch:%s", pid, b)
		}
	case TriggerBoardColumnChanged:
		if c := strings.TrimSpace(ev.CardID); c != "" {
			return fmt.Sprintf("%s:card:%s", pid, c)
		}
	case TriggerTaskCompleted:
		if t := strings.TrimSpace(ev.ThreadID); t != "" {
			return fmt.Sprintf("%s:thread:%s", pid, t)
		}
	}
	if t := strings.TrimSpace(ev.ThreadID); t != "" {
		return fmt.Sprintf("%s:thread:%s", pid, t)
	}
	return fmt.Sprintf("%s:%s", pid, ev.TriggerKind)
}

// RuleMatchesEvent deterministically evaluates whether rule's trigger and filter
// match ev.
func RuleMatchesEvent(rule Rule, ev Event) bool {
	if rule.TriggerKind != ev.TriggerKind {
		return false
	}
	if rule.ProjectID != "" && !strings.EqualFold(rule.ProjectID, strings.TrimSpace(ev.ProjectID)) {
		return false
	}
	if rule.Filter.SourceBotID != "" {
		src := strings.TrimPrefix(strings.TrimSpace(ev.SourceBotID), "@")
		if !strings.EqualFold(rule.Filter.SourceBotID, src) {
			return false
		}
	}
	if rule.Filter.TargetColumn != "" {
		if !strings.EqualFold(rule.Filter.TargetColumn, strings.TrimSpace(ev.ToColumn)) {
			return false
		}
		// Never re-fire on a no-op same-column move.
		if strings.EqualFold(strings.TrimSpace(ev.FromColumn), strings.TrimSpace(ev.ToColumn)) {
			return false
		}
	}
	if rule.Filter.BranchPrefix != "" {
		if !strings.HasPrefix(strings.TrimSpace(ev.Branch), rule.Filter.BranchPrefix) {
			return false
		}
	}
	if rule.Filter.OnlyOnSuccess != nil && *rule.Filter.OnlyOnSuccess && !ev.Success {
		return false
	}
	return true
}

// LoopGuardKind classifies the deterministic outcome of DecideAutomationLoopGuard.
type LoopGuardKind string

const (
	LoopGuardAllow           LoopGuardKind = "allow"
	LoopGuardSkipPaused      LoopGuardKind = "skip_paused"
	LoopGuardSkipDisabled    LoopGuardKind = "skip_disabled"
	LoopGuardSkipUntrusted   LoopGuardKind = "skip_untrusted"
	LoopGuardBlockSelfLoop   LoopGuardKind = "block_self_loop"
	LoopGuardBlockChainDepth LoopGuardKind = "block_chain_depth"
	LoopGuardBlockHourlyCap  LoopGuardKind = "block_hourly_cap"
	LoopGuardBlockCooldown   LoopGuardKind = "block_cooldown"
)

// LoopGuardFacts are the pure inputs to DecideAutomationLoopGuard (spec 021).
type LoopGuardFacts struct {
	Now                    time.Time
	GlobalPaused           bool
	RuleEnabled            bool
	RuleTrusted            bool
	TriggerKind            TriggerKind
	SourceBotID            string
	TargetBotID            string
	ChainDepth             int
	MaxChainDepth          int
	CooldownSeconds        int
	MaxTriggersPerHour     int
	RecentEntityExecutions int
	LastEntityExecutionAt  *time.Time
}

// LoopGuardDecision is the typed outcome of DecideAutomationLoopGuard.
type LoopGuardDecision struct {
	Kind   LoopGuardKind
	Status ExecutionStatus
	Reason string
}

// DecideAutomationLoopGuard deterministically enforces global pause, trust,
// anti-self-loop, max chain depth, hourly cap per entity, and cooldown bounds.
func DecideAutomationLoopGuard(f LoopGuardFacts) LoopGuardDecision {
	if f.GlobalPaused {
		return LoopGuardDecision{
			Kind:   LoopGuardSkipPaused,
			Status: ExecSkippedPaused,
			Reason: "all automations are globally paused",
		}
	}
	if !f.RuleEnabled {
		return LoopGuardDecision{
			Kind:   LoopGuardSkipDisabled,
			Status: ExecSkippedPaused,
			Reason: "automation rule is disabled",
		}
	}
	if !f.RuleTrusted {
		return LoopGuardDecision{
			Kind:   LoopGuardSkipUntrusted,
			Status: ExecSkippedUntrusted,
			Reason: "repository automation rule is untrusted; explicit human approval required",
		}
	}
	src := strings.TrimPrefix(strings.TrimSpace(f.SourceBotID), "@")
	dst := strings.TrimPrefix(strings.TrimSpace(f.TargetBotID), "@")
	if f.TriggerKind == TriggerTaskCompleted && src != "" && dst != "" && strings.EqualFold(src, dst) {
		return LoopGuardDecision{
			Kind:   LoopGuardBlockSelfLoop,
			Status: ExecSkippedLoopGuard,
			Reason: fmt.Sprintf("self-trigger blocked: bot @%s cannot trigger itself on task completion", dst),
		}
	}
	maxDepth := f.MaxChainDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxChainDepth
	}
	if f.ChainDepth >= maxDepth {
		return LoopGuardDecision{
			Kind:   LoopGuardBlockChainDepth,
			Status: ExecSkippedLoopGuard,
			Reason: fmt.Sprintf("chain depth limit reached (%d/%d)", f.ChainDepth, maxDepth),
		}
	}
	maxPerHour := f.MaxTriggersPerHour
	if maxPerHour <= 0 {
		maxPerHour = DefaultMaxTriggersPerHour
	}
	if f.RecentEntityExecutions >= maxPerHour {
		return LoopGuardDecision{
			Kind:   LoopGuardBlockHourlyCap,
			Status: ExecSkippedLoopGuard,
			Reason: fmt.Sprintf("hourly trigger cap reached for entity (%d/%d)", f.RecentEntityExecutions, maxPerHour),
		}
	}
	cooldown := f.CooldownSeconds
	if cooldown <= 0 {
		cooldown = DefaultCooldownSeconds
	}
	if f.LastEntityExecutionAt != nil && !f.Now.IsZero() {
		elapsed := f.Now.UTC().Sub(f.LastEntityExecutionAt.UTC())
		if elapsed < time.Duration(cooldown)*time.Second {
			rem := time.Duration(cooldown)*time.Second - elapsed
			return LoopGuardDecision{
				Kind:   LoopGuardBlockCooldown,
				Status: ExecSkippedCooldown,
				Reason: fmt.Sprintf("entity cooldown active (%ds remaining)", int(rem.Seconds())+1),
			}
		}
	}
	return LoopGuardDecision{
		Kind:   LoopGuardAllow,
		Status: ExecExecuted,
		Reason: "allowed by automation loop guard",
	}
}

// RenderPromptTemplate expands known safe event placeholders in tpl.
func RenderPromptTemplate(tpl string, ev Event) string {
	base := strings.TrimSpace(tpl)
	if base == "" {
		switch ev.TriggerKind {
		case TriggerTaskCompleted:
			base = "Review the work just completed by @{{source_bot_id}} in this thread and report findings or run tests."
		case TriggerCIFailed:
			base = "CI failed on branch {{branch}} (PR #{{pr_number}}). Analyze the failure summary and propose a fix:\n{{ci_summary}}"
		case TriggerPRComment:
			base = "New PR #{{pr_number}} review comment from {{comment_author}}:\n{{comment_body}}"
		case TriggerBoardColumnChanged:
			base = "Board card \"{{card_title}}\" moved to {{to_column}}. Prepare the worktree and start implementation."
		default:
			base = "Handle automation event {{trigger_kind}}."
		}
	}
	prNum := ""
	if ev.PRNumber > 0 {
		prNum = strconv.Itoa(ev.PRNumber)
	}
	replacer := strings.NewReplacer(
		"{{trigger_kind}}", string(ev.TriggerKind),
		"{{project_id}}", strings.TrimSpace(ev.ProjectID),
		"{{thread_id}}", strings.TrimSpace(ev.ThreadID),
		"{{source_bot_id}}", strings.TrimPrefix(strings.TrimSpace(ev.SourceBotID), "@"),
		"{{branch}}", strings.TrimSpace(ev.Branch),
		"{{pr_number}}", prNum,
		"{{card_id}}", strings.TrimSpace(ev.CardID),
		// A name in the title of a card must not call a bot that the rule does not.
		"{{card_title}}", strings.ReplaceAll(strings.TrimSpace(ev.CardTitle), "@", "@ "),
		"{{from_column}}", strings.TrimSpace(ev.FromColumn),
		"{{to_column}}", strings.TrimSpace(ev.ToColumn),
		"{{ci_summary}}", strings.TrimSpace(ev.CISummary),
		"{{comment_author}}", strings.TrimSpace(ev.CommentAuthor),
		"{{comment_body}}", strings.TrimSpace(ev.CommentBody),
	)
	return replacer.Replace(base)
}
