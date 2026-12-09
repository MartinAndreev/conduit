package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"

	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

type stubComposer struct {
	calls []compose.Request
	fn    func(ctx context.Context, req compose.Request, call int) (compose.Composition, error)
}

func (c *stubComposer) ComposeContext(ctx context.Context, req compose.Request) (compose.Composition, error) {
	c.calls = append(c.calls, req)
	return c.fn(ctx, req, len(c.calls))
}

type stubDispatcher struct {
	startCalls []domainexec.Command
	steerCalls []domainexec.Command
	startFn    func(ctx context.Context, session provider.Session, cmd domainexec.Command, call int) (dispatch.Result, error)
	steerFn    func(ctx context.Context, session provider.Session, cmd domainexec.Command, call int) (dispatch.Result, error)
}

func (d *stubDispatcher) DispatchStartTurn(ctx context.Context, session provider.Session, cmd domainexec.Command) (dispatch.Result, error) {
	d.startCalls = append(d.startCalls, cmd)
	return d.startFn(ctx, session, cmd, len(d.startCalls))
}

func (d *stubDispatcher) DispatchSteer(ctx context.Context, session provider.Session, cmd domainexec.Command) (dispatch.Result, error) {
	d.steerCalls = append(d.steerCalls, cmd)
	return d.steerFn(ctx, session, cmd, len(d.steerCalls))
}

type stubIntentLookup struct {
	calls []domainexec.IntentID
	found bool
	item  domainexec.ExistingIntent
	err   error
}

func (l *stubIntentLookup) ReadExistingIntent(_ context.Context, id domainexec.IntentID) (domainexec.ExistingIntent, bool, error) {
	l.calls = append(l.calls, id)
	return l.item, l.found, l.err
}

type stubSession struct {
	ref  provider.SessionRef
	caps provider.CapabilitySnapshot
}

func (s *stubSession) Ref() provider.SessionRef                  { return s.ref }
func (s *stubSession) Capabilities() provider.CapabilitySnapshot { return s.caps }
func (s *stubSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	return nil, nil
}
func (s *stubSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *stubSession) StartTurn(context.Context, provider.StartTurnRequest) (provider.StartTurnResult, error) {
	return provider.StartTurnResult{}, nil
}
func (s *stubSession) Steer(context.Context, provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *stubSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *stubSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *stubSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *stubSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	return provider.CloseSessionResult{}, nil
}

func seqMarkers() func() (render.Marker, error) {
	n := 0
	return func() (render.Marker, error) {
		n++
		return render.Marker(fmt.Sprintf("conduit-memory-%032x", n)), nil
	}
}

func sampleAssignment(rev uint64) provider.AssignmentRef {
	return provider.AssignmentRef{
		ProjectID:    "proj-1",
		RunID:        "run-1",
		AttemptID:    "att-1",
		AssignmentID: "assign-1",
		Revision:     rev,
	}
}

func sampleSession(native provider.NativeContextReport) *stubSession {
	return &stubSession{
		ref:  provider.SessionRef{AdapterSessionID: "adapter-sess-1"},
		caps: provider.CapabilitySnapshot{ProviderName: "fake", NativeContext: native},
	}
}

