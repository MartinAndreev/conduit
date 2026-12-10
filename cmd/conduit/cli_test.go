package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type cliFakeProvider struct {
	reply    string
	closeErr error
	calls    int
}

func (p *cliFakeProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{ProviderName: "fake"}, nil
}

func (p *cliFakeProvider) OpenSession(context.Context, provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	p.calls++
	return provider.OpenSessionResult{Session: &cliFakeSession{reply: p.reply, closeErr: p.closeErr}}, nil
}

type cliFakeSession struct {
	reply    string
	closeErr error
}

func (s *cliFakeSession) Ref() provider.SessionRef {
	return provider.SessionRef{AdapterSessionID: "cli-adapter-1"}
}
func (s *cliFakeSession) Capabilities() provider.CapabilitySnapshot {
	return provider.CapabilitySnapshot{ProviderName: "fake", AdapterVersion: "fake/1", HarnessVersion: "1.0.0"}
}
func (s *cliFakeSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	ev1, _ := provider.NewProviderEvent(provider.EventEnvelope{
		EventID: "e1", Session: s.Ref(), Turn: provider.Some(provider.TurnRef{AdapterTurnID: "turn-1"}), AdapterSeq: 1, ObservedAt: time.Now().UTC(),
	}, provider.AssistantTextEvent{
		Phase:  provider.AssistantFinal,
		Update: provider.TextSegmentUpdate{ItemID: "i1", SegmentID: "text", Text: s.reply, Mode: provider.UpdateSnapshot, Version: 1},
	})
	ev2, _ := provider.NewProviderEvent(provider.EventEnvelope{
		EventID: "e2", Session: s.Ref(), Turn: provider.Some(provider.TurnRef{AdapterTurnID: "turn-1"}), AdapterSeq: 2, ObservedAt: time.Now().UTC(),
	}, provider.TurnStateEvent{
		Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
	})
	return &cliFakeStream{events: []provider.ProviderEvent{ev1, ev2}}, nil
}
func (s *cliFakeSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *cliFakeSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	return provider.StartTurnResult{
		Turn:              provider.TurnRef{AdapterTurnID: "turn-1"},
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}
func (s *cliFakeSession) Steer(context.Context, provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *cliFakeSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *cliFakeSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *cliFakeSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *cliFakeSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	if s.closeErr != nil {
		return provider.CloseSessionResult{HandleClosed: true, ExecutionState: provider.ExecutionUnknown}, s.closeErr
	}
	return provider.CloseSessionResult{HandleClosed: true, ExecutionState: provider.ExecutionNone, ResourcesReleased: true}, nil
}

type cliFakeStream struct {
	events []provider.ProviderEvent
	idx    int
}

func (s *cliFakeStream) Receive(context.Context) (provider.ProviderEvent, error) {
	if s.idx >= len(s.events) {
		return provider.ProviderEvent{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}
func (s *cliFakeStream) Close() error { return nil }

func initTempGitDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	return dir
}

func TestCLIValidationAndUnknownCommandExitCodes(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := cliDeps{
		stdout:  &stdout,
		stderr:  &stderr,
		homeDir: func() (string, error) { return t.TempDir(), nil },
		resolveProvider: func(configuration.HarnessID, configuration.Config, registry.Options) (provider.Provider, error) {
			t.Fatal("provider must not be resolved when flags are missing")
			return nil, nil
		},
	}

	if code := deps.dispatch(context.Background(), []string{"bogus"}); code != 2 || !strings.Contains(stderr.String(), "unsupported command") {
		t.Fatalf("bogus command: code=%d stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := deps.dispatch(context.Background(), []string{"run", "--prompt", "hi"}); code != 2 {
		t.Fatalf("run without harness/model: code=%d stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := deps.dispatch(context.Background(), []string{"run", "--harness", "codex", "--model", "m", "--prompt", "hi", "extra"}); code != 2 {
		t.Fatalf("run with extra positional arg: code=%d stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := deps.dispatch(context.Background(), []string{"memory", "audit", "--harness", "codex"}); code != 2 {
		t.Fatalf("audit without model: code=%d stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	realDeps := defaultCLI()
	realDeps.stdout, realDeps.stderr = &stdout, &stderr
	realDeps.homeDir = func() (string, error) { return t.TempDir(), nil }
	if code := realDeps.dispatch(context.Background(), []string{
		"memory", "audit", "--harness", "claude", "--model", "sonnet", "--workspace", t.TempDir(),
	}); code != 2 || !strings.Contains(stderr.String(), "read-only") {
		t.Fatalf("audit with non-read-only harness: code=%d stderr=%q", code, stderr.String())
	}
}

func TestCLIRunMemoryPreviewAndAuditEndToEnd(t *testing.T) {
	ctx := context.Background()
	workspace := initTempGitDir(t)
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	homeDir := t.TempDir()

	// Seed one approved memory record directly into the Turso DB.
	store, err := turso.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: memoryinfra.NewWorkspaceSnapshots(nil)}
	seeded, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "CLI тест: паметта се зарежда в preview и run",
		Scope:    memory.Scope{ProjectID: "proj-cli", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
		Now:      time.Now().UTC(),
	})
	if err != nil || seeded.Kind != memory.CreationAllowed {
		t.Fatalf("seed record: %+v err=%v", seeded, err)
	}
	store.Close()

	// 1. conduit memory preview --json
	var stdout, stderr bytes.Buffer
	deps := cliDeps{
		stdout:  &stdout,
		stderr:  &stderr,
		homeDir: func() (string, error) { return homeDir, nil },
	}
	code := deps.dispatch(ctx, []string{
		"memory", "preview",
		"--workspace", workspace, "--project", "proj-cli", "--db", dbPath, "--query", "preview", "--json",
	})
	if code != 0 {
		t.Fatalf("memory preview exit=%d stderr=%s", code, stderr.String())
	}
	var previewJSON map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &previewJSON); err != nil {
		t.Fatalf("invalid preview json: %v (%s)", err, stdout.String())
	}
	if previewJSON["kind"] != "composed" {
		t.Fatalf("preview json = %+v", previewJSON)
	}

	// 2. conduit run --json (with proposal extraction)
	stdout.Reset()
	stderr.Reset()
	runProv := &cliFakeProvider{
		reply: "Done.\n\n```conduit-memory\n{\"proposals\":[{\"category\":\"decision\",\"content\":\"Нова CLI бележка\",\"sources\":[{\"kind\":\"spec\",\"ref\":\"specs/003\"}]}]}\n```\n",
	}
	deps.resolveProvider = func(_ configuration.HarnessID, _ configuration.Config, _ registry.Options) (provider.Provider, error) {
		return runProv, nil
	}
	code = deps.dispatch(ctx, []string{
		"run", "--harness", "codex", "--model", "fake-model",
		"--workspace", workspace, "--project", "proj-cli", "--db", dbPath,
		"--prompt", "Do task", "--query", "preview", "--json",
	})
	if code != 0 {
		t.Fatalf("run exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var runJSON map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &runJSON); err != nil {
		t.Fatalf("invalid run json: %v (%s)", err, stdout.String())
	}
	if runJSON["dispatch_kind"] != "dispatched" || runJSON["proposals_recorded"] != true || runJSON["proposals_count"] != float64(1) {
		t.Fatalf("run json = %+v", runJSON)
	}

	// 2b. Partial failure (cleanup error) exits 1 and surfaces cleanup_error in JSON.
	stdout.Reset()
	stderr.Reset()
	deps.resolveProvider = func(_ configuration.HarnessID, _ configuration.Config, _ registry.Options) (provider.Provider, error) {
		return &cliFakeProvider{reply: "Done.", closeErr: errors.New("cleanup timeout")}, nil
	}
	code = deps.dispatch(ctx, []string{
		"run", "--harness", "codex", "--model", "fake-model",
		"--workspace", workspace, "--project", "proj-cli", "--db", dbPath,
		"--prompt", "Do task", "--no-memory", "--no-proposals", "--json",
	})
	if code != 1 || !strings.Contains(stdout.String(), "cleanup timeout") {
		t.Fatalf("partial failure run: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	// 3. conduit memory audit --json
	stdout.Reset()
	stderr.Reset()
	auditProv := &cliFakeProvider{
		reply: fmt.Sprintf("Audit done.\n\n```conduit-memory-audit\n{\"suggestions\":[{\"record_id\":%q,\"version_id\":%q,\"content_hash\":%q,\"action\":\"archive\",\"reason\":\"Outdated\"}]}\n```\n",
			seeded.RecordID, seeded.VersionID, seeded.ContentHash),
	}
	deps.resolveProvider = func(id configuration.HarnessID, _ configuration.Config, opts registry.Options) (provider.Provider, error) {
		if !opts.ReadOnly {
			t.Fatal("memory audit must request a read-only provider")
		}
		return auditProv, nil
	}
	code = deps.dispatch(ctx, []string{
		"memory", "audit", "--harness", "codex", "--model", "fake-model",
		"--workspace", workspace, "--project", "proj-cli", "--db", dbPath, "--json",
	})
	if code != 0 {
		t.Fatalf("memory audit exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var auditJSON map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &auditJSON); err != nil {
		t.Fatalf("invalid audit json: %v (%s)", err, stdout.String())
	}
	if auditJSON["kind"] != "completed" || auditJSON["recorded_suggestions"] != float64(1) {
		t.Fatalf("audit json = %+v", auditJSON)
	}
}
