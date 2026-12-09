package execution_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type recordingSession struct {
	ref          provider.SessionRef
	caps         provider.CapabilitySnapshot
	startInputs  [][]provider.InputPart
	steerInputs  [][]provider.InputPart
	startTurnID  provider.AdapterTurnID
	startCounter int
}

func (s *recordingSession) Ref() provider.SessionRef                  { return s.ref }
func (s *recordingSession) Capabilities() provider.CapabilitySnapshot { return s.caps }
func (s *recordingSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	return nil, nil
}
func (s *recordingSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *recordingSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	s.startCounter++
	s.startInputs = append(s.startInputs, append([]provider.InputPart(nil), req.Input...))
	turnID := s.startTurnID
	if turnID == "" {
		turnID = "turn-1"
	}
	return provider.StartTurnResult{
		Turn:              provider.TurnRef{AdapterTurnID: turnID},
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}
func (s *recordingSession) Steer(_ context.Context, req provider.SteerRequest) (provider.DeliveryReceipt, error) {
	s.steerInputs = append(s.steerInputs, append([]provider.InputPart(nil), req.Parts...))
	return provider.DeliveryReceipt{
		RequestID:     req.RequestID,
		MessageID:     req.MessageID,
		Disposition:   provider.DeliveryTransportAccepted,
		Receipt:       provider.ReceiptNativeKnown,
		Targeting:     provider.TargetNativeTurnID,
		DispatchedFor: provider.Some(req.NewAssignment),
	}, nil
}
func (s *recordingSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *recordingSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *recordingSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *recordingSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	return provider.CloseSessionResult{}, nil
}

// mutatingComposer runs a hook after the first real ComposeContext call so
// tests can deterministically mutate a record between compose and commit.
type mutatingComposer struct {
	inner     *compose.Composer
	afterCall func(call int)
	calls     int
}

func (m *mutatingComposer) ComposeContext(ctx context.Context, req compose.Request) (compose.Composition, error) {
	m.calls++
	out, err := m.inner.ComposeContext(ctx, req)
	if err == nil && m.afterCall != nil {
		m.afterCall(m.calls)
	}
	return out, err
}

func gitBlobHash(t *testing.T, dir, relPath string) string {
	t.Helper()
	cmd := exec.Command("git", "hash-object", relPath)
	cmd.Dir = dir
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("git hash-object %s: %v", relPath, err)
	}
	return strings.TrimSpace(string(raw))
}

func initWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	return dir
}

func writeWorkspaceFile(t *testing.T, dir, relPath, content string) string {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return gitBlobHash(t, dir, relPath)
}

func seedSession(t *testing.T, store *turso.Store, now time.Time) (sessions.ID, provider.SessionRef, provider.AssignmentRef) {
	t.Helper()
	sessionID := sessions.ID("sess-1")
	sessionRef := provider.SessionRef{AdapterSessionID: "adapter-1"}
	assignment := provider.AssignmentRef{
		ProjectID:    "proj-1",
		RunID:        "run-1",
		AttemptID:    "att-1",
		AssignmentID: "assign-1",
		Revision:     1,
	}
	_, err := store.Sessions().Save(context.Background(), sessions.Record{
		ID:               sessionID,
		ProjectID:        string(assignment.ProjectID),
		RunID:            string(assignment.RunID),
		AttemptID:        string(assignment.AttemptID),
		AssignmentID:     string(assignment.AssignmentID),
		Revision:         assignment.Revision,
		AdapterSessionID: string(sessionRef.AdapterSessionID),
		State:            "open",
		CreatedAt:        now,
		UpdatedAt:        now,
	}, 0)
	if err != nil {
		t.Fatalf("save session: %v", err)
	}
	return sessionID, sessionRef, assignment
}