func TestPreviewContextDerivesReserveAndMandatoryParts(t *testing.T) {
	composer := &stubComposer{
		fn: func(_ context.Context, req compose.Request, _ int) (compose.Composition, error) {
			return compose.Composition{Kind: compose.Composed, Reason: "memory composed", Part: provider.InputPart{Kind: provider.InputContext, Text: "block"}}, nil
		},
	}
	svc := Service{Composer: composer, NewMarker: seqMarkers()}
	caps := provider.CapabilitySnapshot{
		NativeContext: provider.NewNativeContextReport(
			func(provider.NativeContextSource) provider.NativeContextDecision {
				return provider.NativeContextDecision{Kind: provider.NativeContextPossible, Reason: "unproven"}
			},
			provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsUnknown, Reason: "not recorded"},
		),
	}
	res, err := svc.PreviewContext(context.Background(), caps, PreviewRequest{
		ProjectID:         "proj-1",
		AttemptID:         "att-1",
		WorkspaceDir:      "/tmp/ws",
		ExplicitRecordIDs: []string{"rec-1"},
		Query:             "architecture",
		Parts: []provider.InputPart{
			{Kind: provider.InputInstruction, Text: "123456"},
			{Kind: provider.InputArtifactRef, URI: "file:///a"},
		},
		Budget: BudgetInput{
			ModelLimitKnown: true,
			ModelLimit:      8000,
			HistoryTokens:   500,
			ExtraMandatory:  []memory.MandatoryItem{{ID: "system", Tokens: 200}},
		},
	})
	if err != nil {
		t.Fatalf("PreviewContext error = %v", err)
	}
	if res.Composition.Kind != compose.Composed || !res.NativeReserveApplied {
		t.Fatalf("PreviewResult = %+v", res)
	}
	if res.NativeContext.ProtectedPathsState() != provider.ProtectedPathsUnknown {
		t.Fatalf("ProtectedPathsState = %q", res.NativeContext.ProtectedPathsState())
	}
	if len(composer.calls) != 1 {
		t.Fatalf("compose calls = %d, want 1", len(composer.calls))
	}
	gotReq := composer.calls[0]
	if !gotReq.NativeContextPossible || gotReq.ProjectID != "proj-1" || gotReq.AttemptID != "att-1" || gotReq.Snapshot != "/tmp/ws" {
		t.Fatalf("compose request = %+v", gotReq)
	}
	if len(gotReq.OtherMandatory) != 3 || gotReq.OtherMandatory[0].Tokens != 2 || gotReq.OtherMandatory[1].Tokens != 3 || gotReq.OtherMandatory[2].ID != "system" {
		t.Fatalf("OtherMandatory = %+v", gotReq.OtherMandatory)
	}
}

func TestStartTurnRecomposeLoopSucceedsWithFreshMarker(t *testing.T) {
	composer := &stubComposer{
		fn: func(_ context.Context, req compose.Request, call int) (compose.Composition, error) {
			return compose.Composition{
				Kind:   compose.Composed,
				Reason: fmt.Sprintf("composed-%d", call),
				Part:   provider.InputPart{Kind: provider.InputContext, Text: string(req.Marker)},
			}, nil
		},
	}
	dispatcher := &stubDispatcher{
		startFn: func(_ context.Context, _ provider.Session, cmd domainexec.Command, call int) (dispatch.Result, error) {
			if call == 1 {
				return dispatch.Result{
					Kind:   dispatch.ResultIntentRefused,
					Reason: "record changed",
					Intent: domainexec.IntentDecision{Kind: domainexec.IntentRecompose, Reason: "record changed"},
				}, nil
			}
			return dispatch.Result{
				Kind:        dispatch.ResultDispatched,
				Reason:      "dispatched",
				IntentState: domainexec.StateAccepted,
			}, nil
		},
	}
	svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
	res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID:  "intent-1",
		SessionID: sessions.ID("sess-1"),
		Current:   sampleAssignment(1),
		Parts:     []provider.InputPart{{Kind: provider.InputInstruction, Text: "implement feature"}},
		Memory:    MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
	})
	if err != nil {
		t.Fatalf("StartTurn error = %v", err)
	}
	if res.Kind != ResultDispatched || res.ComposeAttempts != 2 {
		t.Fatalf("result = %+v", res)
	}
	if len(composer.calls) != 2 || composer.calls[0].Marker == composer.calls[1].Marker {
		t.Fatalf("expected two distinct markers, got %+v", composer.calls)
	}
	if dispatcher.startCalls[1].Session.AdapterSessionID != "adapter-sess-1" {
		t.Fatalf("session ref not populated from session: %+v", dispatcher.startCalls[1].Session)
	}
}

