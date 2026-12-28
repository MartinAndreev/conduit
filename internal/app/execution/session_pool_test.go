package execution_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

// warmSession is a harness session that finishes every turn it starts on one
// long-lived event stream, the way a pooled process does.
type warmSession struct {
	scriptedSession
	t       *testing.T
	stream  *sliceEventStream
	receipt func(provider.SteerRequest) provider.DeliveryReceipt
}

func (s *warmSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	return s.stream, nil
}

func (s *warmSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	s.startCalls++
	turnID := provider.AdapterTurnID(fmt.Sprintf("turn-%d", s.startCalls))
	seq := uint64(s.startCalls * 10)
	s.stream.events = append(s.stream.events,
		makeEvent(s.t, seq, turnID, provider.AssistantTextEvent{
			Phase:  provider.AssistantFinal,
			Update: provider.TextSegmentUpdate{ItemID: provider.ItemID(turnID), SegmentID: "text", Text: "done", Mode: provider.UpdateSnapshot, Version: 1},
		}),
		makeEvent(s.t, seq+1, turnID, provider.TurnStateEvent{Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed"}),
	)
	return provider.StartTurnResult{
		Turn:              provider.TurnRef{AdapterTurnID: turnID},
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}

func (s *warmSession) Steer(_ context.Context, req provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return s.receipt(req), nil
}

type warmProvider struct {
	open     func() *warmSession
	sessions []*warmSession
}

func (p *warmProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{}, nil
}

func (p *warmProvider) OpenSession(context.Context, provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	s := p.open()
	p.sessions = append(p.sessions, s)
	return provider.OpenSessionResult{Session: s}, nil
}

func nativeSteerReceipt(req provider.SteerRequest) provider.DeliveryReceipt {
	return provider.DeliveryReceipt{
		RequestID:     req.RequestID,
		MessageID:     req.MessageID,
		Disposition:   provider.DeliveryTransportAccepted,
		Receipt:       provider.ReceiptNativeKnown,
		Targeting:     provider.TargetNativeTurnID,
		DispatchedFor: provider.Some(req.NewAssignment),
	}
}

// Every message after the first one in a conversation runs on the pooled
// session, so its command must match the revision the real store holds.
func TestWarmSessionAnswersEveryMessage(t *testing.T) {
	tests := []struct {
		name string
		// receipt answers a Steer sent during the second turn; nil sends none.
		receipt   func(provider.SteerRequest) provider.DeliveryReceipt
		wantSteer bool
		wantOpens int
	}{
		{name: "no steer", wantOpens: 1},
		{name: "advanced steer", receipt: nativeSteerReceipt, wantSteer: true, wantOpens: 1},
		{
			name:      "steer with an unknown outcome",
			receipt:   func(provider.SteerRequest) provider.DeliveryReceipt { return provider.DeliveryReceipt{} },
			wantSteer: true,
			wantOpens: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()

			prov := &warmProvider{}
			prov.open = func() *warmSession {
				return &warmSession{
					scriptedSession: scriptedSession{
						ref: provider.SessionRef{AdapterSessionID: "adapter-sess-1"},
						caps: provider.CapabilitySnapshot{
							ProviderName: "fake", AdapterVersion: "fake/1", HarnessVersion: "1.0.0",
							Items: []provider.CapabilityObservation{{Capability: provider.CapabilitySteerActiveTurn, Support: provider.SupportSupported}},
						},
					},
					t: t, stream: &sliceEventStream{}, receipt: tc.receipt,
				}
			}
			runner := newTestRunner(t, store, memoryinfra.NewWorkspaceSnapshots(nil), time.Now().UTC())
			runner.SessionPool = appexec.NewSessionPool(time.Minute)
			key := appexec.SessionPoolKey{ConversationID: "conv-1", ProjectID: "proj-1", BotID: "coder"}
			workspace := initWorkspace(t)

			steered := false
			for message := 1; message <= 4; message++ {
				res, err := runner.RunTurn(ctx, prov, appexec.RunTurnRequest{
					ProjectID:    "proj-1",
					WorkspaceDir: workspace,
					Model:        provider.ModelSelection{ModelID: "m"},
					Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "hello"}},
					Memory:       appexec.MemoryOptions{Mode: appexec.MemoryModeNone},
					PoolKey:      &key,
					OnEvent: func(provider.ProviderEvent) {
						if message != 2 || steered || tc.receipt == nil {
							return
						}
						steered = true
						_, attempted, err := runner.SessionPool.TrySteerActive(ctx, runner.Dispatch, "conv-1", "coder",
							[]provider.InputPart{{Kind: provider.InputInstruction, Text: "also this"}})
						if !attempted || err != nil {
							t.Errorf("steer attempted=%v err=%v", attempted, err)
						}
					},
				})
				if err != nil {
					t.Fatalf("message %d: %v", message, err)
				}
				if res.Dispatch.Kind != appexec.ResultDispatched || !res.Report.Complete() {
					t.Fatalf("message %d got no answer: %s %s", message, res.Dispatch.Kind, res.Dispatch.Reason)
				}
			}
			if steered != tc.wantSteer || len(prov.sessions) != tc.wantOpens {
				t.Fatalf("steered=%v opened=%d, want %v and %d", steered, len(prov.sessions), tc.wantSteer, tc.wantOpens)
			}
		})
	}
}
