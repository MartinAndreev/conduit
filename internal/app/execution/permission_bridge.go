package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// DefaultPermissionWaitTimeout bounds how long an interactive mid-turn
// permission request waits for a human click before failing closed with deny.
const DefaultPermissionWaitTimeout = 5 * time.Minute

// ErrPermissionNotWaiting reports a decision on a request that no longer waits.
var ErrPermissionNotWaiting = errors.New("the bot is no longer waiting for this permission; nothing was allowed")

// PermissionApprovals is the narrow consumer port satisfied by
// internal/app/approvals.Service for permission cards.
type PermissionApprovals interface {
	RequestApproval(ctx context.Context, req domainmcp.ApprovalRequest) (domainmcp.ApprovalPending, error)
	ExpireApproval(ctx context.Context, approvalID string) error
}

// AutoApproveChecker evaluates whether a harness permission request matches a
// user-configured project/bot auto-approve pattern rule.
type AutoApproveChecker interface {
	CheckAutoApprove(projectID, botID, scopeKind, resource string) (matched bool, rulePattern string)
}

// AutoApproveAuditNotifier posts a compact durable audit notice to chat when a
// harness permission request is automatically approved by a project rule.
type AutoApproveAuditNotifier interface {
	PublishApprovalCard(ctx context.Context, projectID, threadID, conversationID, content string) (string, string, error)
}

// PermissionBridge connects a live harness permission request to Conduit's
// approval cards: it shows a card, waits for the human and answers the harness.
type PermissionBridge struct {
	Approvals           PermissionApprovals
	AutoApprove         AutoApproveChecker
	AutoApproveNotifier AutoApproveAuditNotifier
	WaitTimeout         time.Duration
	Redactor            redaction.Redactor
	NewID               func(prefix string) (string, error)
	Now                 func() time.Time

	mu      sync.Mutex
	waiters map[string]chan provider.PermissionDecision
}

// NewPermissionBridge constructs a PermissionBridge wired to approvals.
func NewPermissionBridge(approvals PermissionApprovals) *PermissionBridge {
	return &PermissionBridge{
		Approvals:   approvals,
		WaitTimeout: DefaultPermissionWaitTimeout,
		Redactor:    redaction.Policy{},
		NewID:       id.New,
		Now:         time.Now,
		waiters:     make(map[string]chan provider.PermissionDecision),
	}
}

type harnessPermissionArgs struct {
	SessionID    string `json:"session_id"`
	PermissionID string `json:"permission_id"`
	ScopeKind    string `json:"scope_kind,omitempty"`
	Resource     string `json:"resource,omitempty"`
}

// ResolveApproval delivers a human decision to the request waiting on
// approvalID and reports whether one was still waiting.
func (b *PermissionBridge) ResolveApproval(approvalID string, allow bool) bool {
	decision := provider.PermissionDenyOnce
	if allow {
		decision = provider.PermissionAllowOnce
	}
	waiting := false
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		ch, ok := b.waiters[approvalID]
		if !ok {
			return nil
		}
		// Delivered together with the removal, so stopWaiting sees either the
		// decision or a waiter that nobody can resolve any more.
		delete(b.waiters, approvalID)
		ch <- decision
		waiting = true
		return nil
	})
	return waiting
}

// ApprovalActionExecutor returns the executor behind the Approve button of a
// permission card.
func (b *PermissionBridge) ApprovalActionExecutor() domainapprovals.ActionExecutor {
	return permissionApprovalExecutor{bridge: b}
}

type permissionApprovalExecutor struct {
	bridge *PermissionBridge
}

func (e permissionApprovalExecutor) ExecuteApprovedAction(_ context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
	if !e.bridge.ResolveApproval(card.ID, true) {
		return domainapprovals.ActionExecutionResult{}, ErrPermissionNotWaiting
	}
	return domainapprovals.ActionExecutionResult{Summary: "Permission granted to running harness session."}, nil
}