func TestStartTurnRecomposeExhaustedStopsWithoutFurtherDispatch(t *testing.T) {
	composer := &stubComposer{
		fn: func(_ context.Context, _ compose.Request, _ int) (compose.Composition, error) {
			return compose.Composition{Kind: compose.Composed, Reason: "ok"}, nil
		},
	}
	dispatcher := &stubDispatcher{
		startFn: func(_ context.Context, _ provider.Session, _ domainexec.Command, _ int) (dispatch.Result, error) {
			return dispatch.Result{
				Kind:   dispatch.ResultIntentRefused,
				Reason: "record changed",
				Intent: domainexec.IntentDecision{Kind: domainexec.IntentRecompose, Reason: "record changed"},
			}, nil
		},
	}
	svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
	res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID:  "intent-exhaust",
		SessionID: "sess-1",
		Current:   sampleAssignment(1),
		Parts:     []provider.InputPart{{Kind: provider.InputInstruction, Text: "task"}},
		Memory:    MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
	})
	if err != nil {
		t.Fatalf("StartTurn error = %v", err)
	}
	if res.Kind != ResultRecomposeExhausted || res.ComposeAttempts != DefaultMaxRecomposeAttempts {
		t.Fatalf("result = %+v", res)
	}
	if len(composer.calls) != DefaultMaxRecomposeAttempts || len(dispatcher.startCalls) != DefaultMaxRecomposeAttempts {
		t.Fatalf("calls compose=%d dispatch=%d, want %d", len(composer.calls), len(dispatcher.startCalls), DefaultMaxRecomposeAttempts)
	}
}

func TestStartTurnCompositionBlockedNeverCallsDispatcher(t *testing.T) {
	composer := &stubComposer{
		fn: func(_ context.Context, _ compose.Request, _ int) (compose.Composition, error) {
			return compose.Composition{Kind: compose.BlockedExplicitNotFound, Reason: "linked record missing"}, nil
		},
	}
	dispatcher := &stubDispatcher{
		startFn: func(_ context.Context, _ provider.Session, _ domainexec.Command, _ int) (dispatch.Result, error) {
			t.Fatal("dispatcher must not be called when composition blocks")
			return dispatch.Result{}, nil
		},
	}
	svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
	res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID:  "intent-blocked",
		SessionID: "sess-1",
		Current:   sampleAssignment(1),
		Parts:     []provider.InputPart{{Kind: provider.InputInstruction, Text: "task"}},
		Memory:    MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws", ExplicitRecordIDs: []string{"missing"}},
	})
	if err != nil {
		t.Fatalf("StartTurn error = %v", err)
	}
	if res.Kind != ResultCompositionBlocked || res.Composition.Kind != compose.BlockedExplicitNotFound || res.ComposeAttempts != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(dispatcher.startCalls) != 0 {
		t.Fatalf("dispatcher calls = %d, want 0", len(dispatcher.startCalls))
	}
}

func TestRepeatedIntentWithLookupSkipsComposeAndUsesStoredMemory(t *testing.T) {
	composer := &stubComposer{
		fn: func(_ context.Context, _ compose.Request, _ int) (compose.Composition, error) {
			t.Fatal("composer must not run for an already-recorded intent")
			return compose.Composition{}, nil
		},
	}
	dispatcher := &stubDispatcher{
		startFn: func(_ context.Context, _ provider.Session, cmd domainexec.Command, _ int) (dispatch.Result, error) {
			if cmd.Memory.Kind != domainexec.MemoryInputStored {
				t.Fatalf("memory kind = %q, want stored", cmd.Memory.Kind)
			}
			return dispatch.Result{Kind: dispatch.ResultRecordedOutcome, Reason: "already settled"}, nil
		},
	}
	lookup := &stubIntentLookup{found: true, item: domainexec.ExistingIntent{HasManifest: true}}
	svc := Service{Composer: composer, Dispatcher: dispatcher, Intents: lookup, NewMarker: seqMarkers()}
	res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID:  "intent-repeat",
		SessionID: "sess-1",
		Current:   sampleAssignment(1),
		Parts:     []provider.InputPart{{Kind: provider.InputInstruction, Text: "task"}},
		Memory:    MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
	})
	if err != nil {
		t.Fatalf("StartTurn error = %v", err)
	}
	if res.Kind != ResultRecordedOutcome || !res.UsedStoredManifest || res.ComposeAttempts != 0 {
		t.Fatalf("result = %+v", res)
	}
	if len(lookup.calls) != 1 || lookup.calls[0] != "intent-repeat" {
		t.Fatalf("lookup calls = %+v", lookup.calls)
	}
}

