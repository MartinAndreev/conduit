package execution

import (
	"context"
	"slices"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// permissionResponseTimeout bounds delivering one answer to the harness.
const permissionResponseTimeout = 5 * time.Second

// DeniedPermission is one harness request that was refused without asking.
type DeniedPermission struct {
	Summary string
	Reason  string
}

// turnPermissions owns the permission requests of one turn. Every request gets
// an answer, and Finish leaves no request waiting after the turn.
type turnPermissions struct {
	ctx      context.Context
	cancel   context.CancelFunc
	bridge   *PermissionBridge
	session  provider.Session
	req      RunTurnRequest
	handling PermissionHandlingDecision

	inFlight sync.WaitGroup
	mu       sync.Mutex
	denied   []DeniedPermission
}

func (r Runner) newTurnPermissions(ctx context.Context, session provider.Session, req RunTurnRequest, writable bool) *turnPermissions {
	turnCtx, cancel := context.WithCancel(ctx)
	return &turnPermissions{
		ctx: turnCtx, cancel: cancel, bridge: r.PermissionBridge, session: session, req: req,
		handling: DecidePermissionHandling(PermissionHandlingFacts{
			Writable: writable, Unattended: req.Unattended, CanAskHuman: r.PermissionBridge != nil,
		}),
	}
}

// Handle answers ev without blocking the event stream.
func (t *turnPermissions) Handle(ev provider.PermissionRequestedEvent) {
	t.inFlight.Go(func() {
		reason := t.handling.Reason
		if t.handling.Kind == PermissionAskHuman {
			err := t.bridge.HandlePermissionRequest(t.ctx, t.session, t.req, ev)
			if err == nil || t.ctx.Err() != nil {
				return
			}
			reason = "the approval card could not be shown: " + err.Error()
		} else {
			respondPermission(t.session, ev.PermissionID, provider.PermissionDenyOnce)
		}
		t.note(DeniedPermission{
			Summary: domainapprovals.HarnessPermissionSummary(string(ev.Scope.Kind), ev.Scope.Resource),
			Reason:  reason,
		})
	})
}

// NoteAdapterDenial records a request that the adapter refused on its own.
func (t *turnPermissions) NoteAdapterDenial(ev provider.ProtocolWarningEvent) {
	if ev.Code == provider.WarningPermissionAutoRejected || ev.Code == provider.WarningPermissionAutoCancelled {
		t.note(DeniedPermission{Summary: ev.Detail.Text})
	}
}

func (t *turnPermissions) note(denied DeniedPermission) {
	_ = lockscope.WithMutexLock(&t.mu, func() error {
		t.denied = append(t.denied, denied)
		return nil
	})
}

// Finish ends open requests with a denial, waits for their answers and returns
// everything that was refused without a human decision.
func (t *turnPermissions) Finish() []DeniedPermission {
	t.cancel()
	t.inFlight.Wait()
	var denied []DeniedPermission
	_ = lockscope.WithMutexLock(&t.mu, func() error {
		denied = slices.Clone(t.denied)
		return nil
	})
	return denied
}

func respondPermission(session provider.Session, id provider.PermissionID, decision provider.PermissionDecision) {
	ctx, cancel := context.WithTimeout(context.Background(), permissionResponseTimeout)
	defer cancel()
	// A failed delivery means the session is gone; the turn reports that itself.
	_, _ = session.RespondPermission(ctx, provider.PermissionResponse{
		RequestID:    provider.RequestID("perm-" + string(id)),
		Session:      session.Ref(),
		PermissionID: id,
		Decision:     decision,
	})
}
