package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestMCPBotMemorySoulAndSkillTools(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	botsSvc := appbots.Service{
		Local:   botsinfra.NewLocalStore(dataDir),
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
		Now:     func() time.Time { return time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC) },
	}

	reg := tools.NewRegistry(tools.Ports{
		BotMemory:   botsSvc,
		BotProfiles: botsSvc,
		Redactor:    redaction.Policy{},
	})

	projALease := mcp.SessionLease{
		ID: "lease-a",
		SessionIdentity: mcp.SessionIdentity{
			BotID:     "@coder",
			Role:      mcp.RoleCoder,
			ScopeKind: mcp.ScopeProjectThread,
			ProjectID: "proj-a",
			ThreadID:  "thread-1",
		},
	}
	projBLease := mcp.SessionLease{
		ID: "lease-b",
		SessionIdentity: mcp.SessionIdentity{
			BotID:     "@coder",
			Role:      mcp.RoleCoder,
			ScopeKind: mcp.ScopeProjectThread,
			ProjectID: "proj-b",
			ThreadID:  "thread-2",
		},
	}
	globalHomeLease := mcp.SessionLease{
		ID: "lease-home",
		SessionIdentity: mcp.SessionIdentity{
			BotID:     "@coder",
			Role:      mcp.RoleCoder,
			ScopeKind: mcp.ScopeGlobalHome,
		},
	}

	updateEntry, ok := reg.Lookup(mcp.ToolUpdateBotMemory)
	if !ok {
		t.Fatal("conduit_update_bot_memory not registered")
	}
	readEntry, ok := reg.Lookup(mcp.ToolReadBotMemory)
	if !ok {
		t.Fatal("conduit_read_bot_memory not registered")
	}

	// 1. Update project memory in Project A (with a secret that must be redacted).
	secret := "ghp_1234567890abcdefghijklmnopqrstuvwxyz1234"
	resA, err := updateEntry.Execute(ctx, reg.Ports(), projALease, json.RawMessage(`{"scope":"project","content":"Proj A memory `+secret+`","summary":"note"}`))
	if err != nil {
		t.Fatalf("update proj-a memory: %v", err)
	}
	resMap := resA.(map[string]any)
	if resMap["redacted"] != true || resMap["version"] != int64(1) {
		t.Fatalf("unexpected update result: %+v", resMap)
	}

	// 2. Update global memory from Project A thread (Decision #4A).
	if _, err := updateEntry.Execute(ctx, reg.Ports(), projALease, json.RawMessage(`{"scope":"global","content":"User prefers concise replies"}`)); err != nil {
		t.Fatalf("update global memory from project thread: %v", err)
	}

	// 3. Reading Project B memory must NOT see Project A's memory.
	readB, err := readEntry.Execute(ctx, reg.Ports(), projBLease, json.RawMessage(`{"scope":"project"}`))
	if err != nil {
		t.Fatalf("read proj-b memory: %v", err)
	}
	if readB.(map[string]any)["content"].(string) != "" {
		t.Fatalf("Project A memory leaked into Project B read: %+v", readB)
	}

	// Reading Project A memory returns redacted content (no raw secret).
	readA, err := readEntry.Execute(ctx, reg.Ports(), projALease, json.RawMessage(`{"scope":"project"}`))
	if err != nil {
		t.Fatalf("read proj-a memory: %v", err)
	}
	contentA := readA.(map[string]any)["content"].(string)
	if strings.Contains(contentA, secret) || !strings.Contains(contentA, "Proj A memory") {
		t.Fatalf("unexpected proj-a content: %q", contentA)
	}

	// Global Home lease cannot read/write project Bot Memory.
	if _, err := updateEntry.Execute(ctx, reg.Ports(), globalHomeLease, json.RawMessage(`{"scope":"project","content":"illegal"}`)); !errors.Is(err, mcp.ErrCrossProjectDenied) {
		t.Fatalf("expected ErrCrossProjectDenied for global home writing project memory, got %v", err)
	}

	// 4. Both Global Home Chat and Project Threads can update SOUL.md (bot-self scope).
	soulEntry, ok := reg.Lookup(mcp.ToolUpdateSoul)
	if !ok {
		t.Fatal("conduit_update_soul not registered")
	}
	if soulEntry.Spec.Scope != mcp.ToolScopeBotSelf {
		t.Fatalf("conduit_update_soul scope = %q, want %q", soulEntry.Spec.Scope, mcp.ToolScopeBotSelf)
	}
	if _, err := soulEntry.Execute(ctx, reg.Ports(), globalHomeLease, json.RawMessage(`{"content":"# Custom Coder Soul\nBe crisp."}`)); err != nil {
		t.Fatalf("conduit_update_soul (global home): %v", err)
	}
	if _, err := soulEntry.Execute(ctx, reg.Ports(), projALease, json.RawMessage(`{"content":"# Custom Coder Soul\nBe crisp.\n- Never push before user asks."}`)); err != nil {
		t.Fatalf("conduit_update_soul (project thread): %v", err)
	}
	bot, err := botsSvc.GetBot(ctx, "coder", appbots.ProjectRef{})
	if err != nil || !strings.Contains(bot.Soul, "Never push before user asks.") {
		t.Fatalf("updated SOUL.md not loaded: bot=%+v err=%v", bot, err)
	}

	skillEntry, ok := reg.Lookup(mcp.ToolUpdateSkill)
	if !ok {
		t.Fatal("conduit_update_skill not registered")
	}
	// Missing scope must fail closed so bots cannot silently overwrite global skills.
	if _, err := skillEntry.Execute(ctx, reg.Ports(), globalHomeLease, json.RawMessage(`{"id":"fast-check","name":"Fast Check","description":"Quick sanity check","body":"Run go vet."}`)); err == nil {
		t.Fatal("expected conduit_update_skill without scope to fail")
	}

	// Global scope writes to shared ~/.conduit/skills/.
	if _, err := skillEntry.Execute(ctx, reg.Ports(), globalHomeLease, json.RawMessage(`{"scope":"global","id":"fast-check","name":"Fast Check","description":"Quick sanity check","body":"Run go vet."}`)); err != nil {
		t.Fatalf("conduit_update_skill(global): %v", err)
	}
	skills, err := botsSvc.ListSkills(ctx, appbots.ProjectRef{})
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	foundSkill := false
	for _, sk := range skills {
		if sk.ID == domainbots.SkillID("fast-check") {
			foundSkill = true
		}
	}
	if !foundSkill {
		t.Fatal("newly written global user skill fast-check not found in ListSkills")
	}

	// Bot scope writes a private copy under ~/.conduit/bots/coder/skills/ that
	// overrides the skill ONLY for @coder and does NOT leak to @reviewer or ListSkills.
	botSkillRes, err := skillEntry.Execute(ctx, reg.Ports(), globalHomeLease, json.RawMessage(`{"scope":"bot","id":"code-review","name":"Coder Review","description":"Coder private review checklist","body":"Coder-only checklist."}`))
	if err != nil {
		t.Fatalf("conduit_update_skill(bot): %v", err)
	}
	if botSkillRes.(map[string]any)["scope"] != domainbots.SkillScopeBot {
		t.Fatalf("expected scope=bot, got %+v", botSkillRes)
	}
	coderCtx, _, err := botsSvc.ComposeBotContext(ctx, appbots.ComposeContextRequest{BotID: "coder"})
	if err != nil {
		t.Fatalf("ComposeBotContext(coder): %v", err)
	}
	if !strings.Contains(coderCtx.Text, "Coder-only checklist.") || !strings.Contains(coderCtx.Text, "[bot-private]") {
		t.Fatalf("expected coder context to include private skill override, got:\n%s", coderCtx.Text)
	}
	reviewerCtx, _, err := botsSvc.ComposeBotContext(ctx, appbots.ComposeContextRequest{BotID: "reviewer"})
	if err != nil {
		t.Fatalf("ComposeBotContext(reviewer): %v", err)
	}
	if strings.Contains(reviewerCtx.Text, "Coder-only checklist.") {
		t.Fatalf("coder private skill leaked into reviewer context:\n%s", reviewerCtx.Text)
	}
}