func TestSteerDispatchesWithComposedMemoryAndPreservesDispatchErrors(t *testing.T) {
	settlementErr := &dispatch.SettlementError{Commit: dispatch.CommitNotCommitted, Err: errors.New("db busy")}
	composer := &stubComposer{
		fn: func(_ context.Context, _ compose.Request, _ int) (compose.Composition, error) {
			return compose.Composition{Kind: compose.ComposedEmpty, Reason: "no memory item was admitted"}, nil
		},
	}
	dispatcher := &stubDispatcher{
		steerFn: func(_ context.Context, _ provider.Session, cmd domainexec.Command, _ int) (dispatch.Result, error) {
			if cmd.Kind != domainexec.IntentSteer || cmd.New.Revision != 2 || cmd.ExpectedTurn.AdapterTurnID != "turn-1" {
				t.Fatalf("unexpected steer command: %+v", cmd)
			}
			return dispatch.Result{}, settlementErr
		},
	}
	svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
	res, err := svc.Steer(context.Background(), sampleSession(provider.NativeContextReport{}), SteerRequest{
		IntentID:     "steer-1",
		SessionID:    "sess-1",
		Current:      sampleAssignment(1),
		New:          sampleAssignment(2),
		ExpectedTurn: provider.TurnRef{AdapterTurnID: "turn-1"},
		Mode:         provider.DeliverActiveTurn,
		Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "adjust scope"}},
		Memory:       MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
	})
	if !errors.Is(err, dispatch.ErrSettlementFailed) {
		t.Fatalf("err = %v, want SettlementError", err)
	}
	var gotSettlement *dispatch.SettlementError
	if !errors.As(err, &gotSettlement) || gotSettlement.Commit != dispatch.CommitNotCommitted {
		t.Fatalf("errors.As SettlementError failed: %v", err)
	}
	if res.ComposeAttempts != 1 || res.Composition.Kind != compose.ComposedEmpty {
		t.Fatalf("result = %+v", res)
	}
}

func TestValidationAndCancellationGuards(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	svc := Service{
		Composer: &stubComposer{fn: func(context.Context, compose.Request, int) (compose.Composition, error) {
			t.Fatal("must not compose when cancelled")
			return compose.Composition{}, nil
		}},
		Dispatcher: &stubDispatcher{startFn: func(context.Context, provider.Session, domainexec.Command, int) (dispatch.Result, error) {
			t.Fatal("must not dispatch when cancelled")
			return dispatch.Result{}, nil
		}},
	}
	if _, err := svc.StartTurn(ctx, sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID: "i1", SessionID: "s1", Current: sampleAssignment(1), Memory: MemoryOptions{Mode: MemoryModeCompose},
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled StartTurn err = %v, want context.Canceled", err)
	}
	if _, err := svc.StartTurn(context.Background(), nil, StartTurnRequest{}); !errors.Is(err, ErrNilSession) {
		t.Fatalf("nil session err = %v, want ErrNilSession", err)
	}
	if _, err := (Service{}).StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{}); !errors.Is(err, ErrMissingPort) {
		t.Fatalf("missing dispatcher err = %v, want ErrMissingPort", err)
	}
	if _, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID: "i2", SessionID: "s1", Current: sampleAssignment(1), Memory: MemoryOptions{Mode: MemoryMode("invalid")},
	}); !errors.Is(err, ErrInvalidMemoryMode) {
		t.Fatalf("invalid memory mode err = %v, want ErrInvalidMemoryMode", err)
	}
	if _, err := (Service{Dispatcher: svc.Dispatcher}).StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
		IntentID: "i3", SessionID: "s1", Current: sampleAssignment(1), Memory: MemoryOptions{Mode: MemoryModeCompose},
	}); !errors.Is(err, ErrMissingPort) {
		t.Fatalf("missing composer err = %v, want ErrMissingPort", err)
	}
	if _, err := (Service{}).PreviewContext(context.Background(), provider.CapabilitySnapshot{}, PreviewRequest{}); !errors.Is(err, ErrMissingPort) {
		t.Fatalf("preview missing composer err = %v, want ErrMissingPort", err)
	}
}

