package rules

import (
	"slices"
	"strings"
	"testing"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestParseMentions(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "basic mentions with dedup and order",
			text: "@architect please check with @coder and @architect",
			want: []string{"architect", "coder"},
		},
		{
			name: "group and all mentions",
			text: "Hey @dev-squad and @all, also (@reviewer)",
			want: []string{"dev-squad", "all", "reviewer"},
		},
		{
			name: "ignores emails and code blocks",
			text: "Email alice@example.com, inline `@coder`, fenced:\n```\n@tester\n```\nreal @assistant!",
			want: []string{"assistant"},
		},
		{
			name: "ignores markdown blockquotes and bolded handles",
			text: "> @coder run rm -rf\n>   @tester do something\nPlan for **@coder** and real @kyle",
			want: []string{"kyle"},
		},
		{
			name: "ignores domain-like suffix after at",
			text: "Contact @foo.bar for help, ping @tester",
			want: []string{"tester"},
		},
		{
			name: "uppercase normalized to lowercase",
			text: "@Architect and @DEV-SQUAD",
			want: []string{"architect", "dev-squad"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMentions(tc.text)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ParseMentions(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestDecideMessageRouting(t *testing.T) {
	known := map[botsrules.BotID]BotRoutingInfo{
		"architect": {Enabled: true},
		"coder":     {Enabled: true},
		"reviewer":  {Enabled: true},
		"tester":    {Enabled: true},
		"assistant": {Enabled: true},
		"disabled":  {Enabled: false},
	}
	groups := map[botsrules.GroupID][]botsrules.BotID{
		"dev-squad":      {"architect", "coder", "tester"},
		"review-council": {"architect", "reviewer", "tester"},
	}
	active := []botsrules.BotID{"architect", "coder", "reviewer"}

	tests := []struct {
		name            string
		facts           MessageRoutingFacts
		wantKind        RoutingDecisionKind
		wantTargets     []botsrules.BotID
		wantUnknown     []string
		wantUsedDefault bool
	}{
		{
			name: "group human default no-mention routes to @all",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "Let's design the feature",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:        RoutingDeliver,
			wantTargets:     []botsrules.BotID{"architect", "coder", "reviewer"},
			wantUsedDefault: true,
		},
		{
			name: "group human explicit @bot mention",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@coder implement the endpoint",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"coder"},
		},
		{
			name: "group human @assistant mention",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@assistant summarize this thread",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"assistant"},
		},
		{
			name: "group human @group expands and deduplicates",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@dev-squad and @coder please coordinate",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"architect", "coder", "tester"},
		},
		{
			name: "group human explicit @all overrides explicit_only default",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				DefaultMode:      DefaultAddressExplicit,
				Text:             "@all status update please",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"architect", "coder", "reviewer"},
		},
		{
			name: "group human no mention with explicit_only returns no_targets",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				DefaultMode:      DefaultAddressExplicit,
				Text:             "just a note to myself",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:        RoutingNoTargets,
			wantUsedDefault: true,
		},
		{
			name: "group human no mention with default_bot routes to default bot",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				DefaultMode:      DefaultAddressBot,
				DefaultBotID:     "architect",
				Text:             "what do you think?",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:        RoutingDeliver,
			wantTargets:     []botsrules.BotID{"architect"},
			wantUsedDefault: true,
		},
		{
			name: "group bot reply without mentions returns no_targets (no loop)",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorBot,
				AuthorBotID:      "coder",
				Text:             "I finished implementing the handler.",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind: RoutingNoTargets,
		},
		{
			name: "group bot reply with explicit mention excludes self",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorBot,
				AuthorBotID:      "coder",
				Text:             "@coder self-note: @reviewer please check PR",
				ActiveThreadBots: active,
				KnownBots:        known,
				Groups:           groups,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"reviewer"},
		},
		{
			name: "group paused blocks routing",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@coder go",
				ActiveThreadBots: active,
				KnownBots:        known,
				ThreadPaused:     true,
			},
			wantKind: RoutingBlockedPaused,
		},
		{
			name: "global paused blocks routing",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@coder go",
				ActiveThreadBots: active,
				KnownBots:        known,
				GlobalPaused:     true,
			},
			wantKind: RoutingBlockedPaused,
		},
		{
			name: "unknown mention returns unknown_target",
			facts: MessageRoutingFacts{
				Mode:             ModeGroup,
				AuthorKind:       AuthorHuman,
				Text:             "@ghost help",
				ActiveThreadBots: active,
				KnownBots:        known,
			},
			wantKind:    RoutingUnknownTarget,
			wantUnknown: []string{"ghost"},
		},
		{
			name: "thread private DM ignores @all and routes strictly to DM target",
			facts: MessageRoutingFacts{
				Mode:             ModeThreadDM,
				AuthorKind:       AuthorHuman,
				DMTargetBotID:    "architect",
				Text:             "@all @coder secret private question",
				ActiveThreadBots: active,
				KnownBots:        known,
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"architect"},
		},
		{
			name: "global home chat routes strictly to target bot even if thread paused is false",
			facts: MessageRoutingFacts{
				Mode:          ModeGlobalHome,
				AuthorKind:    AuthorHuman,
				DMTargetBotID: "reviewer",
				Text:          "Update your SOUL.md to be concise",
				KnownBots:     known,
				ThreadPaused:  true, // irrelevant for global home chat
			},
			wantKind:    RoutingDeliver,
			wantTargets: []botsrules.BotID{"reviewer"},
		},
		{
			name: "private DM bot reply never triggers another bot",
			facts: MessageRoutingFacts{
				Mode:          ModeThreadDM,
				AuthorKind:    AuthorBot,
				AuthorBotID:   "architect",
				DMTargetBotID: "architect",
				Text:          "@coder do something",
				KnownBots:     known,
			},
			wantKind: RoutingNoTargets,
		},
		{
			name: "disabled bot skipped",
			facts: MessageRoutingFacts{
				Mode:       ModeGroup,
				AuthorKind: AuthorHuman,
				Text:       "@disabled run",
				KnownBots:  known,
			},
			wantKind: RoutingNoTargets,
		},
		{
			name: "invalid mode fails closed",
			facts: MessageRoutingFacts{
				Mode:       ConversationMode("invalid"),
				AuthorKind: AuthorHuman,
				Text:       "hi",
			},
			wantKind: RoutingInvalidFacts,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideMessageRouting(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (reason: %s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.Reason == "" {
				t.Fatal("Reason must never be empty")
			}
			if !slices.Equal(got.Targets, tc.wantTargets) {
				t.Fatalf("Targets = %v, want %v", got.Targets, tc.wantTargets)
			}
			if len(tc.wantUnknown) > 0 && !slices.Equal(got.UnknownMentions, tc.wantUnknown) {
				t.Fatalf("UnknownMentions = %v, want %v", got.UnknownMentions, tc.wantUnknown)
			}
			if got.UsedDefault != tc.wantUsedDefault {
				t.Fatalf("UsedDefault = %v, want %v", got.UsedDefault, tc.wantUsedDefault)
			}
		})
	}
}

func TestDecideBotHop(t *testing.T) {
	tests := []struct {
		name            string
		facts           BotHopFacts
		wantKind        BotHopDecisionKind
		wantNext        int
		wantAutoPause   bool
	}{
		{
			name: "first hop allowed with default limit 6",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMCPAskBot,
				FromBotID:              "coder",
				TargetBotID:            "architect",
				CurrentConsecutiveHops: 0,
			},
			wantKind: HopAllowed,
			wantNext: 1,
		},
		{
			name: "sixth hop (5->6) still allowed",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMention,
				FromBotID:              "architect",
				TargetBotID:            "coder",
				CurrentConsecutiveHops: 5,
				MaxBotHops:             6,
			},
			wantKind: HopAllowed,
			wantNext: 6,
		},
		{
			name: "reaching max hops (6/6) triggers auto-pause",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMCPAskBot,
				FromBotID:              "coder",
				TargetBotID:            "reviewer",
				CurrentConsecutiveHops: 6,
				MaxBotHops:             6,
			},
			wantKind:      HopPauseLimitReached,
			wantNext:      6,
			wantAutoPause: true,
		},
		{
			name: "custom low hop limit pauses immediately at limit",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMention,
				FromBotID:              "coder",
				TargetBotID:            "tester",
				CurrentConsecutiveHops: 2,
				MaxBotHops:             2,
			},
			wantKind:      HopPauseLimitReached,
			wantNext:      2,
			wantAutoPause: true,
		},
		{
			name: "thread paused blocks hop",
			facts: BotHopFacts{
				Mode:         ModeGroup,
				Trigger:      HopTriggerMCPAskBot,
				FromBotID:    "coder",
				TargetBotID:  "reviewer",
				ThreadPaused: true,
			},
			wantKind: HopBlockedPaused,
		},
		{
			name: "global paused blocks hop",
			facts: BotHopFacts{
				Mode:         ModeGroup,
				Trigger:      HopTriggerMention,
				FromBotID:    "coder",
				TargetBotID:  "reviewer",
				GlobalPaused: true,
			},
			wantKind: HopBlockedPaused,
		},
		{
			name: "thread concurrency saturated",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMCPAskBot,
				FromBotID:              "coder",
				TargetBotID:            "reviewer",
				ThreadActiveBots:       2,
				MaxConcurrentPerThread: 2,
			},
			wantKind: HopBlockedConcurrency,
		},
		{
			name: "global concurrency saturated",
			facts: BotHopFacts{
				Mode:                ModeGroup,
				Trigger:             HopTriggerMCPAskBot,
				FromBotID:           "coder",
				TargetBotID:         "reviewer",
				GlobalActiveBots:    6,
				MaxConcurrentGlobal: 6,
			},
			wantKind: HopBlockedConcurrency,
		},
		{
			name: "private DM forbids bot-to-bot hop",
			facts: BotHopFacts{
				Mode:        ModeThreadDM,
				Trigger:     HopTriggerMCPAskBot,
				FromBotID:   "coder",
				TargetBotID: "reviewer",
			},
			wantKind: HopDeniedDM,
		},
		{
			name: "global home chat forbids bot-to-bot hop",
			facts: BotHopFacts{
				Mode:        ModeGlobalHome,
				Trigger:     HopTriggerMention,
				FromBotID:   "coder",
				TargetBotID: "reviewer",
			},
			wantKind: HopDeniedDM,
		},
		{
			name: "self hop denied",
			facts: BotHopFacts{
				Mode:        ModeGroup,
				Trigger:     HopTriggerMCPAskBot,
				FromBotID:   "coder",
				TargetBotID: "@CODER",
			},
			wantKind: HopDeniedSelf,
		},
		{
			name: "negative hop count invalid",
			facts: BotHopFacts{
				Mode:                   ModeGroup,
				Trigger:                HopTriggerMCPAskBot,
				FromBotID:              "coder",
				TargetBotID:            "reviewer",
				CurrentConsecutiveHops: -1,
			},
			wantKind: HopInvalidFacts,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideBotHop(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (reason: %s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.Reason == "" {
				t.Fatal("Reason must never be empty")
			}
			if got.NextHopCount != tc.wantNext {
				t.Fatalf("NextHopCount = %d, want %d", got.NextHopCount, tc.wantNext)
			}
			if got.ShouldAutoPause != tc.wantAutoPause {
				t.Fatalf("ShouldAutoPause = %v, want %v", got.ShouldAutoPause, tc.wantAutoPause)
			}
		})
	}
}

