// Package approvals composes Conduit's durable 1-click approval card and
// Notifications application procedures. It implements mcptools.ApprovalGate so
// approval-gated MCP calls create durable pending cards, notify the user in
// both chat and Notifications, and execute external side effects at most once
// upon human approval (idempotent across reconnects and concurrent clicks).
package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/approvals/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

const (
	EventApprovalCreated     = "approval.created"
	EventApprovalUpdated     = "approval.updated"
	EventNotificationCreated = "notification.created"
	EventNotificationUpdated = "notification.updated"
)

// Service exposes durable approval-card and notification procedures.
type Service struct {
	Store       domain.Store
	Executor    domain.ActionExecutor
	ChatCards   domain.ChatCardPublisher
	Redactor    redaction.Redactor
	Now         func() time.Time
	NewID       func(prefix string) (string, error)
	PublishLive func(kind string, payload any)
	OnDismissed func(card domain.ApprovalCard)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID(prefix string) (string, error) {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	return id.New(prefix)
}

func (s *Service) redactor() redaction.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	return redaction.Policy{}
}

func (s *Service) emit(kind string, payload any) {
	if s.PublishLive != nil {
		s.PublishLive(kind, payload)
	}
}

// HasConnector reports whether the configured approval executor has a concrete
// connector registered for toolName.
func (s *Service) HasConnector(toolName domainmcp.ToolName) bool {
	if s == nil || s.Executor == nil {
		return false
	}
	if inspector, ok := s.Executor.(interface{ HasConnector(domainmcp.ToolName) bool }); ok {
		return inspector.HasConnector(toolName)
	}
	return true
}

// RegisteredTools returns the approval tool names backed by a connector when
// the configured executor exposes registry introspection.
func (s *Service) RegisteredTools() []domainmcp.ToolName {
	if s == nil || s.Executor == nil {
		return nil
	}
	if inspector, ok := s.Executor.(interface{ RegisteredTools() []domainmcp.ToolName }); ok {
		return inspector.RegisteredTools()
	}
	return nil
}

