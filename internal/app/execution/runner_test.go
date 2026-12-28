package execution_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type fakeProvider struct {
	openCalls int
	session   *scriptedSession
	openErr   error
}

func (p *fakeProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{ProviderName: "fake"}, nil
}

func (p *fakeProvider) OpenSession(_ context.Context, req provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	p.openCalls++
	if p.openErr != nil {
		return provider.OpenSessionResult{}, p.openErr
	}
	p.session.openedReq = req
	return provider.OpenSessionResult{Session: p.session}, nil
}

type scriptedSession struct {
	ref        provider.SessionRef
	caps       provider.CapabilitySnapshot
	openedReq  provider.OpenSessionRequest
	startInput []provider.InputPart
	startCalls int
	closeCalls int
	closeErr   error
	events     []provider.ProviderEvent
}

func (s *scriptedSession) Ref() provider.SessionRef                  { return s.ref }
func (s *scriptedSession) Capabilities() provider.CapabilitySnapshot { return s.caps }
func (s *scriptedSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	return &sliceEventStream{events: append([]provider.ProviderEvent(nil), s.events...)}, nil
}
func (s *scriptedSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *scriptedSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	s.startCalls++
	s.startInput = append([]provider.InputPart(nil), req.Input...)
	return provider.StartTurnResult{
		Turn:              provider.TurnRef{AdapterTurnID: "turn-1"},
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}
func (s *scriptedSession) Steer(context.Context, provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *scriptedSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *scriptedSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *scriptedSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *scriptedSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	s.closeCalls++
	if s.closeErr != nil {
		return provider.CloseSessionResult{HandleClosed: true, ExecutionState: provider.ExecutionUnknown}, s.closeErr
	}
	return provider.CloseSessionResult{HandleClosed: true, ExecutionState: provider.ExecutionNone, ResourcesReleased: true}, nil
}

type sliceEventStream struct {
	events []provider.ProviderEvent
	index  int
}

func (s *sliceEventStream) Receive(ctx context.Context) (provider.ProviderEvent, error) {
	if err := ctx.Err(); err != nil {
		return provider.ProviderEvent{}, err
	}
	if s.index >= len(s.events) {
		return provider.ProviderEvent{}, io.EOF
	}
	ev := s.events[s.index]
	s.index++
	return ev, nil
}

func (s *sliceEventStream) Close() error { return nil }

func makeEvent(t *testing.T, seq uint64, turnID provider.AdapterTurnID, body provider.EventBody) provider.ProviderEvent {
	t.Helper()
	ev, err := provider.NewProviderEvent(provider.EventEnvelope{
		EventID:    provider.EventID(fmt.Sprintf("ev-%d", seq)),
		Session:    provider.SessionRef{AdapterSessionID: "adapter-sess-1"},
		Turn:       provider.Some(provider.TurnRef{AdapterTurnID: turnID}),
		AdapterSeq: seq,
		ObservedAt: time.Date(2026, 11, 27, 12, 0, int(seq), 0, time.UTC),
	}, body)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func newTestRunner(t *testing.T, store *turso.Store, snapshots *memoryinfra.WorkspaceSnapshots, now time.Time) appexec.Runner {
	t.Helper()
	composer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return now }
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	propSvc := proposals.Service{
		Records:    recSvc,
		Normalizer: store.SearchNormalizer(),
		Queue:      store.ProposalQueue(),
	}
	auditSvc := audit.Service{
		Records:       recSvc,
		Deletion:      deletion.Service{Store: store.MemoryDeletion()},
		Material:      store.AuditMaterial(),
		Suggestions:   store.AuditSuggestions(),
		Confirmations: store.SuggestionConfirmations(),
	}
	return appexec.Runner{
		Dispatch: appexec.Service{
			Composer:   composer,
			Dispatcher: dispatch.Service{Store: store.Dispatch(), Now: clock},
			Intents:    store,
		},
		Persistence: store,
		Sessions:    store.Sessions(),
		Events:      store.Events(),
		Proposals:   propSvc,
		Audit:       auditSvc,
		Now:         clock,
	}
}

func TestRunnerRunTurnFullLifecycleRedactsJournalAndRecordsProposals(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	workspace := initWorkspace(t)
	archHash := writeWorkspaceFile(t, workspace, "docs/arch.md", "conduit architecture\n")

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	seed, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Решение: lifecycle записва събитията с redaction",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceFile, Path: "docs/arch.md", BlobHash: archHash}},
		Now:      now,
	})
	if err != nil || seed.Kind != memory.CreationAllowed {
		t.Fatalf("seed record: %+v err=%v", seed, err)
	}

	secretCanary := "ghp_" + strings.Repeat("K", 36)
	finalReport := "Готово (canary " + secretCanary + ").\n\n```conduit-memory\n" +
		`{"proposals":[{"category":"decision","content":"Нова бележка от агента за кеширане","sources":[{"kind":"spec","ref":"specs/003"}]}]}` +
		"\n```\n"

	sess := &scriptedSession{
		ref:  provider.SessionRef{AdapterSessionID: "adapter-sess-1"},
		caps: provider.CapabilitySnapshot{ProviderName: "fake-codex", AdapterVersion: "fake/1", HarnessVersion: "1.0.0"},
		events: []provider.ProviderEvent{
			makeEvent(t, 1, "turn-1", provider.AssistantTextEvent{
				Phase: provider.AssistantCommentary,
				Update: provider.TextSegmentUpdate{
					ItemID: "c1", SegmentID: "text", Text: "working...", Mode: provider.UpdateSnapshot, Version: 1,
				},
			}),
			makeEvent(t, 2, "turn-1", provider.AssistantTextEvent{
				Phase: provider.AssistantFinal,
				Update: provider.TextSegmentUpdate{
					ItemID: "f1", SegmentID: "text", Text: finalReport, Mode: provider.UpdateSnapshot, Version: 1,
				},
			}),
			makeEvent(t, 3, "turn-1", provider.TurnStateEvent{
				Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
			}),
		},
	}
	prov := &fakeProvider{session: sess}
	runner := newTestRunner(t, store, snapshots, now.Add(time.Minute))

	res, err := runner.RunTurn(ctx, prov, appexec.RunTurnRequest{
		ProjectID:       "proj-1",
		WorkspaceDir:    workspace,
		Model:           provider.ModelSelection{ModelID: "fake-model"},
		Parts:           []provider.InputPart{{Kind: provider.InputInstruction, Text: "Implement lifecycle"}},
		Memory:          appexec.MemoryOptions{Mode: appexec.MemoryModeCompose, Query: "lifecycle"},
		RecordProposals: true,
		BaseCommit:      "abc123",
	})
	if err != nil {
		t.Fatalf("RunTurn error = %v", err)
	}
	if res.Dispatch.Kind != appexec.ResultDispatched || res.Report.Kind != appexec.ReportFinalPhase {
		t.Fatalf("RunTurn result = %+v", res)
	}
	if !res.Cleanup.Attempted || res.Cleanup.Err != nil || !res.Cleanup.Result.ResourcesReleased || sess.closeCalls != 1 {
		t.Fatalf("Cleanup = %+v closeCalls=%d", res.Cleanup, sess.closeCalls)
	}
	if len(sess.startInput) != 2 || !strings.Contains(sess.startInput[1].Text, "redaction") {
		t.Fatalf("expected composed memory part sent to session, got %+v", sess.startInput)
	}
	if !res.ProposalsRecorded || len(res.Proposals.Recorded) != 1 || res.Proposals.Recorded[0].Result.Kind != memory.CreationAllowed {
		t.Fatalf("Proposals = recorded=%v err=%v res=%+v", res.ProposalsRecorded, res.ProposalsErr, res.Proposals)
	}

	// Verify durable journal contains lifecycle + provider events with ZERO secret leakage.
	replayed, err := store.Events().Replay(ctx, events.RunID(res.Assignment.RunID), 0, 100)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	var kinds []string
	for _, ev := range replayed {
		kinds = append(kinds, ev.Kind)
		if strings.Contains(string(ev.Payload), secretCanary) {
			t.Fatalf("secret leaked into journal event %s: %s", ev.Kind, ev.Payload)
		}
	}
	joinedKinds := strings.Join(kinds, ",")
	for _, want := range []string{appexec.EventSessionOpened, "dispatch.intent_recorded", "provider.assistant_text", appexec.EventTurnFinished, appexec.EventSessionClosed} {
		if !strings.Contains(joinedKinds, want) {
			t.Fatalf("missing journal event %q in %v", want, kinds)
		}
	}
	storedSession, err := store.Sessions().Get(ctx, res.SessionID)
	if err != nil || storedSession.State != "closed" {
		t.Fatalf("stored session = %+v err=%v, want State=closed", storedSession, err)
	}
}

