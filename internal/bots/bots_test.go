package bots

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/render"
)

func TestLoadBuiltinCatalog(t *testing.T) {
	cat, err := LoadBuiltinCatalog()
	if err != nil {
		t.Fatalf("LoadBuiltinCatalog failed: %v", err)
	}

	wantBots := []BotID{"architect", "assistant", "coder", "reviewer", "tester"}
	gotBots := make([]BotID, len(cat.Bots))
	for i, b := range cat.Bots {
		gotBots[i] = b.ID
		if strings.TrimSpace(b.Soul) == "" {
			t.Errorf("builtin bot %q has empty SOUL.md", b.ID)
		}
		if !domainmcp.ValidRole(b.Role) {
			t.Errorf("builtin bot %q has invalid role %q", b.ID, b.Role)
		}
	}
	if !slices.Equal(gotBots, wantBots) {
		t.Fatalf("builtin bots = %v, want %v", gotBots, wantBots)
	}

	skillIDs := make(map[SkillID]Skill, len(cat.Skills))
	for _, s := range cat.Skills {
		skillIDs[s.ID] = s
	}
	if s, ok := skillIDs["architect-researcher"]; !ok || s.SlashCommand != "/architect-researcher" {
		t.Fatalf("builtin catalog missing or invalid architect-researcher skill: %+v", s)
	}
	for _, wantSkill := range []SkillID{
		"architect-researcher",
		"code-review",
		"create-plugin",
		"deep-design",
		"diagnose-bug",
		"explain",
		"grill-me",
		"plan",
		"pr-prep",
		"retro",
		"tdd",
		"test-verification",
		"to-spec",
		"to-tickets",
	} {
		if _, ok := skillIDs[wantSkill]; !ok {
			t.Errorf("builtin catalog missing expected skill %q", wantSkill)
		}
	}

	if len(cat.Groups) < 2 {
		t.Fatalf("expected at least 2 default groups, got %d", len(cat.Groups))
	}
}

func TestStrictYAMLRejectsAliasesDupKeysAndUnknownFields(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "unknown field",
			yaml: "id: coder\nrole: coder\nextra_evil: true\n",
		},
		{
			name: "duplicate key",
			yaml: "id: coder\nrole: coder\nrole: reviewer\n",
		},
		{
			name: "alias",
			yaml: "id: &a coder\nname: *a\nrole: coder\n",
		},
		{
			name: "forbidden pr.merge",
			yaml: "id: coder\nrole: coder\nextra_capabilities:\n  - pr.merge\n",
		},
		{
			name: "id mismatch",
			yaml: "id: reviewer\nrole: reviewer\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeBotProfile("coder", SourceRepo, []byte(tc.yaml)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestSkillMarkdownRoundTrip(t *testing.T) {
	orig := Skill{
		ID:           "custom-audit",
		Name:         "Custom Audit",
		Description:  "Audits API boundaries.",
		SlashCommand: "/custom-audit",
		Roles:        []domainmcp.Role{domainmcp.RoleReviewer},
		Tags:         []string{"audit"},
		Body:         "# Audit\n\nCheck every endpoint.",
		Source:       SourceUser,
	}
	raw, err := EncodeSkillMarkdown(orig)
	if err != nil {
		t.Fatalf("EncodeSkillMarkdown: %v", err)
	}
	decoded, err := DecodeSkillMarkdown("custom-audit", SourceUser, raw)
	if err != nil {
		t.Fatalf("DecodeSkillMarkdown: %v", err)
	}
	if decoded.Name != orig.Name || decoded.SlashCommand != orig.SlashCommand || decoded.Body != orig.Body {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", decoded, orig)
	}
}