func TestIntegrationComposeWorkspaceDispatchRepeatAndSteer(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 22, 0, 0, 0, time.UTC)
	workspace := initWorkspace(t)
	freshHash := writeWorkspaceFile(t, workspace, "docs/arch.md", "architecture v1\n")
	staleHash := writeWorkspaceFile(t, workspace, "docs/old.md", "old content\n")
	// Change old.md after recording staleHash so WorkspaceSnapshots excludes it.
	writeWorkspaceFile(t, workspace, "docs/old.md", "changed content\n")

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso store: %v", err)
	}
	defer store.Close()

	sessionID, sessionRef, assignment := seedSession(t, store, now)
	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}

	freshRec, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Решение: dispatch ползва атомарен manifest за архитектурата",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceFile, Path: "docs/arch.md", BlobHash: freshHash}},
		Now:      now,
	})
	if err != nil || freshRec.Kind != memory.CreationAllowed {
		t.Fatalf("create fresh record: %+v err=%v", freshRec, err)
	}
	staleRec, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Остаряло решение за архитектурата",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceFile, Path: "docs/old.md", BlobHash: staleHash}},
		Now:      now.Add(time.Second),
	})
	if err != nil || staleRec.Kind != memory.CreationAllowed {
		t.Fatalf("create stale record: %+v err=%v", staleRec, err)
	}

	composer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		t.Fatalf("compose.New: %v", err)
	}
	clock := func() time.Time { return now.Add(time.Minute) }
	svc := appexec.Service{
		Composer:   composer,
		Dispatcher: dispatch.Service{Store: store.Dispatch(), Now: clock},
		Intents:    store,
	}

	fakeSession := &recordingSession{
		ref:         sessionRef,
		startTurnID: "turn-1",
		caps: provider.CapabilitySnapshot{
			ProviderName: "fake",
			NativeContext: provider.NewNativeContextReport(
				func(provider.NativeContextSource) provider.NativeContextDecision {
					return provider.NativeContextDecision{Kind: provider.NativeContextPossible, Reason: "unproven"}
				},
				provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsUnknown, Reason: "fake"},
			),
		},
	}

	// 1. PreviewContext shows the exact admitted memory without writing anything.
	preview, err := svc.PreviewContext(ctx, fakeSession.Capabilities(), appexec.PreviewRequest{
		ProjectID:    "proj-1",
		AttemptID:    "att-1",
		WorkspaceDir: workspace,
		Query:        "архитектурата",
		Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "Implement task 4.3"}},
		Budget:       appexec.BudgetInput{ModelLimitKnown: true, ModelLimit: 16000},
	})
	if err != nil {
		t.Fatalf("PreviewContext: %v", err)
	}
	if preview.Composition.Kind != compose.Composed || !preview.NativeReserveApplied {
		t.Fatalf("preview = %+v", preview)
	}
	if len(preview.Composition.Items) != 1 || preview.Composition.Items[0].RecordID != freshRec.RecordID {
		t.Fatalf("preview items = %+v, want only %s", preview.Composition.Items, freshRec.RecordID)
	}

	// 2. StartTurn composes, records manifest+payload+intent, and sends rebuilt InputContext.
	startReq := appexec.StartTurnRequest{
		IntentID:       "intent-start-1",
		SessionID:      sessionID,
		Session:        sessionRef,
		Current:        assignment,
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
		Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "Implement task 4.3"}},
		Memory: appexec.MemoryOptions{
			Mode:         appexec.MemoryModeCompose,
			WorkspaceDir: workspace,
			Query:        "архитектурата",
			Budget:       appexec.BudgetInput{ModelLimitKnown: true, ModelLimit: 16000},
		},
	}
	started, err := svc.StartTurn(ctx, fakeSession, startReq)
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if started.Kind != appexec.ResultDispatched || started.Dispatch.IntentState != domainexec.StateAccepted || started.ComposeAttempts != 1 {
		t.Fatalf("started = %+v", started)
	}
	if len(fakeSession.startInputs) != 1 || len(fakeSession.startInputs[0]) != 2 {
		t.Fatalf("sent start inputs = %+v", fakeSession.startInputs)
	}
	if fakeSession.startInputs[0][1].Kind != provider.InputContext ||
		!strings.Contains(fakeSession.startInputs[0][1].Text, "атомарен manifest") ||
		strings.Contains(fakeSession.startInputs[0][1].Text, "Остаряло решение") {
		t.Fatalf("sent context part = %q", fakeSession.startInputs[0][1].Text)
	}
	// Verify sent bytes match the manifest's recorded TextHash.
	sentSum := sha256.Sum256([]byte(fakeSession.startInputs[0][1].Text))
	if hex.EncodeToString(sentSum[:]) != started.Composition.TextHash {
		t.Fatalf("sent context hash differs from composed TextHash")
	}

	// 3. Repeating the exact StartTurn IntentID after modifying docs/arch.md reuses
	// the stored manifest and returns recorded_outcome without calling the harness again.
	writeWorkspaceFile(t, workspace, "docs/arch.md", "architecture v2\n")
	repeated, err := svc.StartTurn(ctx, fakeSession, startReq)
	if err != nil {
		t.Fatalf("repeated StartTurn: %v", err)
	}
	if repeated.Kind != appexec.ResultRecordedOutcome || !repeated.UsedStoredManifest || repeated.ComposeAttempts != 0 {
		t.Fatalf("repeated = %+v", repeated)
	}
	if len(fakeSession.startInputs) != 1 {
		t.Fatalf("harness StartTurn called %d times, want 1", len(fakeSession.startInputs))
	}

	// 4. Steer composes fresh workspace state: docs/arch.md changed so freshRec is
	// now excluded by WorkspaceSnapshots and the composition is empty; Steer still
	// dispatches and advances revision to 2.
	nextAssignment := assignment
	nextAssignment.Revision = 2
	steered, err := svc.Steer(ctx, fakeSession, appexec.SteerRequest{
		IntentID:     "intent-steer-1",
		SessionID:    sessionID,
		Session:      sessionRef,
		Current:      assignment,
		New:          nextAssignment,
		ExpectedTurn: provider.TurnRef{AdapterTurnID: "turn-1"},
		Mode:         provider.DeliverActiveTurn,
		Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "Use updated arch v2"}},
		Memory: appexec.MemoryOptions{
			Mode:         appexec.MemoryModeCompose,
			WorkspaceDir: workspace,
			Query:        "архитектурата",
		},
	})
	if err != nil {
		t.Fatalf("Steer: %v", err)
	}
	if steered.Kind != appexec.ResultDispatched || steered.Composition.Kind != compose.ComposedEmpty || !steered.Dispatch.Outcome.Advanced {
		t.Fatalf("steered = %+v", steered)
	}
	if len(fakeSession.steerInputs) != 1 || len(fakeSession.steerInputs[0]) != 1 {
		t.Fatalf("steer inputs = %+v, want only instruction part for empty composition", fakeSession.steerInputs)
	}
}