func TestRunnerSkipsProposalsOnEventGapAndReportsCleanupFailureSeparately(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 10, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	closeErr := errors.New("process refused termination")
	sess := &scriptedSession{
		ref:      provider.SessionRef{AdapterSessionID: "adapter-sess-gap"},
		caps:     provider.CapabilitySnapshot{ProviderName: "fake"},
		closeErr: closeErr,
		events: []provider.ProviderEvent{
			makeEvent(t, 1, "turn-1", provider.EventGapEvent{Cause: "buffer_overflow"}),
			makeEvent(t, 2, "turn-1", provider.AssistantTextEvent{
				Phase: provider.AssistantFinal,
				Update: provider.TextSegmentUpdate{
					ItemID: "f1", SegmentID: "text", Text: "```conduit-memory\n{\"proposals\":[{\"category\":\"decision\",\"content\":\"must not record\",\"sources\":[{\"kind\":\"spec\",\"ref\":\"specs/003\"}]}]}\n```", Mode: provider.UpdateSnapshot, Version: 1,
				},
			}),
			makeEvent(t, 3, "turn-1", provider.TurnStateEvent{
				Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
			}),
		},
	}
	runner := newTestRunner(t, store, memoryinfra.NewWorkspaceSnapshots(nil), now)
	res, err := runner.RunTurn(ctx, &fakeProvider{session: sess}, appexec.RunTurnRequest{
		ProjectID:       "proj-1",
		WorkspaceDir:    workspace,
		Model:           provider.ModelSelection{ModelID: "fake-model"},
		Parts:           []provider.InputPart{{Kind: provider.InputInstruction, Text: "task"}},
		Memory:          appexec.MemoryOptions{Mode: appexec.MemoryModeNone},
		RecordProposals: true,
	})
	if err != nil {
		t.Fatalf("RunTurn error = %v", err)
	}
	if res.Report.Kind != appexec.ReportIncomplete {
		t.Fatalf("Report = %+v, want incomplete", res.Report)
	}
	if res.ProposalsRecorded || res.ProposalsSkipped == "" {
		t.Fatalf("expected proposals skipped on incomplete report: recorded=%v skipped=%q", res.ProposalsRecorded, res.ProposalsSkipped)
	}
	if !res.Cleanup.Attempted || !errors.Is(res.Cleanup.Err, closeErr) {
		t.Fatalf("expected separate cleanup error, got %+v", res.Cleanup)
	}
}