func TestLocalMappingsRoundTripAndValidation(t *testing.T) {
	cfg := LocalMappingConfig{
		SchemaVersion: CurrentMappingSchemaVersion,
		Tiers: map[ModelTier]LocalMappingEntry{
			TierReasoning: {HarnessID: configuration.Claude, ModelID: "claude-opus-4-6"},
			TierBalanced:  {HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"},
			TierFast:      {HarnessID: configuration.OpenCode, ProviderID: "google", ModelID: "gemini-2.5-flash"},
		},
		Bots: map[BotID]LocalMappingEntry{
			"reviewer": {HarnessID: configuration.Claude, ModelID: "claude-sonnet-4-5"},
		},
		Projects: map[string]ProjectMappingOverrides{
			"proj-1": {
				Bots: map[BotID]LocalMappingEntry{
					"coder": {HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex", Variant: "high"},
				},
			},
		},
	}
	raw, err := EncodeLocalMappings(cfg)
	if err != nil {
		t.Fatalf("EncodeLocalMappings: %v", err)
	}
	got, err := DecodeLocalMappings(raw)
	if err != nil {
		t.Fatalf("DecodeLocalMappings: %v", err)
	}
	if got.Projects["proj-1"].Bots["coder"].Variant != "high" {
		t.Fatalf("unexpected decoded mappings: %+v", got)
	}

	// OpenCode without provider_id must fail.
	bad := LocalMappingConfig{
		SchemaVersion: CurrentMappingSchemaVersion,
		Tiers: map[ModelTier]LocalMappingEntry{
			TierFast: {HarnessID: configuration.OpenCode, ModelID: "gemini-2.5-flash"},
		},
	}
	if _, err := EncodeLocalMappings(bad); !errors.Is(err, ErrInvalidDefinition) {
		t.Fatalf("expected ErrInvalidDefinition for opencode without provider_id, got %v", err)
	}
}

func TestRenderBotContextEnforcesProjectIsolation(t *testing.T) {
	bot := EffectiveBotProfile{
		ID:     "coder",
		Handle: "@coder",
		Name:   "Coder",
		Role:   domainmcp.RoleCoder,
		Soul:   "# Coder Soul",
	}
	// Cross-project Bot Memory must be rejected at render time.
	_, err := RenderBotContext(RenderContextRequest{
		Bot:       bot,
		ProjectID: "proj-a",
		ProjectMemory: &BotMemoryDocument{
			BotID:     "coder",
			Scope:     MemoryScopeProject,
			ProjectID: "proj-b",
			Content:   "Secret from project B",
		},
	})
	if !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied for cross-project memory, got %v", err)
	}

	rendered, err := RenderBotContext(RenderContextRequest{
		Bot:       bot,
		ProjectID: "proj-a",
		GlobalMemory: &BotMemoryDocument{
			BotID:   "coder",
			Scope:   MemoryScopeGlobal,
			Content: "Global preference: concise answers",
		},
		ProjectMemory: &BotMemoryDocument{
			BotID:     "coder",
			Scope:     MemoryScopeProject,
			ProjectID: "proj-a",
			Content:   "Project A uses ./scripts/go.sh",
		},
		ActiveSkills: []Skill{
			{ID: "plan", Name: "Plan", SlashCommand: "/plan", Body: "Always plan first."},
			{ID: "review", Name: "Review", SlashCommand: "/review", Body: "Read the diff."},
		},
		RequestedSkills: []SkillID{"review"},
		Marker:          render.Marker("deadbeef"),
	})
	if err != nil {
		t.Fatalf("RenderBotContext failed: %v", err)
	}
	if !rendered.HasGlobalMemory || !rendered.HasProjectMem || rendered.EstimatedTokens <= 0 {
		t.Fatalf("unexpected rendered metadata: %+v", rendered)
	}
	for _, needle := range []string{
		"<<<CONDUIT_BOT_CONTEXT:deadbeef>>>",
		"## Soul, Memory & Skills Policy",
		"SOUL.md (`conduit_update_soul`)",
		"Global Bot Memory",
		"Project Bot Memory",
		"expected_version",
		"Never store",
		"Skill: Plan (/plan) [shared]",
		"Skill: Review (/review) [shared, requested now]",
		"# Coder Soul",
		"Global preference: concise answers",
		"Project A uses ./scripts/go.sh",
		"Always plan first.",
		"<<<END_CONDUIT_BOT_CONTEXT:deadbeef>>>",
	} {
		if !strings.Contains(rendered.Text, needle) {
			t.Errorf("rendered context missing %q", needle)
		}
	}
}