func TestIntegrationRecomposeAfterConcurrentSupersede(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 22, 10, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso store: %v", err)
	}
	defer store.Close()

	sessionID, sessionRef, assignment := seedSession(t, store, now)
	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}

	original, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Първа версия за recompose тест",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
		Now:      now,
	})
	if err != nil || original.Kind != memory.CreationAllowed {
		t.Fatalf("create original: %+v err=%v", original, err)
	}

	realComposer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		t.Fatalf("compose.New: %v", err)
	}
	wrappedComposer := &mutatingComposer{
		inner: realComposer,
		afterCall: func(call int) {
			if call != 1 {
				return
			}
			// Mutate the record after the first ComposeContext, before WithinIntentRecord.
			sup, supErr := recSvc.Supersede(ctx, records.SupersedeRequest{
				ProjectID:       "proj-1",
				RecordID:        original.RecordID,
				ExpectedVersion: 1,
				Actor:           memory.ActorHuman,
				Author:          "martin",
				Category:        memory.CategoryDecision,
				Content:         "Заместваща версия за recompose тест",
				Sources:         []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
				Now:             now.Add(2 * time.Second),
			})
			if supErr != nil || sup.Transition.Kind != memory.TransitionAllowed {
				t.Fatalf("supersede during compose: %+v err=%v", sup, supErr)
			}
		},
	}

	svc := appexec.Service{
		Composer:   wrappedComposer,
		Dispatcher: dispatch.Service{Store: store.Dispatch(), Now: func() time.Time { return now.Add(time.Minute) }},
		Intents:    store,
	}
	fakeSession := &recordingSession{ref: sessionRef, startTurnID: "turn-recompose"}

	res, err := svc.StartTurn(ctx, fakeSession, appexec.StartTurnRequest{
		IntentID:       "intent-recompose-1",
		SessionID:      sessionID,
		Session:        sessionRef,
		Current:        assignment,
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
		Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "check recompose"}},
		Memory: appexec.MemoryOptions{
			Mode:         appexec.MemoryModeCompose,
			WorkspaceDir: workspace,
			Query:        "recompose",
		},
	})
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if res.Kind != appexec.ResultDispatched || res.Dispatch.IntentState != domainexec.StateAccepted || res.ComposeAttempts != 2 {
		t.Fatalf("result = %+v, want accepted dispatch after 2 compose attempts", res)
	}
	if len(fakeSession.startInputs) != 1 || len(fakeSession.startInputs[0]) != 2 {
		t.Fatalf("sent inputs = %+v", fakeSession.startInputs)
	}
	sentContext := fakeSession.startInputs[0][1].Text
	if !strings.Contains(sentContext, "Заместваща версия") || strings.Contains(sentContext, "Първа версия") {
		t.Fatalf("expected replacement version only, got:\n%s", sentContext)
	}
}