func TestValidateCommandRunsBeforeIO(t *testing.T) {
	lookup := &stubIntentLookup{}
	composer := &stubComposer{fn: func(context.Context, compose.Request, int) (compose.Composition, error) {
		t.Fatal("composer must not run for invalid command")
		return compose.Composition{}, nil
	}}
	dispatcher := &stubDispatcher{startFn: func(context.Context, provider.Session, domainexec.Command, int) (dispatch.Result, error) {
		t.Fatal("dispatcher must not run for invalid command")
		return dispatch.Result{}, nil
	}}
	svc := Service{Composer: composer, Dispatcher: dispatcher, Intents: lookup, NewMarker: seqMarkers()}

	badCases := []struct {
		name string
		req  StartTurnRequest
	}{
		{
			name: "missing project id with compose mode",
			req: StartTurnRequest{
				IntentID: "i1", SessionID: "s1",
				Current: provider.AssignmentRef{RunID: "r1", AttemptID: "a1", AssignmentID: "as1", Revision: 1},
				Memory:  MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
			},
		},
		{
			name: "missing intent id",
			req: StartTurnRequest{
				SessionID: "s1", Current: sampleAssignment(1),
				Memory: MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
			},
		},
		{
			name: "context part forbidden in command parts",
			req: StartTurnRequest{
				IntentID: "i2", SessionID: "s1", Current: sampleAssignment(1),
				Parts:  []provider.InputPart{{Kind: provider.InputContext, Text: "forged"}},
				Memory: MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
			},
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), tc.req)
			if !errors.Is(err, domainexec.ErrInvalidCommand) {
				t.Fatalf("err = %v, want ErrInvalidCommand", err)
			}
			if len(lookup.calls) != 0 || len(composer.calls) != 0 || len(dispatcher.startCalls) != 0 {
				t.Fatalf("unexpected I/O calls: lookup=%d compose=%d dispatch=%d", len(lookup.calls), len(composer.calls), len(dispatcher.startCalls))
			}
		})
	}
}

func TestUsedStoredManifestAccuracyAndMemoryModes(t *testing.T) {
	t.Run("MemoryModeNone dispatches without compose or stored flag", func(t *testing.T) {
		dispatcher := &stubDispatcher{startFn: func(_ context.Context, _ provider.Session, cmd domainexec.Command, _ int) (dispatch.Result, error) {
			if cmd.Memory.Kind != domainexec.MemoryInputNone {
				t.Fatalf("memory kind = %q, want none", cmd.Memory.Kind)
			}
			return dispatch.Result{Kind: dispatch.ResultDispatched, Reason: "sent"}, nil
		}}
		svc := Service{Dispatcher: dispatcher}
		res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
			IntentID: "i-none", SessionID: "s1", Current: sampleAssignment(1),
			Memory: MemoryOptions{Mode: MemoryModeNone},
		})
		if err != nil || res.Kind != ResultDispatched || res.UsedStoredManifest || res.ComposeAttempts != 0 {
			t.Fatalf("result = %+v err=%v", res, err)
		}
	})

	for _, tc := range []struct {
		name     string
		dispRes  dispatch.Result
		dispErr  error
		wantUsed bool
	}{
		{"intent refused (stored not found)", dispatch.Result{Kind: dispatch.ResultIntentRefused, Intent: domainexec.IntentDecision{Kind: domainexec.IntentStoredNotFound}}, nil, false},
		{"intent refused (stored without manifest)", dispatch.Result{Kind: dispatch.ResultIntentRefused, Intent: domainexec.IntentDecision{Kind: domainexec.IntentStoredWithoutManifest}}, nil, false},
		{"intent refused (id conflict)", dispatch.Result{Kind: dispatch.ResultIntentRefused, Intent: domainexec.IntentDecision{Kind: domainexec.IntentIDConflict}}, nil, false},
		{"dispatch error", dispatch.Result{}, errors.New("storage failed"), false},
		{"recorded outcome", dispatch.Result{Kind: dispatch.ResultRecordedOutcome}, nil, true},
		{"delivery unknown", dispatch.Result{Kind: dispatch.ResultDeliveryUnknown}, nil, true},
		{"invalidated", dispatch.Result{Kind: dispatch.ResultInvalidated}, nil, true},
		{"diverged recorded outcome preserves error and flag", dispatch.Result{Kind: dispatch.ResultRecordedOutcome, IntentState: domainexec.StateDiverged}, dispatch.ErrSessionBindingDiverged, true},
	} {
		t.Run("MemoryModeStored "+tc.name, func(t *testing.T) {
			dispatcher := &stubDispatcher{startFn: func(_ context.Context, _ provider.Session, cmd domainexec.Command, _ int) (dispatch.Result, error) {
				if cmd.Memory.Kind != domainexec.MemoryInputStored {
					t.Fatalf("memory kind = %q, want stored", cmd.Memory.Kind)
				}
				return tc.dispRes, tc.dispErr
			}}
			svc := Service{Dispatcher: dispatcher}
			res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
				IntentID: "i-stored", SessionID: "s1", Current: sampleAssignment(1),
				Memory: MemoryOptions{Mode: MemoryModeStored},
			})
			if !errors.Is(err, tc.dispErr) {
				t.Fatalf("err = %v, want %v", err, tc.dispErr)
			}
			if res.UsedStoredManifest != tc.wantUsed {
				t.Fatalf("UsedStoredManifest = %v, want %v (res=%+v)", res.UsedStoredManifest, tc.wantUsed, res)
			}
		})
	}
}

