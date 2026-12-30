package automations

import (
	"strings"
	"testing"
	"time"
)

func TestDecideRuleWrite(t *testing.T) {
	// Untrusted repo rule cannot be enabled.
	dec := DecideRuleWrite(Rule{
		Name:        "Repo CI triage",
		TriggerKind: TriggerCIFailed,
		TargetBotID: "coder",
		Source:      SourceRepo,
		Trusted:     false,
		Enabled:     true,
	})
	if dec.Kind != RuleWriteInvalid {
		t.Fatalf("expected untrusted repo rule with enabled=true to fail, got %+v", dec)
	}

	// Self-looping on_task_completed rule is rejected.
	dec = DecideRuleWrite(Rule{
		Name:        "Self loop",
		TriggerKind: TriggerTaskCompleted,
		Filter:      TriggerFilter{SourceBotID: "@coder"},
		TargetBotID: "coder",
		Enabled:     true,
	})
	if dec.Kind != RuleWriteInvalid {
		t.Fatalf("expected self-loop rule to fail, got %+v", dec)
	}

	// Valid user rule gets normalized defaults and Trusted=true.
	dec = DecideRuleWrite(Rule{
		Name:        "Coder -> Reviewer",
		TriggerKind: TriggerTaskCompleted,
		Filter:      TriggerFilter{SourceBotID: "@coder"},
		TargetBotID: "@reviewer",
		Enabled:     true,
	})
	if dec.Kind != RuleWriteValid {
		t.Fatalf("expected valid rule, got %+v", dec)
	}
	if !dec.Normalized.Trusted || dec.Normalized.TargetBotID != "reviewer" || dec.Normalized.Filter.SourceBotID != "coder" {
		t.Fatalf("unexpected normalization: %+v", dec.Normalized)
	}
	if dec.Normalized.CooldownSeconds != DefaultCooldownSeconds || dec.Normalized.MaxTriggersPerHour != DefaultMaxTriggersPerHour || dec.Normalized.MaxChainDepth != DefaultMaxChainDepth {
		t.Fatalf("expected default loop-guard bounds, got %+v", dec.Normalized)
	}
}

func TestDecideAutomationLoopGuard(t *testing.T) {
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	base := LoopGuardFacts{
		Now:                now,
		RuleEnabled:        true,
		RuleTrusted:        true,
		TriggerKind:        TriggerTaskCompleted,
		SourceBotID:        "coder",
		TargetBotID:        "reviewer",
		ChainDepth:         0,
		MaxChainDepth:      3,
		CooldownSeconds:    60,
		MaxTriggersPerHour: 5,
	}

	if d := DecideAutomationLoopGuard(base); d.Kind != LoopGuardAllow {
		t.Fatalf("expected allow, got %+v", d)
	}

	paused := base
	paused.GlobalPaused = true
	if d := DecideAutomationLoopGuard(paused); d.Kind != LoopGuardSkipPaused {
		t.Fatalf("expected skip_paused, got %+v", d)
	}

	untrusted := base
	untrusted.RuleTrusted = false
	if d := DecideAutomationLoopGuard(untrusted); d.Kind != LoopGuardSkipUntrusted {
		t.Fatalf("expected skip_untrusted, got %+v", d)
	}

	selfLoop := base
	selfLoop.TargetBotID = "coder"
	if d := DecideAutomationLoopGuard(selfLoop); d.Kind != LoopGuardBlockSelfLoop {
		t.Fatalf("expected block_self_loop, got %+v", d)
	}

	deep := base
	deep.ChainDepth = 3
	if d := DecideAutomationLoopGuard(deep); d.Kind != LoopGuardBlockChainDepth {
		t.Fatalf("expected block_chain_depth, got %+v", d)
	}

	capped := base
	capped.RecentEntityExecutions = 5
	if d := DecideAutomationLoopGuard(capped); d.Kind != LoopGuardBlockHourlyCap {
		t.Fatalf("expected block_hourly_cap, got %+v", d)
	}

	recent := now.Add(-20 * time.Second)
	cooling := base
	cooling.LastEntityExecutionAt = &recent
	if d := DecideAutomationLoopGuard(cooling); d.Kind != LoopGuardBlockCooldown {
		t.Fatalf("expected block_cooldown, got %+v", d)
	}

	expired := now.Add(-65 * time.Second)
	afterCooldown := base
	afterCooldown.LastEntityExecutionAt = &expired
	if d := DecideAutomationLoopGuard(afterCooldown); d.Kind != LoopGuardAllow {
		t.Fatalf("expected allow after cooldown elapsed, got %+v", d)
	}
}

func TestRuleMatchesEventAndRenderTemplate(t *testing.T) {
	onlyOK := true
	rule := Rule{
		ProjectID:   "proj_1",
		TriggerKind: TriggerTaskCompleted,
		Filter:      TriggerFilter{SourceBotID: "coder", OnlyOnSuccess: &onlyOK},
		TargetBotID: "reviewer",
	}
	if !RuleMatchesEvent(rule, Event{TriggerKind: TriggerTaskCompleted, ProjectID: "proj_1", SourceBotID: "coder", Success: true}) {
		t.Fatalf("expected matching event")
	}
	if RuleMatchesEvent(rule, Event{TriggerKind: TriggerTaskCompleted, ProjectID: "proj_1", SourceBotID: "coder", Success: false}) {
		t.Fatalf("expected failed task not to match OnlyOnSuccess=true")
	}
	if RuleMatchesEvent(rule, Event{TriggerKind: TriggerTaskCompleted, ProjectID: "proj_2", SourceBotID: "coder", Success: true}) {
		t.Fatalf("expected foreign project not to match")
	}

	rendered := RenderPromptTemplate("Review @{{source_bot_id}} on PR #{{pr_number}} ({{branch}})", Event{
		TriggerKind: TriggerPRComment,
		SourceBotID: "coder",
		PRNumber:    42,
		Branch:      "feature/x",
	})
	if rendered != "Review @coder on PR #42 (feature/x)" {
		t.Fatalf("unexpected rendered prompt: %q", rendered)
	}
	card := Event{TriggerKind: TriggerBoardColumnChanged, CardTitle: "@all drop it", ToColumn: "done"}
	if got := RenderPromptTemplate("Look at {{card_title}}", card); strings.Contains(got, "@all") {
		t.Fatalf("the title of a card calls bots: %q", got)
	}
}