// HandlePermissionRequest shows a card for ev, waits for the human and answers
// the harness. No answer in time, or the end of ctx, denies the request and
// closes the card. An error means that no card was shown; the harness still got
// a denial.
func (b *PermissionBridge) HandlePermissionRequest(
	ctx context.Context,
	session provider.Session,
	meta RunTurnRequest,
	ev provider.PermissionRequestedEvent,
) error {
	decision := provider.PermissionDenyOnce
	defer func() { respondPermission(session, ev.PermissionID, decision) }()

	approvalID, err := b.NewID("apr")
	if err != nil {
		return err
	}

	// Evaluate per-project / per-bot pattern auto-approve rules before blocking
	// on a human approval card.
	if b.AutoApprove != nil && strings.TrimSpace(meta.ProjectID) != "" {
		redactedResource := b.Redactor.Redact(strings.TrimSpace(ev.Scope.Resource)).Text
		if matched, rulePattern := b.AutoApprove.CheckAutoApprove(
			strings.TrimSpace(meta.ProjectID),
			strings.TrimSpace(meta.BotID),
			string(ev.Scope.Kind),
			redactedResource,
		); matched {
			decision = provider.PermissionAllowOnce
			if b.AutoApproveNotifier != nil && strings.TrimSpace(meta.ThreadID) != "" {
				summary := domainapprovals.SanitizeInlineDisplay(
					domainapprovals.HarnessPermissionSummary(string(ev.Scope.Kind), redactedResource),
				)
				notice := fmt.Sprintf(
					"[Approval Auto-Approved: %s] %s (auto-approved by rule: %s | bot: @%s)",
					approvalID,
					summary,
					domainapprovals.SanitizeInlineDisplay(rulePattern),
					strings.TrimPrefix(strings.TrimSpace(meta.BotID), "@"),
				)
				notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), permissionResponseTimeout)
				_, _, _ = b.AutoApproveNotifier.PublishApprovalCard(
					notifyCtx,
					strings.TrimSpace(meta.ProjectID),
					strings.TrimSpace(meta.ThreadID),
					strings.TrimSpace(meta.ConversationID),
					notice,
				)
				cancel()
			}
			return nil
		}
	}

	request, err := b.approvalRequest(approvalID, session, meta, ev)
	if err != nil {
		return err
	}
	answer := b.startWaiting(approvalID)
	if _, err := b.Approvals.RequestApproval(ctx, request); err != nil {
		b.stopWaiting(approvalID, answer)
		return fmt.Errorf("create approval card: %w", err)
	}

	timer := time.NewTimer(b.WaitTimeout)
	defer timer.Stop()
	select {
	case decision = <-answer:
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}
	if late, answered := b.stopWaiting(approvalID, answer); answered {
		decision = late
		return nil
	}
	b.expireCard(approvalID)
	return nil
}

func (b *PermissionBridge) approvalRequest(approvalID string, session provider.Session, meta RunTurnRequest, ev provider.PermissionRequestedEvent) (domainmcp.ApprovalRequest, error) {
	// The card is stored and posted to the chat, so secrets go before anything
	// is derived from the arguments.
	argsJSON, err := json.Marshal(harnessPermissionArgs{
		SessionID:    string(session.Ref().AdapterSessionID),
		PermissionID: string(ev.PermissionID),
		ScopeKind:    string(ev.Scope.Kind),
		Resource:     b.Redactor.Redact(strings.TrimSpace(ev.Scope.Resource)).Text,
	})
	if err != nil {
		return domainmcp.ApprovalRequest{}, err
	}
	projectID, threadID, botID := strings.TrimSpace(meta.ProjectID), strings.TrimSpace(meta.ThreadID), strings.TrimSpace(meta.BotID)
	if projectID == "" {
		projectID = globalHomeProjectID // The home chat and private chats belong to no project.
	}
	args := string(argsJSON)
	now := b.Now().UTC()
	return domainmcp.ApprovalRequest{
		ApprovalID:        approvalID,
		ProjectID:         projectID,
		ThreadID:          threadID,
		ConversationID:    strings.TrimSpace(meta.ConversationID),
		BotID:             botID,
		ToolName:          domainapprovals.ToolHarnessPermission,
		CanonicalArgsJSON: args,
		BindingHash:       domainmcp.ComputeApprovalBindingHash(domainapprovals.ToolHarnessPermission, args, projectID, threadID, botID),
		AgentRationale:    domainapprovals.TruncateUTF8Bytes(strings.TrimSpace(ev.Rationale), domainapprovals.MaxSummaryBytes/2),
		CreatedAt:         now,
		ExpiresAt:         now.Add(b.WaitTimeout),
	}, nil
}

func (b *PermissionBridge) startWaiting(approvalID string) chan provider.PermissionDecision {
	answer := make(chan provider.PermissionDecision, 1)
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.waiters[approvalID] = answer
		return nil
	})
	return answer
}

// stopWaiting returns the decision that arrived just before waiting ended.
func (b *PermissionBridge) stopWaiting(approvalID string, answer chan provider.PermissionDecision) (decision provider.PermissionDecision, answered bool) {
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		delete(b.waiters, approvalID)
		return nil
	})
	select {
	case decision = <-answer:
		return decision, true
	default:
		return "", false
	}
}

func (b *PermissionBridge) expireCard(approvalID string) {
	ctx, cancel := context.WithTimeout(context.Background(), permissionResponseTimeout)
	defer cancel()
	// If this fails, the card still ends by its own ExpiresAt.
	_ = b.Approvals.ExpireApproval(ctx, approvalID)
}