// RequestApproval implements mcptools.ApprovalGate. It validates the hash-bound
// request, persists a pending approval card + action_required notification
// atomically, posts a card notice to the thread's group chat, emits live WS
// events, and returns ApprovalPending without executing the external effect.
func (s *Service) RequestApproval(ctx context.Context, req domainmcp.ApprovalRequest) (domainmcp.ApprovalPending, error) {
	if s.Store == nil {
		return domainmcp.ApprovalPending{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	now := s.now()
	createdAt := req.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	expiresAt := req.ExpiresAt.UTC()
	if expiresAt.IsZero() {
		expiresAt = createdAt.Add(domain.DefaultApprovalTTL)
	}

	red := s.redactor()
	redRationale := red.Redact(strings.TrimSpace(req.AgentRationale))
	summary := domain.BuildOwnerCardSummary(req.ToolName, req.CanonicalArgsJSON)
	if owner := domain.SanitizeInlineDisplay(req.OwnerSummary); owner != "" {
		summary = domain.TruncateUTF8Bytes(owner, domain.MaxSummaryBytes)
	}

	dec := rules.DecideApprovalCreation(rules.ApprovalCreationFacts{
		ProjectID:         strings.TrimSpace(req.ProjectID),
		ThreadID:          strings.TrimSpace(req.ThreadID),
		BotID:             strings.TrimSpace(req.BotID),
		ToolName:          req.ToolName,
		CanonicalArgsJSON: req.CanonicalArgsJSON,
		BindingHash:       strings.TrimSpace(req.BindingHash),
		Summary:           summary,
		AgentRationale:    redRationale.Text,
		CreatedAt:         createdAt,
		ExpiresAt:         expiresAt,
	})
	switch dec.Kind {
	case rules.CreateForbiddenTool:
		return domainmcp.ApprovalPending{}, fmt.Errorf("%w: %s", domain.ErrForbiddenTool, dec.Reason)
	case rules.CreateInvalidFacts:
		return domainmcp.ApprovalPending{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}

	approvalID := strings.TrimSpace(req.ApprovalID)
	if approvalID == "" {
		generated, err := s.newID("apr")
		if err != nil {
			return domainmcp.ApprovalPending{}, err
		}
		approvalID = generated
	}
	notifID, err := s.newID("ntf")
	if err != nil {
		return domainmcp.ApprovalPending{}, err
	}

	card := domain.ApprovalCard{
		ID:                     approvalID,
		LeaseID:                string(req.LeaseID),
		ProjectID:              strings.TrimSpace(req.ProjectID),
		ThreadID:               strings.TrimSpace(req.ThreadID),
		BotID:                  strings.TrimSpace(req.BotID),
		ToolName:               req.ToolName,
		CanonicalArgsJSON:      req.CanonicalArgsJSON,
		BindingHash:            strings.TrimSpace(req.BindingHash),
		Summary:                summary,
		AgentRationale:         redRationale.Text,
		Status:                 domain.StatusPending,
		RedactionPolicyVersion: redRationale.PolicyVersion,
		Version:                1,
		CreatedAt:              createdAt,
		UpdatedAt:              createdAt,
		ExpiresAt:              expiresAt,
	}
	notif := &domain.Notification{
		ID:         notifID,
		ProjectID:  card.ProjectID,
		ThreadID:   card.ThreadID,
		Kind:       domain.NotificationApprovalPending,
		Severity:   domain.SeverityActionRequired,
		Title:      domain.TruncateUTF8Bytes("Approval required: "+card.Summary, domain.MaxTitleBytes),
		Body:       domain.TruncateUTF8Bytes(fmt.Sprintf("%s requested %s (%s)", card.BotID, card.ToolName, card.Summary), domain.MaxBodyBytes),
		ApprovalID: card.ID,
		CreatedAt:  createdAt,
	}

	savedCard, savedNotif, err := s.Store.CreateApproval(ctx, card, notif)
	if err != nil {
		return domainmcp.ApprovalPending{}, err
	}

	if conversationID := strings.TrimSpace(req.ConversationID); s.ChatCards != nil && savedCard.ProjectID != "" && (savedCard.ThreadID != "" || conversationID != "") {
		if convID, msgID, pubErr := s.ChatCards.PublishApprovalCard(ctx, savedCard.ProjectID, savedCard.ThreadID, conversationID, domain.RenderChatCardNotice(savedCard)); pubErr == nil && convID != "" && msgID != "" {
			if attachErr := s.Store.AttachChatMessage(ctx, savedCard.ID, convID, msgID); attachErr == nil {
				savedCard.ConversationID = convID
				savedCard.ChatMessageID = msgID
			}
		}
	}

	s.emit(EventApprovalCreated, savedCard)
	if savedNotif != nil {
		s.emit(EventNotificationCreated, *savedNotif)
	}

	return domainmcp.ApprovalPending{
		ApprovalID:  savedCard.ID,
		Status:      "pending_approval",
		BindingHash: savedCard.BindingHash,
		ExpiresAt:   savedCard.ExpiresAt,
		Summary:     savedCard.Summary,
	}, nil
}

// ApproveRequest resolves one pending approval card via 1-click Approve.
type ApproveRequest struct {
	ApprovalID          string `json:"approval_id"`
	ActorID             string `json:"actor_id,omitempty"`
	ExpectedBindingHash string `json:"expected_binding_hash,omitempty"`
	ExpectedVersion     int64  `json:"expected_version,omitempty"`
	IdempotencyKey      string `json:"idempotency_key,omitempty"`
}

// DismissRequest dismisses one pending approval card via 1-click Dismiss.
type DismissRequest struct {
	ApprovalID          string `json:"approval_id"`
	ActorID             string `json:"actor_id,omitempty"`
	Reason              string `json:"reason,omitempty"`
	ExpectedBindingHash string `json:"expected_binding_hash,omitempty"`
	ExpectedVersion     int64  `json:"expected_version,omitempty"`
}

// ResolveResult reports the outcome of Approve or Dismiss.
type ResolveResult struct {
	Card       domain.ApprovalCard       `json:"card"`
	Decision   domain.ResolutionDecision `json:"decision"`
	Idempotent bool                      `json:"idempotent"`
	Executed   bool                      `json:"executed"`
}

// Approve executes one human 1-click approval with strict reconnect and
// concurrency idempotency:
//  1. Load card and evaluate DecideApprovalResolution.
//  2. If already approved-side, return Idempotent=true without re-executing.
//  3. Atomically CAS `pending -> executing` in Turso before any external effect.
//     If another request won the CAS race, reload and replay idempotently.
//  4. Invoke ActionExecutor outside any transaction/lock.
//  5. Persist final outcome (`executed`, `connector_unavailable`, or `failed`),
//     mark pending notifications read, publish resolution notice + WS events.
func (s *Service) Approve(ctx context.Context, req ApproveRequest) (ResolveResult, error) {
	if s.Store == nil {
		return ResolveResult{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	approvalID := strings.TrimSpace(req.ApprovalID)
	if approvalID == "" {
		return ResolveResult{}, fmt.Errorf("%w: approval_id is required", domain.ErrInvalidRequest)
	}
	actor := strings.TrimSpace(req.ActorID)
	if actor == "" {
		actor = "human"
	}

	card, found, err := s.Store.GetApproval(ctx, approvalID)
	if err != nil {
		return ResolveResult{}, err
	}
	if !found {
		return ResolveResult{}, fmt.Errorf("%w: approval %q", domain.ErrNotFound, approvalID)
	}

	now := s.now()
	dec := rules.DecideApprovalResolution(rules.ApprovalResolutionFacts{
		Action:              domain.ActionApprove,
		Now:                 now,
		StoredStatus:        card.Status,
		StoredBindingHash:   card.BindingHash,
		StoredVersion:       card.Version,
		ExpiresAt:           card.ExpiresAt,
		ExpectedBindingHash: strings.TrimSpace(req.ExpectedBindingHash),
		ExpectedVersion:     req.ExpectedVersion,
	})

	switch dec.Kind {
	case rules.ResolveIdempotentReplay:
		return ResolveResult{Card: card, Decision: dec, Idempotent: true}, nil
	case rules.ResolveExpired:
		expiredCard := s.persistExpiredIfPending(ctx, card, now)
		return ResolveResult{Card: expiredCard, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrExpired, dec.Reason)
	case rules.ResolveHashMismatch:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrBindingMismatch, dec.Reason)
	case rules.ResolveConflict:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrConflict, dec.Reason)
	case rules.ResolveInvalidFacts:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	case rules.ResolveApproveExecute:
	}

	claimed, ok, err := s.Store.TransitionApproval(ctx, domain.TransitionRequest{
		ID:              card.ID,
		ExpectedVersion: card.Version,
		NewStatus:       domain.StatusExecuting,
		DecidedBy:       actor,
		DecidedAt:       &now,
		IdempotencyKey:  strings.TrimSpace(req.IdempotencyKey),
		UpdatedAt:       now,
	})
	if err != nil {
		return ResolveResult{}, err
	}
	if !ok {
		return s.reconcileConcurrentResolution(ctx, card.ID, domain.ActionApprove, req.ExpectedBindingHash)
	}
	s.emit(EventApprovalUpdated, claimed)

	return s.executeClaimedApproval(ctx, claimed, dec)
}

func (s *Service) executeClaimedApproval(ctx context.Context, claimed domain.ApprovalCard, dec domain.ResolutionDecision) (ResolveResult, error) {
	var (
		execRes domain.ActionExecutionResult
		execErr error
	)
	if s.Executor == nil {
		execErr = fmt.Errorf("%w: no external action executor configured for %s", domain.ErrConnectorUnavailable, claimed.ToolName)
	} else {
		execRes, execErr = s.Executor.ExecuteApprovedAction(ctx, claimed)
	}

	finishedAt := s.now()
	red := s.redactor()
	transition := domain.TransitionRequest{
		ID:              claimed.ID,
		ExpectedVersion: claimed.Version,
		DecidedBy:       claimed.DecidedBy,
		DecidedAt:       claimed.DecidedAt,
		IdempotencyKey:  claimed.IdempotencyKey,
		UpdatedAt:       finishedAt,
		ExecutedAt:      &finishedAt,
	}

	switch {
	case execErr == nil:
		transition.NewStatus = domain.StatusExecuted
		outJSON := strings.TrimSpace(execRes.OutputJSON)
		if outJSON == "" {
			encoded, _ := json.Marshal(map[string]any{"summary": execRes.Summary, "status": "ok"})
			outJSON = string(encoded)
		}
		transition.ExecutionResultJSON = domain.TruncateUTF8Bytes(red.Redact(outJSON).Text, domain.MaxResultJSONBytes)
	case errors.Is(execErr, domain.ErrConnectorUnavailable):
		transition.NewStatus = domain.StatusConnectorUnavailable
		transition.ErrorCode = "connector_unavailable"
		transition.ErrorMessage = domain.TruncateUTF8Bytes(red.Redact(execErr.Error()).Text, domain.MaxSummaryBytes)
	default:
		transition.NewStatus = domain.StatusFailed
		transition.ErrorCode = "execution_failed"
		transition.ErrorMessage = domain.TruncateUTF8Bytes(red.Redact(execErr.Error()).Text, domain.MaxSummaryBytes)
	}

	// Use WithoutCancel so a client disconnect mid-execution never loses the
	// recorded external execution outcome in Turso.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	finalCard, ok, err := s.Store.TransitionApproval(persistCtx, transition)
	if err != nil {
		return ResolveResult{Card: claimed, Decision: dec, Executed: true}, err
	}
	if !ok {
		if latest, found, gerr := s.Store.GetApproval(persistCtx, claimed.ID); gerr == nil && found {
			finalCard = latest
		} else {
			finalCard = claimed
		}
	}

	_ = s.Store.MarkApprovalNotificationsRead(persistCtx, finalCard.ID, finishedAt)
	s.emit(EventApprovalUpdated, finalCard)
	s.publishResolutionEffects(persistCtx, finalCard, finishedAt)

	return ResolveResult{
		Card:     finalCard,
		Decision: dec,
		Executed: true,
	}, nil
}

// Dismiss transitions one pending approval card to StatusDismissed.
// Repeated Dismiss calls on an already-dismissed card replay idempotently.
func (s *Service) Dismiss(ctx context.Context, req DismissRequest) (ResolveResult, error) {
	if s.Store == nil {
		return ResolveResult{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	approvalID := strings.TrimSpace(req.ApprovalID)
	if approvalID == "" {
		return ResolveResult{}, fmt.Errorf("%w: approval_id is required", domain.ErrInvalidRequest)
	}
	actor := strings.TrimSpace(req.ActorID)
	if actor == "" {
		actor = "human"
	}

	card, found, err := s.Store.GetApproval(ctx, approvalID)
	if err != nil {
		return ResolveResult{}, err
	}
	if !found {
		return ResolveResult{}, fmt.Errorf("%w: approval %q", domain.ErrNotFound, approvalID)
	}

	now := s.now()
	dec := rules.DecideApprovalResolution(rules.ApprovalResolutionFacts{
		Action:              domain.ActionDismiss,
		Now:                 now,
		StoredStatus:        card.Status,
		StoredBindingHash:   card.BindingHash,
		StoredVersion:       card.Version,
		ExpiresAt:           card.ExpiresAt,
		ExpectedBindingHash: strings.TrimSpace(req.ExpectedBindingHash),
		ExpectedVersion:     req.ExpectedVersion,
	})

	switch dec.Kind {
	case rules.ResolveIdempotentReplay:
		return ResolveResult{Card: card, Decision: dec, Idempotent: true}, nil
	case rules.ResolveExpired:
		expiredCard := s.persistExpiredIfPending(ctx, card, now)
		return ResolveResult{Card: expiredCard, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrExpired, dec.Reason)
	case rules.ResolveHashMismatch:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrBindingMismatch, dec.Reason)
	case rules.ResolveConflict:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrConflict, dec.Reason)
	case rules.ResolveInvalidFacts:
		return ResolveResult{Card: card, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	case rules.ResolveDismiss:
	}

	reason := domain.TruncateUTF8Bytes(s.redactor().Redact(strings.TrimSpace(req.Reason)).Text, domain.MaxSummaryBytes)
	updated, ok, err := s.Store.TransitionApproval(ctx, domain.TransitionRequest{
		ID:              card.ID,
		ExpectedVersion: card.Version,
		NewStatus:       domain.StatusDismissed,
		DecidedBy:       actor,
		DecidedAt:       &now,
		DismissReason:   reason,
		UpdatedAt:       now,
	})
	if err != nil {
		return ResolveResult{}, err
	}
	if !ok {
		return s.reconcileConcurrentResolution(ctx, card.ID, domain.ActionDismiss, req.ExpectedBindingHash)
	}

	_ = s.Store.MarkApprovalNotificationsRead(ctx, updated.ID, now)
	s.emit(EventApprovalUpdated, updated)
	s.publishResolutionEffects(ctx, updated, now)
	if s.OnDismissed != nil {
		s.OnDismissed(updated)
	}

	return ResolveResult{Card: updated, Decision: dec}, nil
}

func (s *Service) reconcileConcurrentResolution(ctx context.Context, approvalID string, action domain.ResolutionAction, expectedHash string) (ResolveResult, error) {
	latest, found, err := s.Store.GetApproval(ctx, approvalID)
	if err != nil {
		return ResolveResult{}, err
	}
	if !found {
		return ResolveResult{}, fmt.Errorf("%w: approval %q", domain.ErrNotFound, approvalID)
	}
	dec := rules.DecideApprovalResolution(rules.ApprovalResolutionFacts{
		Action:              action,
		Now:                 s.now(),
		StoredStatus:        latest.Status,
		StoredBindingHash:   latest.BindingHash,
		StoredVersion:       latest.Version,
		ExpiresAt:           latest.ExpiresAt,
		ExpectedBindingHash: strings.TrimSpace(expectedHash),
	})
	if dec.Kind == rules.ResolveIdempotentReplay {
		return ResolveResult{Card: latest, Decision: dec, Idempotent: true}, nil
	}
	if dec.Kind == rules.ResolveExpired {
		return ResolveResult{Card: latest, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrExpired, dec.Reason)
	}
	return ResolveResult{Card: latest, Decision: dec}, fmt.Errorf("%w: %s", domain.ErrConflict, dec.Reason)
}

// ExpireApproval closes a card whose requester stopped waiting. A card that
// already has a decision stays as it is.
func (s *Service) ExpireApproval(ctx context.Context, approvalID string) error {
	card, err := s.GetApproval(ctx, approvalID)
	if err != nil {
		return err
	}
	now := s.now()
	expired := s.persistExpiredIfPending(ctx, card, now)
	if card.Status == domain.StatusPending && expired.Status == domain.StatusExpired {
		s.publishResolutionEffects(ctx, expired, now)
	}
	return nil
}

func (s *Service) persistExpiredIfPending(ctx context.Context, card domain.ApprovalCard, now time.Time) domain.ApprovalCard {
	if card.Status != domain.StatusPending {
		return card
	}
	updated, ok, err := s.Store.TransitionApproval(ctx, domain.TransitionRequest{
		ID:              card.ID,
		ExpectedVersion: card.Version,
		NewStatus:       domain.StatusExpired,
		UpdatedAt:       now,
	})
	if err == nil && ok {
		_ = s.Store.MarkApprovalNotificationsRead(ctx, updated.ID, now)
		s.emit(EventApprovalUpdated, updated)
		return updated
	}
	return card
}

func (s *Service) publishResolutionEffects(ctx context.Context, card domain.ApprovalCard, now time.Time) {
	if s.ChatCards != nil && card.ProjectID != "" && (card.ThreadID != "" || card.ConversationID != "") {
		_, _, _ = s.ChatCards.PublishApprovalCard(ctx, card.ProjectID, card.ThreadID, card.ConversationID, domain.RenderResolutionChatNotice(card))
	}
	notifID, err := s.newID("ntf")
	if err != nil {
		return
	}
	severity := domain.SeverityInfo
	if card.Status == domain.StatusFailed || card.Status == domain.StatusConnectorUnavailable {
		severity = domain.SeverityWarning
	}
	saved, err := s.Store.CreateNotification(ctx, domain.Notification{
		ID:             notifID,
		ProjectID:      card.ProjectID,
		ThreadID:       card.ThreadID,
		ConversationID: card.ConversationID,
		Kind:           domain.NotificationApprovalResolved,
		Severity:       severity,
		Title:          domain.TruncateUTF8Bytes(fmt.Sprintf("Approval %s: %s", card.Status, card.Summary), domain.MaxTitleBytes),
		Body:           domain.TruncateUTF8Bytes(domain.RenderResolutionChatNotice(card), domain.MaxBodyBytes),
		ApprovalID:     card.ID,
		CreatedAt:      now,
	})
	if err == nil {
		s.emit(EventNotificationCreated, saved)
	}
}

// GetApproval returns one durable approval card by ID.
func (s *Service) GetApproval(ctx context.Context, id string) (domain.ApprovalCard, error) {
	if s.Store == nil {
		return domain.ApprovalCard{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	card, found, err := s.Store.GetApproval(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.ApprovalCard{}, err
	}
	if !found {
		return domain.ApprovalCard{}, fmt.Errorf("%w: approval %q", domain.ErrNotFound, id)
	}
	return card, nil
}

// ListApprovals returns durable approval cards matching filter (HTTP snapshot
// recovery endpoint per spec 014 D4).
func (s *Service) ListApprovals(ctx context.Context, filter domain.ApprovalFilter) ([]domain.ApprovalCard, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	return s.Store.ListApprovals(ctx, filter)
}

// CreateNotification records a durable notification (e.g. from deferred tasks
// or loop-guard pauses) and emits notification.created on the live WS bus.
func (s *Service) CreateNotification(ctx context.Context, notif domain.Notification) (domain.Notification, error) {
	if s.Store == nil {
		return domain.Notification{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	if !rules.ValidNotificationKind(notif.Kind) {
		return domain.Notification{}, fmt.Errorf("%w: invalid notification kind %q", domain.ErrInvalidRequest, notif.Kind)
	}
	if notif.Severity == "" {
		notif.Severity = domain.SeverityInfo
	}
	if !rules.ValidNotificationSeverity(notif.Severity) {
		return domain.Notification{}, fmt.Errorf("%w: invalid notification severity %q", domain.ErrInvalidRequest, notif.Severity)
	}
	red := s.redactor()
	notif.Title = domain.TruncateUTF8Bytes(red.Redact(strings.TrimSpace(notif.Title)).Text, domain.MaxTitleBytes)
	notif.Body = domain.TruncateUTF8Bytes(red.Redact(strings.TrimSpace(notif.Body)).Text, domain.MaxBodyBytes)
	if notif.Title == "" || notif.Body == "" {
		return domain.Notification{}, fmt.Errorf("%w: notification title and body are required", domain.ErrInvalidRequest)
	}
	if notif.ID == "" {
		nid, err := s.newID("ntf")
		if err != nil {
			return domain.Notification{}, err
		}
		notif.ID = nid
	}
	if notif.CreatedAt.IsZero() {
		notif.CreatedAt = s.now()
	}
	saved, err := s.Store.CreateNotification(ctx, notif)
	if err != nil {
		return domain.Notification{}, err
	}
	s.emit(EventNotificationCreated, saved)
	return saved, nil
}

// ListNotifications returns durable notifications matching filter (HTTP snapshot
// recovery endpoint per spec 014 D4).
func (s *Service) ListNotifications(ctx context.Context, filter domain.NotificationFilter) ([]domain.Notification, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	return s.Store.ListNotifications(ctx, filter)
}

// MarkNotificationRead marks one notification read and emits notification.updated.
func (s *Service) MarkNotificationRead(ctx context.Context, id string) (domain.Notification, error) {
	if s.Store == nil {
		return domain.Notification{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	updated, err := s.Store.MarkNotificationRead(ctx, strings.TrimSpace(id), s.now())
	if err != nil {
		return domain.Notification{}, err
	}
	s.emit(EventNotificationUpdated, updated)
	return updated, nil
}

// DismissNotification dismisses one notification and emits notification.updated.
func (s *Service) DismissNotification(ctx context.Context, id string) (domain.Notification, error) {
	if s.Store == nil {
		return domain.Notification{}, fmt.Errorf("%w: approvals store is not configured", domain.ErrInvalidRequest)
	}
	updated, err := s.Store.DismissNotification(ctx, strings.TrimSpace(id), s.now())
	if err != nil {
		return domain.Notification{}, err
	}
	s.emit(EventNotificationUpdated, updated)
	return updated, nil
}