func TestIntegrationDeletionDuringComposeTriggersRecomposeAndDropsDeletedContent(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 22, 20, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso store: %v", err)
	}
	defer store.Close()

	sessionID, sessionRef, assignment := seedSession(t, store, now)
	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	delSvc := deletion.Service{Store: store.MemoryDeletion()}

	created, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Секретно съдържание за изтриване преди commit",
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
		Now:      now,
	})
	if err != nil || created.Kind != memory.CreationAllowed {
		t.Fatalf("create record: %+v err=%v", created, err)
	}

	realComposer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		t.Fatalf("compose.New: %v", err)
	}
	wrappedComposer := &mutatingComposer{
		inner: realComposer,
		afterCall: func(call int) {
			if call != 1 {
				return
			}
			delRes, delErr := delSvc.DeleteRecord(ctx, deletion.Request{
				ProjectID:       "proj-1",
				RecordID:        created.RecordID,
				ExpectedVersion: 1,
				Actor:           memory.ActorHuman,
				Now:             now.Add(2 * time.Second),
			})
			if delErr != nil || delRes.Kind != memory.DeletionDelete {
				t.Fatalf("delete record during compose: %+v err=%v", delRes, delErr)
			}
		},
	}

	svc := appexec.Service{
		Composer:   wrappedComposer,
		Dispatcher: dispatch.Service{Store: store.Dispatch(), Now: func() time.Time { return now.Add(time.Minute) }},
		Intents:    store,
	}
	fakeSession := &recordingSession{ref: sessionRef, startTurnID: "turn-del"}

	res, err := svc.StartTurn(ctx, fakeSession, appexec.StartTurnRequest{
		IntentID:       "intent-del-1",
		SessionID:      sessionID,
		Session:        sessionRef,
		Current:        assignment,
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
		Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "task after deletion"}},
		Memory: appexec.MemoryOptions{
			Mode:         appexec.MemoryModeCompose,
			WorkspaceDir: workspace,
			Query:        "изтриване",
		},
	})
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if res.Kind != appexec.ResultDispatched || res.Dispatch.IntentState != domainexec.StateAccepted || res.ComposeAttempts != 2 || res.Composition.Kind != compose.ComposedEmpty {
		t.Fatalf("result = %+v", res)
	}
	if len(fakeSession.startInputs) != 1 || len(fakeSession.startInputs[0]) != 1 {
		t.Fatalf("expected no memory part sent after deletion, got %+v", fakeSession.startInputs)
	}
}

func TestIntegrationNativeReserveAffectsAdmissionBudget(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 22, 30, 0, 0, time.UTC)
	workspace := initWorkspace(t)

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso store: %v", err)
	}
	defer store.Close()

	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	created, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   "martin",
		Category: memory.CategoryDecision,
		Content:  "Бюджетен тест: " + strings.Repeat("бюджет ", 20),
		Scope:    memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Sources:  []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/012"}},
		Now:      now,
	})
	if err != nil || created.Kind != memory.CreationAllowed {
		t.Fatalf("create record: %+v err=%v", created, err)
	}

	composer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		t.Fatalf("compose.New: %v", err)
	}
	svc := appexec.Service{Composer: composer}

	allBlocked := provider.CapabilitySnapshot{
		NativeContext: provider.NewNativeContextReport(
			func(provider.NativeContextSource) provider.NativeContextDecision {
				return provider.NativeContextDecision{Kind: provider.NativeContextBlockedVerified, Reason: "blocked"}
			},
			provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsEnforced, Reason: "enforced"},
		),
	}
	allPossible := provider.CapabilitySnapshot{NativeContext: provider.NativeContextReport{}}

	// Measure the item's rendered token count with an ample budget first.
	baseline, err := svc.PreviewContext(ctx, allBlocked, appexec.PreviewRequest{
		ProjectID: "proj-1", AttemptID: "att-1", WorkspaceDir: workspace, Query: "бюджет",
		Budget: appexec.BudgetInput{ModelLimitKnown: true, ModelLimit: 100000},
	})
	if err != nil || baseline.Composition.Kind != compose.Composed || len(baseline.Composition.Items) != 1 {
		t.Fatalf("baseline preview = %+v err=%v", baseline, err)
	}
	itemTokens := baseline.Composition.Items[0].Tokens
	// Pick a ModelLimit where 20% of ModelLimit fits itemTokens (no reserve),
	// while 20% of 90% of ModelLimit (18%, with 10% reserve) does not.
	tightLimit := itemTokens * 5
	if tightLimit*18/100 >= itemTokens {
		t.Fatalf("tightLimit %d did not separate 20%% and 18%% for %d tokens", tightLimit, itemTokens)
	}

	req := appexec.PreviewRequest{
		ProjectID: "proj-1", AttemptID: "att-1", WorkspaceDir: workspace, Query: "бюджет",
		Budget: appexec.BudgetInput{ModelLimitKnown: true, ModelLimit: tightLimit},
	}
	withoutReserve, err := svc.PreviewContext(ctx, allBlocked, req)
	if err != nil {
		t.Fatalf("PreviewContext without reserve: %v", err)
	}
	if withoutReserve.NativeReserveApplied || withoutReserve.Composition.Kind != compose.Composed {
		t.Fatalf("expected item admitted without reserve, got %+v", withoutReserve)
	}
	withReserve, err := svc.PreviewContext(ctx, allPossible, req)
	if err != nil {
		t.Fatalf("PreviewContext with reserve: %v", err)
	}
	if !withReserve.NativeReserveApplied || withReserve.Composition.Kind != compose.ComposedEmpty {
		t.Fatalf("expected item excluded by 10%% native reserve, got %+v", withReserve)
	}
}