func TestComposeMarkerFailureAndCancellationBetweenComposeAndDispatch(t *testing.T) {
	t.Run("marker error keeps ComposeAttempts zero", func(t *testing.T) {
		markerErr := errors.New("entropy unavailable")
		svc := Service{
			Composer:   &stubComposer{},
			Dispatcher: &stubDispatcher{},
			NewMarker:  func() (render.Marker, error) { return "", markerErr },
		}
		res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), StartTurnRequest{
			IntentID: "i-marker", SessionID: "s1", Current: sampleAssignment(1),
			Memory: MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
		})
		if !errors.Is(err, markerErr) || res.ComposeAttempts != 0 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})

	t.Run("cancellation between compose and dispatch stops before send", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		composer := &stubComposer{fn: func(context.Context, compose.Request, int) (compose.Composition, error) {
			cancel()
			return compose.Composition{Kind: compose.Composed, Reason: "ok"}, nil
		}}
		dispatcher := &stubDispatcher{startFn: func(context.Context, provider.Session, domainexec.Command, int) (dispatch.Result, error) {
			t.Fatal("dispatcher must not run after cancellation")
			return dispatch.Result{}, nil
		}}
		svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
		res, err := svc.StartTurn(ctx, sampleSession(provider.NativeContextReport{}), StartTurnRequest{
			IntentID: "i-cancel-mid", SessionID: "s1", Current: sampleAssignment(1),
			Memory: MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
		})
		if !errors.Is(err, context.Canceled) || res.ComposeAttempts != 1 || res.Composition.Kind != compose.Composed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})

	t.Run("ObservationError and ResultManifestRefused propagate intact", func(t *testing.T) {
		obsErr := &dispatch.ObservationError{Reason: "clock zero"}
		composer := &stubComposer{fn: func(context.Context, compose.Request, int) (compose.Composition, error) {
			return compose.Composition{Kind: compose.Composed, Reason: "ok"}, nil
		}}
		dispatcher := &stubDispatcher{startFn: func(_ context.Context, _ provider.Session, _ domainexec.Command, call int) (dispatch.Result, error) {
			if call == 1 {
				return dispatch.Result{}, obsErr
			}
			return dispatch.Result{Kind: dispatch.ResultManifestRefused, Reason: "payload_too_large"}, nil
		}}
		svc := Service{Composer: composer, Dispatcher: dispatcher, NewMarker: seqMarkers()}
		req := StartTurnRequest{
			IntentID: "i-obs", SessionID: "s1", Current: sampleAssignment(1),
			Memory: MemoryOptions{Mode: MemoryModeCompose, WorkspaceDir: "/tmp/ws"},
		}
		_, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), req)
		var gotObs *dispatch.ObservationError
		if !errors.As(err, &gotObs) || !errors.Is(err, dispatch.ErrObservationNotRecorded) {
			t.Fatalf("err = %v, want ObservationError", err)
		}
		res, err := svc.StartTurn(context.Background(), sampleSession(provider.NativeContextReport{}), req)
		if err != nil || res.Kind != ResultManifestRefused {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})
}