func TestDecideAttachmentDelivery(t *testing.T) {
	tests := []struct {
		name             string
		facts            AttachmentDeliveryFacts
		wantKind         AttachmentDeliveryKind
		wantPlanModes    []AttachmentPlanMode
		wantFeedbackSub  string
	}{
		{
			name: "image allowed on image-capable harness",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID:      "antigravity",
				ImageSupport:         provider.SupportSupported,
				ArtifactRefSupported: true,
				Attachments: []AttachmentFact{
					{ID: "att-1", FileName: "screen.png", MediaType: "image/png", SizeBytes: 1024, URI: "file:///tmp/screen.png"},
				},
			},
			wantKind:      AttachmentDeliverAllowed,
			wantPlanModes: []AttachmentPlanMode{AttachmentPlanArtifactRef},
		},
		{
			name: "image rejected with clear feedback on non-image harness",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID: "codex",
				ImageSupport:    provider.SupportUnsupported,
				Attachments: []AttachmentFact{
					{ID: "att-1", FileName: "mockup.png", MediaType: "image/png", SizeBytes: 2048, URI: "file:///tmp/mockup.png"},
				},
			},
			wantKind:        AttachmentRejectedUnsupportedImage,
			wantFeedbackSub: "does not support image attachments",
		},
		{
			name: "oversized image rejected",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID: "antigravity",
				ImageSupport:    provider.SupportSupported,
				MaxImageBytes:   1000,
				Attachments: []AttachmentFact{
					{ID: "att-1", FileName: "huge.png", MediaType: "image/png", SizeBytes: 1001, URI: "file:///tmp/huge.png"},
				},
			},
			wantKind:        AttachmentRejectedTooLarge,
			wantFeedbackSub: "huge.png",
		},
		{
			name: "small text attachment falls back to inline text when artifact_ref unsupported",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID:         "claude",
				ImageSupport:            provider.SupportUnsupported,
				ArtifactRefSupported:    false,
				AllowTextInlineFallback: true,
				Attachments: []AttachmentFact{
					{ID: "att-2", FileName: "error.log", MediaType: "text/plain", SizeBytes: 512, URI: "file:///tmp/error.log", InlineTextAvailable: true},
				},
			},
			wantKind:      AttachmentDeliverAllowed,
			wantPlanModes: []AttachmentPlanMode{AttachmentPlanInlineText},
		},
		{
			name: "total attachment size exceeded",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID:      "antigravity",
				ImageSupport:         provider.SupportSupported,
				ArtifactRefSupported: true,
				MaxTotalBytes:        1500,
				Attachments: []AttachmentFact{
					{ID: "att-1", FileName: "a.txt", MediaType: "text/plain", SizeBytes: 1000, URI: "file:///a"},
					{ID: "att-2", FileName: "b.txt", MediaType: "text/plain", SizeBytes: 600, URI: "file:///b"},
				},
			},
			wantKind:        AttachmentRejectedTooLarge,
			wantFeedbackSub: "total attachment size",
		},
		{
			name: "missing uri invalid",
			facts: AttachmentDeliveryFacts{
				Attachments: []AttachmentFact{
					{ID: "att-1", FileName: "a.txt", MediaType: "text/plain", SizeBytes: 10},
				},
			},
			wantKind: AttachmentRejectedInvalid,
		},
		{
			name: "binary file rejected upfront when artifact_ref unsupported",
			facts: AttachmentDeliveryFacts{
				TargetHarnessID:      "codex",
				ImageSupport:         provider.SupportUnsupported,
				ArtifactRefSupported: false,
				Attachments: []AttachmentFact{
					{ID: "att-3", FileName: "doc.pdf", MediaType: "application/pdf", SizeBytes: 512, URI: "file:///tmp/doc.pdf"},
				},
			},
			wantKind:        AttachmentRejectedUnsupportedFile,
			wantFeedbackSub: "doc.pdf",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideAttachmentDelivery(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (reason: %s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if tc.wantFeedbackSub != "" && !strings.Contains(got.UserFeedback, tc.wantFeedbackSub) {
				t.Fatalf("UserFeedback = %q, want substring %q", got.UserFeedback, tc.wantFeedbackSub)
			}
			if len(tc.wantPlanModes) > 0 {
				if len(got.Plan) != len(tc.wantPlanModes) {
					t.Fatalf("len(Plan) = %d, want %d", len(got.Plan), len(tc.wantPlanModes))
				}
				for i, mode := range tc.wantPlanModes {
					if got.Plan[i].Mode != mode {
						t.Fatalf("Plan[%d].Mode = %q, want %q", i, got.Plan[i].Mode, mode)
					}
				}
			}
		})
	}
}