func TestRunnerRunMemoryAuditRecordsSuggestionsWithoutDeleting(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 20, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	runner := newTestRunner(t, store, snapshots, now)

	// 1. Empty project opens NO session.
	emptyProv := &fakeProvider{session: &scriptedSession{}}
	emptyRes, err := runner.RunMemoryAudit(ctx, emptyProv, appexec.RunMemoryAuditRequest{
		ProjectID:    "proj-empty",
		WorkspaceDir: workspace,
		Model:        provider.ModelSelection{ModelID: "fake-model"},
	})
	if err != nil || emptyRes.Kind != appexec.AuditEmpty || emptyProv.openCalls != 0 {
		t.Fatalf("empty audit = %+v openCalls=%d err=%v", emptyRes, emptyProv.openCalls, err)
	}

	// 2. Seed one active record and run a read-only audit pass.
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	created, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Старо решение за преглед от одита",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
		Now:      now,
	})
	if err != nil || created.Kind != memory.CreationAllowed {
		t.Fatalf("seed record: %+v err=%v", created, err)
	}

	auditReply := fmt.Sprintf("Прегледах записите.\n\n```conduit-memory-audit\n{\"suggestions\":[{\"record_id\":%q,\"version_id\":%q,\"content_hash\":%q,\"action\":\"archive\",\"reason\":\"Остаряло решение\"}]}\n```\n",
		created.RecordID, created.VersionID, created.ContentHash)
	sess := &scriptedSession{
		ref:  provider.SessionRef{AdapterSessionID: "adapter-audit-1"},
		caps: provider.CapabilitySnapshot{ProviderName: "fake-auditor"},
		events: []provider.ProviderEvent{
			makeEvent(t, 1, "turn-1", provider.AssistantTextEvent{
				Phase: provider.AssistantPhaseUnknown,
				Update: provider.TextSegmentUpdate{
					ItemID: "m1", SegmentID: "text", Text: auditReply, Mode: provider.UpdateSnapshot, Version: 1,
				},
			}),
			makeEvent(t, 2, "turn-1", provider.TurnStateEvent{
				Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "end_turn",
			}),
		},
	}
	prov := &fakeProvider{session: sess}
	res, err := runner.RunMemoryAudit(ctx, prov, appexec.RunMemoryAuditRequest{
		ProjectID:    "proj-1",
		WorkspaceDir: workspace,
		Model:        provider.ModelSelection{ModelID: "fake-model"},
	})
	if err != nil {
		t.Fatalf("RunMemoryAudit error = %v", err)
	}
	if res.Kind != appexec.AuditCompleted || sess.openedReq.Workspace.Writable {
		t.Fatalf("audit result = %+v writable=%v", res, sess.openedReq.Workspace.Writable)
	}
	if len(res.Suggestions.Recorded) != 1 || res.Suggestions.Recorded[0].Result.Kind != memory.OpinionAdd {
		t.Fatalf("Suggestions = %+v", res.Suggestions)
	}

	// Confirm the suggestion is pending human confirmation and the record is still active.
	auditSvc := audit.Service{Suggestions: store.AuditSuggestions()}
	pending, err := auditSvc.PendingSuggestions(ctx, audit.PendingRequest{ProjectID: "proj-1", Limit: 10})
	if err != nil || len(pending.Suggestions) != 1 || pending.Suggestions[0].Record.ID != created.RecordID || pending.Suggestions[0].Action != memory.SuggestArchive {
		t.Fatalf("PendingSuggestions = %+v err=%v", pending, err)
	}
}

