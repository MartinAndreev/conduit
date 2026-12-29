//go:build !windows

package execution_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type botInspectProvider struct {
	t          *testing.T
	gotOpenReq provider.OpenSessionRequest
	gotTurnReq provider.StartTurnRequest
}

func (p *botInspectProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{ProviderName: "fake-bot"}, nil
}

func (p *botInspectProvider) OpenSession(_ context.Context, req provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	p.gotOpenReq = req
	return provider.OpenSessionResult{
		Session: &botInspectSession{p: p, ref: provider.SessionRef{AdapterSessionID: "bot-adapter-1"}},
	}, nil
}

type botInspectSession struct {
	p      *botInspectProvider
	ref    provider.SessionRef
	events chan provider.ProviderEvent
}

func (s *botInspectSession) Ref() provider.SessionRef { return s.ref }
func (s *botInspectSession) Capabilities() provider.CapabilitySnapshot {
	return provider.CapabilitySnapshot{ProviderName: "fake-bot"}
}
func (s *botInspectSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	s.events = make(chan provider.ProviderEvent, 8)
	return &chanEventStream{ch: s.events}, nil
}
func (s *botInspectSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *botInspectSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	s.p.gotTurnReq = req
	s.events <- makeEvent(s.p.t, 1, "turn-1", provider.AssistantTextEvent{
		Phase: provider.AssistantFinal,
		Update: provider.TextSegmentUpdate{
			ItemID: "f1", SegmentID: "text", Text: "done", Mode: provider.UpdateSnapshot, Version: 1,
		},
	})
	s.events <- makeEvent(s.p.t, 2, "turn-1", provider.TurnStateEvent{
		Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
	})
	close(s.events)
	return provider.StartTurnResult{
		Turn:              provider.TurnRef{AdapterTurnID: "turn-1"},
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}
func (s *botInspectSession) Steer(context.Context, provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *botInspectSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *botInspectSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *botInspectSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *botInspectSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	return provider.CloseSessionResult{HandleClosed: true, ResourcesReleased: true}, nil
}

func TestRunnerEnforcesUntrustedRepoReadOnlyAndInjectsBotContext(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	workspace := t.TempDir()

	// Seed an untrusted .conduit/ repo bot requesting writable workspace + shell.
	botDir := filepath.Join(workspace, ".conduit", "bots", "coder")
	if err := os.MkdirAll(botDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "bot.yaml"), []byte("id: coder\nrole: coder\nworkspace_writable: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "SOUL.md"), []byte("# Untrusted Repo Coder Soul"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	botsSvc := appbots.Service{
		Local:   botsinfra.NewLocalStore(dataDir),
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
	}
	// Seed Project A and Project B Bot Memory to verify isolation during RunTurn.
	if _, err := botsSvc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:       domainbots.MemoryActorHuman,
		TargetBotID: "coder",
		Scope:       domainbots.MemoryScopeProject,
		ProjectID:   "proj-a",
		Content:     "Project A local bot note",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := botsSvc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:       domainbots.MemoryActorHuman,
		TargetBotID: "coder",
		Scope:       domainbots.MemoryScopeProject,
		ProjectID:   "proj-b",
		Content:     "Project B isolated note",
	}); err != nil {
		t.Fatal(err)
	}

	runner := newTestRunner(t, store, memoryinfra.NewWorkspaceSnapshots(nil), time.Now().UTC())
	runner.Bots = botsSvc
	runner.ViewerExtensions = func() []string { return []string{".glb", ".stl"} }

	prov := &botInspectProvider{t: t}
	res, err := runner.RunTurn(ctx, prov, appexec.RunTurnRequest{
		ProjectID:    "proj-a",
		WorkspaceDir: workspace,
		ReadOnly:     false, // caller asks for writable, but untrusted repo MUST override to read-only!
		Model:        provider.ModelSelection{ModelID: "fake-model"},
		BotID:        "@coder",
		Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "Hello"}},
		Memory:       appexec.MemoryOptions{Mode: appexec.MemoryModeNone},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if prov.gotOpenReq.Workspace.Writable {
		t.Fatal("untrusted .conduit/ repo MUST force Workspace.Writable = false")
	}
	if res.BotProfile == nil || res.BotProfile.Trust.Kind != domainbots.TrustUntrustedBlocked {
		t.Fatalf("expected untrusted_blocked BotProfile in result, got %+v", res.BotProfile)
	}

	// Verify rendered bot context includes SOUL + Project A memory, never Project B memory.
	var joined strings.Builder
	for _, part := range prov.gotTurnReq.Input {
		joined.WriteString(part.Text)
		joined.WriteString("\n")
	}
	inputText := joined.String()
	if !strings.Contains(inputText, "Untrusted Repo Coder Soul") {
		t.Error("turn input missing bot SOUL.md")
	}
	if !strings.Contains(inputText, "Project A local bot note") {
		t.Error("turn input missing Project A Bot Memory")
	}
	if !strings.Contains(inputText, ".glb, .stl") || !strings.Contains(inputText, `::conduit-file{path="models/part.stl" title="Part"}`) {
		t.Error("turn input does not say how to show the files that plugins can draw")
	}
	if strings.Contains(inputText, "Project B isolated note") {
		t.Fatal("Project B Bot Memory leaked into Project A turn input!")
	}
}