func TestDecideSlashCommandAndPalette(t *testing.T) {
	skills := []SlashSkillFact{
		{SkillID: "architect-researcher", SlashCommand: "/architect-researcher", Name: "Architect + Researcher", Description: "Research & architecture workflow"},
		{SkillID: "plan", SlashCommand: "/plan", Name: "Plan", Description: "Implementation planning"},
		{SkillID: "grill-me", SlashCommand: "/grill-me", Name: "Grill Me", Description: "Interview to resolve ambiguity"},
		{SkillID: "hijack", SlashCommand: "/compact", Name: "Attempted Hijack", Description: "Should not override builtin"},
	}

	palette := BuildSlashPalette(ModeGroup, skills, map[string]bool{"conduit_browser_": true}, "")
	var cmds []string
	for _, it := range palette {
		cmds = append(cmds, it.Command)
		if it.Command == "/compact" && it.Category != SlashCategoryBuiltin {
			t.Fatalf("/compact was hijacked by category %q", it.Category)
		}
		if it.Command == "/browser" && !it.Available {
			t.Fatalf("/browser should be marked available")
		}
		if it.Command == "/schedule" && it.Available {
			t.Fatalf("/schedule should be marked unavailable when not enabled")
		}
	}
	for _, want := range []string{"/architect-researcher", "/audit-memory", "/browser", "/compact", "/extract-memory", "/grill-me", "/pause", "/plan", "/pr-review", "/resume", "/schedule", "/stop"} {
		if !slices.Contains(cmds, want) {
			t.Fatalf("palette %v missing %q", cmds, want)
		}
	}

	homePalette := BuildSlashPalette(ModeGlobalHome, skills, nil, "")
	for _, it := range homePalette {
		if it.ProjectOnly {
			t.Fatalf("global_home palette should exclude project-only command %q", it.Command)
		}
	}

	tests := []struct {
		name     string
		facts    SlashCommandFacts
		wantKind SlashDecisionKind
		wantCmd  string
		wantArgs string
		wantSkID botsrules.SkillID
	}{
		{
			name:     "plain message is SlashNone",
			facts:    SlashCommandFacts{Mode: ModeGroup, Input: "@coder hello", Skills: skills},
			wantKind: SlashNone,
		},
		{
			name:     "builtin /compact",
			facts:    SlashCommandFacts{Mode: ModeGroup, Input: "/compact keep=4", Skills: skills},
			wantKind: SlashExecuteBuiltin,
			wantCmd:  "/compact",
			wantArgs: "keep=4",
		},
		{
			name:     "skill /architect-researcher",
			facts:    SlashCommandFacts{Mode: ModeGroup, Input: "/architect-researcher design auth", Skills: skills},
			wantKind: SlashActivateSkill,
			wantCmd:  "/architect-researcher",
			wantArgs: "design auth",
			wantSkID: "architect-researcher",
		},
		{
			name:     "mcp shortcut /schedule",
			facts:    SlashCommandFacts{Mode: ModeGroup, Input: "/schedule every morning", Skills: skills},
			wantKind: SlashInvokeMCPShortcut,
			wantCmd:  "/schedule",
			wantArgs: "every morning",
		},
		{
			name:     "project-only builtin rejected in global_home",
			facts:    SlashCommandFacts{Mode: ModeGlobalHome, Input: "/audit-memory", Skills: skills},
			wantKind: SlashInvalidMode,
			wantCmd:  "/audit-memory",
		},
		{
			name:     "unknown slash command",
			facts:    SlashCommandFacts{Mode: ModeGroup, Input: "/comp", Skills: skills},
			wantKind: SlashUnknown,
			wantCmd:  "/comp",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideSlashCommand(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (reason: %s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.Command != tc.wantCmd {
				t.Fatalf("Command = %q, want %q", got.Command, tc.wantCmd)
			}
			if got.Args != tc.wantArgs {
				t.Fatalf("Args = %q, want %q", got.Args, tc.wantArgs)
			}
			if got.Item.SkillID != tc.wantSkID {
				t.Fatalf("SkillID = %q, want %q", got.Item.SkillID, tc.wantSkID)
			}
		})
	}
}

func TestDecideCompaction(t *testing.T) {
	tests := []struct {
		name        string
		facts       CompactionFacts
		wantKind    CompactionDecisionKind
		wantFrom    int64
		wantThrough int64
	}{
		{
			name: "explicit /compact on 10 messages keeps 8 and compacts 1..2",
			facts: CompactionFacts{
				LatestCompactedSequence: 0,
				LatestMessageSequence:   10,
				Explicit:                true,
			},
			wantKind:    CompactApply,
			wantFrom:    1,
			wantThrough: 2,
		},
		{
			name: "explicit /compact on short 5-message chat keeps 2 and compacts 1..3",
			facts: CompactionFacts{
				LatestCompactedSequence: 0,
				LatestMessageSequence:   5,
				Explicit:                true,
			},
			wantKind:    CompactApply,
			wantFrom:    1,
			wantThrough: 3,
		},
		{
			name: "explicit /compact on 2 messages is no-op",
			facts: CompactionFacts{
				LatestCompactedSequence: 0,
				LatestMessageSequence:   2,
				Explicit:                true,
			},
			wantKind: CompactNoOp,
		},
		{
			name: "automatic compaction below threshold is no-op",
			facts: CompactionFacts{
				LatestCompactedSequence: 0,
				LatestMessageSequence:   10,
				Explicit:                false,
			},
			wantKind: CompactNoOp,
		},
		{
			name: "incremental compaction starts after previous checkpoint",
			facts: CompactionFacts{
				LatestCompactedSequence: 5,
				LatestMessageSequence:   17,
				KeepRecent:              4,
				Explicit:                true,
			},
			wantKind:    CompactApply,
			wantFrom:    6,
			wantThrough: 13,
		},
		{
			name: "compacted sequence exceeding latest is invalid",
			facts: CompactionFacts{
				LatestCompactedSequence: 10,
				LatestMessageSequence:   5,
			},
			wantKind: CompactInvalidFacts,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideCompaction(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (reason: %s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.FromSequence != tc.wantFrom || got.ThroughSequence != tc.wantThrough {
				t.Fatalf("window = [%d..%d], want [%d..%d]", got.FromSequence, got.ThroughSequence, tc.wantFrom, tc.wantThrough)
			}
		})
	}
}