func TestRunnerSessionIdleTerminatesWithoutHangingAndCloseRedactsError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	secret := "ghp_" + strings.Repeat("Q", 36)
	sess := &scriptedSession{
		ref:      provider.SessionRef{AdapterSessionID: "adapter-opencode-1"},
		caps:     provider.CapabilitySnapshot{ProviderName: "opencode"},
		closeErr: errors.New("close failed with token=" + secret),
		events: []provider.ProviderEvent{
			makeEvent(t, 1, "turn-1", provider.AssistantTextEvent{
				Phase: provider.AssistantPhaseUnknown,
				Update: provider.TextSegmentUpdate{
					ItemID: "m1", SegmentID: "text", Text: "opencode finished\n```conduit-memory\n{\"proposals\":[{\"category\":\"decision\",\"content\":\"skip me\",\"sources\":[{\"kind\":\"spec\",\"ref\":\"specs/003\"}]}]}\n```", Mode: provider.UpdateSnapshot, Version: 1,
				},
			}),
			func() provider.ProviderEvent {
				ev, _ := provider.NewProviderEvent(provider.EventEnvelope{
					EventID: "ev-idle", Session: provider.SessionRef{AdapterSessionID: "adapter-opencode-1"}, AdapterSeq: 2, ObservedAt: now,
				}, provider.SessionStateEvent{
					Previous: provider.SessionOpen, Current: provider.SessionIdleObserved, NativeStatus: "idle",
				})
				return ev
			}(),
		},
	}

	runner := newTestRunner(t, store, memoryinfra.NewWorkspaceSnapshots(nil), now)
	res, err := runner.RunTurn(ctx, &fakeProvider{session: sess}, appexec.RunTurnRequest{
		ProjectID:       "proj-1",
		WorkspaceDir:    workspace,
		Model:           provider.ModelSelection{ProviderID: "opencode", ModelID: "mimo"},
		Parts:           []provider.InputPart{{Kind: provider.InputInstruction, Text: "task"}},
		Memory:          appexec.MemoryOptions{Mode: appexec.MemoryModeNone},
		RecordProposals: true,
	})
	if err != nil {
		t.Fatalf("RunTurn error = %v", err)
	}
	if res.Report.Kind != appexec.ReportSessionIdle || res.ProposalsRecorded || res.ProposalsSkipped == "" {
		t.Fatalf("expected ReportSessionIdle with skipped proposals, got report=%+v recorded=%v skipped=%q", res.Report, res.ProposalsRecorded, res.ProposalsSkipped)
	}
	replayed, err := store.Events().Replay(ctx, events.RunID(res.Assignment.RunID), 0, 100)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	sawClosed := false
	for _, ev := range replayed {
		if strings.Contains(string(ev.Payload), secret) {
			t.Fatalf("secret leaked into lifecycle event %s: %s", ev.Kind, ev.Payload)
		}
		if ev.Kind == appexec.EventSessionClosed {
			sawClosed = true
			if !strings.Contains(string(ev.Payload), "[REDACTED:") {
				t.Fatalf("expected redacted CloseError in session.closed: %s", ev.Payload)
			}
		}
	}
	if !sawClosed {
		t.Fatal("expected session.closed event recorded even when session.Close failed")
	}
}
