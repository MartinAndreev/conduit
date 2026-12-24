package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// ToolHarnessPermission is the reserved approval tool name used when bridging a
// live harness PermissionRequestedEvent into Conduit's 1-click Approval Card flow.
const ToolHarnessPermission = domainmcp.ToolName("conduit_harness_permission")

// DefaultPermissionWaitTimeout bounds how long an interactive mid-turn
// permission request waits for a human click before failing closed with deny.
const DefaultPermissionWaitTimeout = 5 * time.Minute

// PermissionApprovalCreator is the narrow consumer port satisfied by
// internal/app/approvals.Service for publishing 1-click Approval Cards.
type PermissionApprovalCreator interface {
	RequestApproval(ctx context.Context, req domainmcp.ApprovalRequest) (domainmcp.ApprovalPending, error)
}

// PermissionBridge connects live provider.PermissionRequestedEvent emissions
// from a running harness turn to Conduit's 1-click Approval Card flow.
// Clicking Approve or Dismiss resolves the waiting channel immediately and
// delivers session.RespondPermission(PermissionAllowOnce | PermissionDenyOnce)
// back to the paused harness process.
type PermissionBridge struct {
	Approvals   PermissionApprovalCreator
	WaitTimeout time.Duration

	mu            sync.Mutex
	waiters       map[string]chan provider.PermissionDecision
	earlyResolved map[string]provider.PermissionDecision
}

// NewPermissionBridge constructs a PermissionBridge wired to approvals.
func NewPermissionBridge(approvals PermissionApprovalCreator) *PermissionBridge {
	return &PermissionBridge{
		Approvals:     approvals,
		WaitTimeout:   DefaultPermissionWaitTimeout,
		waiters:       make(map[string]chan provider.PermissionDecision),
		earlyResolved: make(map[string]provider.PermissionDecision),
	}
}

type harnessPermissionArgs struct {
	SessionID    string `json:"session_id"`
	PermissionID string `json:"permission_id"`
	ScopeKind    string `json:"scope_kind,omitempty"`
	Resource     string `json:"resource,omitempty"`
	Rationale    string `json:"rationale,omitempty"`
}

// ResolveApproval delivers a human approval/dismissal decision to any in-flight
// harness permission request waiting on approvalID. Returns true if a waiter
// was active and received the decision.
func (b *PermissionBridge) ResolveApproval(approvalID string, allow bool) bool {
	if b == nil {
		return false
	}
	id := strings.TrimSpace(approvalID)
	if id == "" {
		return false
	}
	dec := provider.PermissionDenyOnce
	if allow {
		dec = provider.PermissionAllowOnce
	}
	var ch chan provider.PermissionDecision
	recordedEarly := false
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		ch = b.waiters[id]
		if ch != nil {
			delete(b.waiters, id)
			return nil
		}
		if b.earlyResolved == nil {
			b.earlyResolved = make(map[string]provider.PermissionDecision)
		}
		b.earlyResolved[id] = dec
		recordedEarly = true
		return nil
	})
	if ch == nil {
		return recordedEarly
	}
	select {
	case ch <- dec:
		return true
	default:
		return false
	}
}

// ApprovalActionExecutor returns a domainapprovals.ActionExecutor for
// ToolHarnessPermission so clicking Approve on a mid-turn permission card
// immediately unblocks the paused harness session.
func (b *PermissionBridge) ApprovalActionExecutor() domainapprovals.ActionExecutor {
	return permissionApprovalExecutor{bridge: b}
}

type permissionApprovalExecutor struct {
	bridge *PermissionBridge
}

func (e permissionApprovalExecutor) ExecuteApprovedAction(_ context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
	if e.bridge.ResolveApproval(card.ID, true) {
		return domainapprovals.ActionExecutionResult{
			Summary: "Permission granted to running harness session.",
		}, nil
	}
	return domainapprovals.ActionExecutionResult{
		Summary: "Harness permission request already completed or expired.",
	}, nil
}

// HandlePermissionRequest publishes a 1-click Approval Card for ev, waits for
// human resolution (or context cancellation / timeout), and responds to the
// live harness session via session.RespondPermission.
func (b *PermissionBridge) HandlePermissionRequest(
	ctx context.Context,
	session provider.Session,
	meta RunTurnRequest,
	ev provider.PermissionRequestedEvent,
) {
	if b == nil || session == nil {
		return
	}
	decision := provider.PermissionDenyOnce
	defer func() {
		respCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = session.RespondPermission(respCtx, provider.PermissionResponse{
			RequestID:    provider.RequestID("perm-" + string(ev.PermissionID)),
			Session:      session.Ref(),
			PermissionID: ev.PermissionID,
			Decision:     decision,
		})
	}()

	if b.Approvals == nil {
		return
	}

	args := harnessPermissionArgs{
		SessionID:    string(session.Ref().AdapterSessionID),
		PermissionID: string(ev.PermissionID),
		ScopeKind:    string(ev.Scope.Kind),
		Resource:     strings.TrimSpace(ev.Scope.Resource),
		Rationale:    strings.TrimSpace(ev.Rationale),
	}
	argsJSON, err := json.Marshal(args)
	if err != nil {
		return
	}
	sum := sha256.Sum256(argsJSON)
	summary := "Allow harness action"
	if args.ScopeKind != "" && args.Resource != "" {
		summary = fmt.Sprintf("Allow %s: %s", args.ScopeKind, args.Resource)
	} else if args.Resource != "" {
		summary = fmt.Sprintf("Allow %s", args.Resource)
	} else if args.ScopeKind != "" {
		summary = fmt.Sprintf("Allow %s", args.ScopeKind)
	}

	rationale := summary
	if args.Rationale != "" && args.Rationale != summary {
		rationale = summary + " — " + args.Rationale
	}

	pending, err := b.Approvals.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         strings.TrimSpace(meta.ProjectID),
		ThreadID:          strings.TrimSpace(meta.ThreadID),
		BotID:             strings.TrimSpace(meta.BotID),
		ToolName:          ToolHarnessPermission,
		CanonicalArgsJSON: string(argsJSON),
		BindingHash:       hex.EncodeToString(sum[:]),
		AgentRationale:    rationale,
	})
	if err != nil || strings.TrimSpace(pending.ApprovalID) == "" {
		return
	}

	ch := make(chan provider.PermissionDecision, 1)
	alreadyResolved := false
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if dec, ok := b.earlyResolved[pending.ApprovalID]; ok {
			delete(b.earlyResolved, pending.ApprovalID)
			decision = dec
			alreadyResolved = true
			return nil
		}
		if b.waiters == nil {
			b.waiters = make(map[string]chan provider.PermissionDecision)
		}
		b.waiters[pending.ApprovalID] = ch
		return nil
	})
	if alreadyResolved {
		return
	}
	defer func() {
		_ = lockscope.WithMutexLock(&b.mu, func() error {
			delete(b.waiters, pending.ApprovalID)
			delete(b.earlyResolved, pending.ApprovalID)
			return nil
		})
	}()

	timeout := b.WaitTimeout
	if timeout <= 0 {
		timeout = DefaultPermissionWaitTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case dec := <-ch:
		decision = dec
	case <-ctx.Done():
		decision = provider.PermissionDenyOnce
	case <-timer.C:
		decision = provider.PermissionDenyOnce
	}
}
