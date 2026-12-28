package turso

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Approvals returns the durable approval-card and notifications persistence port.
func (s *Store) Approvals() approvals.Store { return approvalsStore{db: s.db} }

var _ approvals.Store = approvalsStore{}

type approvalsStore struct{ db *sql.DB }

func (s approvalsStore) CreateApproval(ctx context.Context, card approvals.ApprovalCard, notif *approvals.Notification) (approvals.ApprovalCard, *approvals.Notification, error) {
	card.CreatedAt = card.CreatedAt.UTC()
	card.UpdatedAt = card.UpdatedAt.UTC()
	card.ExpiresAt = card.ExpiresAt.UTC()
	if card.Version < 1 {
		card.Version = 1
	}
	var savedNotif *approvals.Notification
	if notif != nil {
		cp := *notif
		cp.CreatedAt = cp.CreatedAt.UTC()
		savedNotif = &cp
	}

	err := withImmediateWrite(ctx, s.db, "create approval request", func(conn *sql.Conn) error {
		t := table.ApprovalRequests
		row := model.ApprovalRequests{
			ID:                     card.ID,
			LeaseID:                optionalStringPtr(card.LeaseID),
			ProjectID:              card.ProjectID,
			ThreadID:               optionalStringPtr(card.ThreadID),
			ConversationID:         optionalStringPtr(card.ConversationID),
			ChatMessageID:          optionalStringPtr(card.ChatMessageID),
			BotID:                  card.BotID,
			ToolName:               string(card.ToolName),
			CanonicalArgsJSON:      card.CanonicalArgsJSON,
			BindingHash:            card.BindingHash,
			Summary:                card.Summary,
			AgentRationale:         optionalStringPtr(card.AgentRationale),
			Status:                 string(card.Status),
			DecidedBy:              optionalStringPtr(card.DecidedBy),
			DecidedAt:              optionalTimePtr(card.DecidedAt),
			DismissReason:          optionalStringPtr(card.DismissReason),
			ExecutionResultJSON:    optionalStringPtr(card.ExecutionResultJSON),
			ErrorCode:              optionalStringPtr(card.ErrorCode),
			ErrorMessage:           optionalStringPtr(card.ErrorMessage),
			IdempotencyKey:         optionalStringPtr(card.IdempotencyKey),
			RedactionPolicyVersion: card.RedactionPolicyVersion,
			Version:                card.Version,
			CreatedAt:              formatStoredTime(card.CreatedAt),
			UpdatedAt:              formatStoredTime(card.UpdatedAt),
			ExpiresAt:              formatStoredTime(card.ExpiresAt),
			ExecutedAt:             optionalTimePtr(card.ExecutedAt),
		}
		if err := execStatement(ctx, conn, "insert approval request", t.INSERT(t.AllColumns).MODEL(row)); err != nil {
			return err
		}
		if savedNotif != nil {
			nt := table.Notifications
			nrow := model.Notifications{
				ID:             savedNotif.ID,
				ProjectID:      optionalStringPtr(savedNotif.ProjectID),
				ThreadID:       optionalStringPtr(savedNotif.ThreadID),
				ConversationID: optionalStringPtr(savedNotif.ConversationID),
				Kind:           string(savedNotif.Kind),
				Severity:       string(savedNotif.Severity),
				Title:          savedNotif.Title,
				Body:           savedNotif.Body,
				ApprovalID:     optionalStringPtr(savedNotif.ApprovalID),
				DeferredTaskID: optionalStringPtr(savedNotif.DeferredTaskID),
				ReadAt:         optionalTimePtr(savedNotif.ReadAt),
				DismissedAt:    optionalTimePtr(savedNotif.DismissedAt),
				CreatedAt:      formatStoredTime(savedNotif.CreatedAt),
			}
			if err := execStatement(ctx, conn, "insert approval notification", nt.INSERT(nt.AllColumns).MODEL(nrow)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return approvals.ApprovalCard{}, nil, err
	}
	return card, savedNotif, nil
}

func approvalColumns(t *table.ApprovalRequestsTable) []jet.Projection {
	return []jet.Projection{
		t.ID, t.LeaseID, t.ProjectID, t.ThreadID, t.ConversationID, t.ChatMessageID,
		t.BotID, t.ToolName, t.CanonicalArgsJSON, t.BindingHash, t.Summary, t.AgentRationale,
		t.Status, t.DecidedBy, t.DecidedAt, t.DismissReason, t.ExecutionResultJSON,
		t.ErrorCode, t.ErrorMessage, t.IdempotencyKey, t.RedactionPolicyVersion,
		t.Version, t.CreatedAt, t.UpdatedAt, t.ExpiresAt, t.ExecutedAt,
	}
}

func scanApprovalCard(scan func(dest ...any) error) (approvals.ApprovalCard, error) {
	var (
		c                                               approvals.ApprovalCard
		leaseID, threadID, convID, chatMsgID, rationale sql.NullString
		toolName, status                                string
		decidedBy, decidedAt, dismissReason             sql.NullString
		execRes, errCode, errMsg, idemKey               sql.NullString
		createdAt, updatedAt, expiresAt                 string
		executedAt                                      sql.NullString
	)
	if err := scan(
		&c.ID, &leaseID, &c.ProjectID, &threadID, &convID, &chatMsgID,
		&c.BotID, &toolName, &c.CanonicalArgsJSON, &c.BindingHash, &c.Summary, &rationale,
		&status, &decidedBy, &decidedAt, &dismissReason, &execRes,
		&errCode, &errMsg, &idemKey, &c.RedactionPolicyVersion,
		&c.Version, &createdAt, &updatedAt, &expiresAt, &executedAt,
	); err != nil {
		return approvals.ApprovalCard{}, err
	}
	c.LeaseID = leaseID.String
	c.ThreadID = threadID.String
	c.ConversationID = convID.String
	c.ChatMessageID = chatMsgID.String
	c.ToolName = domainmcp.ToolName(toolName)
	c.AgentRationale = rationale.String
	c.Status = approvals.Status(status)
	c.DecidedBy = decidedBy.String
	c.DismissReason = dismissReason.String
	c.ExecutionResultJSON = execRes.String
	c.ErrorCode = errCode.String
	c.ErrorMessage = errMsg.String
	c.IdempotencyKey = idemKey.String

	var err error
	if c.DecidedAt, err = parseOptionalProjectStateTime(decidedAt, "approval_requests.decided_at"); err != nil {
		return approvals.ApprovalCard{}, err
	}
	if c.CreatedAt, err = parseProjectStateTime(createdAt, "approval_requests.created_at"); err != nil {
		return approvals.ApprovalCard{}, err
	}
	if c.UpdatedAt, err = parseProjectStateTime(updatedAt, "approval_requests.updated_at"); err != nil {
		return approvals.ApprovalCard{}, err
	}
	if c.ExpiresAt, err = parseProjectStateTime(expiresAt, "approval_requests.expires_at"); err != nil {
		return approvals.ApprovalCard{}, err
	}
	if c.ExecutedAt, err = parseOptionalProjectStateTime(executedAt, "approval_requests.executed_at"); err != nil {
		return approvals.ApprovalCard{}, err
	}
	return c, nil
}

func (s approvalsStore) GetApproval(ctx context.Context, id string) (approvals.ApprovalCard, bool, error) {
	t := table.ApprovalRequests
	stmt := selectProjections(approvalColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
	query, args := stmt.Sql()
	row := s.db.QueryRowContext(ctx, query, args...)
	card, err := scanApprovalCard(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return approvals.ApprovalCard{}, false, nil
	}
	if err != nil {
		return approvals.ApprovalCard{}, false, fmt.Errorf("read approval request: %w", err)
	}
	return card, true, nil
}

func (s approvalsStore) ListApprovals(ctx context.Context, filter approvals.ApprovalFilter) ([]approvals.ApprovalCard, error) {
	t := table.ApprovalRequests
	cond := jet.Bool(true)
	if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(pid)))
	}
	if tid := strings.TrimSpace(filter.ThreadID); tid != "" {
		cond = cond.AND(t.ThreadID.EQ(jet.String(tid)))
	}
	if len(filter.Statuses) > 0 {
		exprs := make([]jet.Expression, 0, len(filter.Statuses))
		for _, st := range filter.Statuses {
			exprs = append(exprs, jet.String(string(st)))
		}
		cond = cond.AND(t.Status.IN(exprs...))
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	stmt := selectProjections(approvalColumns(t)).
		FROM(t).
		WHERE(cond).
		ORDER_BY(t.CreatedAt.DESC(), t.ID.DESC()).
		LIMIT(int64(limit))
	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list approval requests: %w", err)
	}
	defer rows.Close()

	var out []approvals.ApprovalCard
	for rows.Next() {
		card, err := scanApprovalCard(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan approval request: %w", err)
		}
		out = append(out, card)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate approval requests: %w", err)
	}
	return out, nil
}

func (s approvalsStore) AttachChatMessage(ctx context.Context, approvalID, conversationID, messageID string) error {
	return withImmediateWrite(ctx, s.db, "attach approval chat message", func(conn *sql.Conn) error {
		t := table.ApprovalRequests
		stmt := t.UPDATE(t.ConversationID, t.ChatMessageID).
			SET(optionalStringPtr(conversationID), optionalStringPtr(messageID)).
			WHERE(t.ID.EQ(jet.String(strings.TrimSpace(approvalID))))
		return execStatement(ctx, conn, "attach approval chat message", stmt)
	})
}

func (s approvalsStore) TransitionApproval(ctx context.Context, req approvals.TransitionRequest) (approvals.ApprovalCard, bool, error) {
	var transitioned bool
	var updated approvals.ApprovalCard
	err := withImmediateWrite(ctx, s.db, "transition approval request", func(conn *sql.Conn) error {
		t := table.ApprovalRequests
		nextVersion := req.ExpectedVersion + 1
		stmt := t.UPDATE(
			t.Status, t.DecidedBy, t.DecidedAt, t.DismissReason,
			t.ExecutionResultJSON, t.ErrorCode, t.ErrorMessage,
			t.IdempotencyKey, t.ExecutedAt, t.Version, t.UpdatedAt,
		).SET(
			string(req.NewStatus),
			optionalStringPtr(req.DecidedBy),
			optionalTimePtr(req.DecidedAt),
			optionalStringPtr(req.DismissReason),
			optionalStringPtr(req.ExecutionResultJSON),
			optionalStringPtr(req.ErrorCode),
			optionalStringPtr(req.ErrorMessage),
			optionalStringPtr(req.IdempotencyKey),
			optionalTimePtr(req.ExecutedAt),
			nextVersion,
			formatStoredTime(req.UpdatedAt.UTC()),
		).WHERE(
			t.ID.EQ(jet.String(strings.TrimSpace(req.ID))).
				AND(t.Version.EQ(jet.Int(req.ExpectedVersion))),
		)
		query, args := stmt.Sql()
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("transition approval request: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("transition approval rows affected: %w", err)
		}
		if affected == 0 {
			return nil
		}
		transitioned = true
		sel := selectProjections(approvalColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(req.ID))))
		selQ, selArgs := sel.Sql()
		card, err := scanApprovalCard(conn.QueryRowContext(ctx, selQ, selArgs...).Scan)
		if err != nil {
			return fmt.Errorf("reload transitioned approval request: %w", err)
		}
		updated = card
		return nil
	})
	if err != nil {
		return approvals.ApprovalCard{}, false, err
	}
	return updated, transitioned, nil
}

func notificationColumns(t *table.NotificationsTable) []jet.Projection {
	return []jet.Projection{
		t.ID, t.ProjectID, t.ThreadID, t.ConversationID, t.Kind, t.Severity,
		t.Title, t.Body, t.ApprovalID, t.DeferredTaskID, t.ReadAt, t.DismissedAt, t.CreatedAt,
	}
}

func scanNotification(scan func(dest ...any) error) (approvals.Notification, error) {
	var (
		n                                           approvals.Notification
		projectID, threadID, convID                 sql.NullString
		kind, severity                              string
		approvalID, deferredID, readAt, dismissedAt sql.NullString
		createdAt                                   string
	)
	if err := scan(
		&n.ID, &projectID, &threadID, &convID, &kind, &severity,
		&n.Title, &n.Body, &approvalID, &deferredID, &readAt, &dismissedAt, &createdAt,
	); err != nil {
		return approvals.Notification{}, err
	}
	n.ProjectID = projectID.String
	n.ThreadID = threadID.String
	n.ConversationID = convID.String
	n.Kind = approvals.NotificationKind(kind)
	n.Severity = approvals.NotificationSeverity(severity)
	n.ApprovalID = approvalID.String
	n.DeferredTaskID = deferredID.String
	var err error
	if n.ReadAt, err = parseOptionalProjectStateTime(readAt, "notifications.read_at"); err != nil {
		return approvals.Notification{}, err
	}
	if n.DismissedAt, err = parseOptionalProjectStateTime(dismissedAt, "notifications.dismissed_at"); err != nil {
		return approvals.Notification{}, err
	}
	if n.CreatedAt, err = parseProjectStateTime(createdAt, "notifications.created_at"); err != nil {
		return approvals.Notification{}, err
	}
	return n, nil
}

func (s approvalsStore) CreateNotification(ctx context.Context, notif approvals.Notification) (approvals.Notification, error) {
	notif.CreatedAt = notif.CreatedAt.UTC()
	err := withImmediateWrite(ctx, s.db, "create notification", func(conn *sql.Conn) error {
		t := table.Notifications
		row := model.Notifications{
			ID:             notif.ID,
			ProjectID:      optionalStringPtr(notif.ProjectID),
			ThreadID:       optionalStringPtr(notif.ThreadID),
			ConversationID: optionalStringPtr(notif.ConversationID),
			Kind:           string(notif.Kind),
			Severity:       string(notif.Severity),
			Title:          notif.Title,
			Body:           notif.Body,
			ApprovalID:     optionalStringPtr(notif.ApprovalID),
			DeferredTaskID: optionalStringPtr(notif.DeferredTaskID),
			ReadAt:         optionalTimePtr(notif.ReadAt),
			DismissedAt:    optionalTimePtr(notif.DismissedAt),
			CreatedAt:      formatStoredTime(notif.CreatedAt),
		}
		return execStatement(ctx, conn, "insert notification", t.INSERT(t.AllColumns).MODEL(row))
	})
	if err != nil {
		return approvals.Notification{}, err
	}
	return notif, nil
}

func (s approvalsStore) GetNotification(ctx context.Context, id string) (approvals.Notification, bool, error) {
	t := table.Notifications
	stmt := selectProjections(notificationColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
	query, args := stmt.Sql()
	n, err := scanNotification(s.db.QueryRowContext(ctx, query, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return approvals.Notification{}, false, nil
	}
	if err != nil {
		return approvals.Notification{}, false, fmt.Errorf("read notification: %w", err)
	}
	return n, true, nil
}

func (s approvalsStore) ListNotifications(ctx context.Context, filter approvals.NotificationFilter) ([]approvals.Notification, error) {
	t := table.Notifications
	cond := jet.Bool(true)
	if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(pid)))
	}
	if tid := strings.TrimSpace(filter.ThreadID); tid != "" {
		cond = cond.AND(t.ThreadID.EQ(jet.String(tid)))
	}
	if filter.UnreadOnly {
		cond = cond.AND(t.ReadAt.IS_NULL())
	}
	if !filter.IncludeDismissed {
		cond = cond.AND(t.DismissedAt.IS_NULL())
	}
	if len(filter.Kinds) > 0 {
		exprs := make([]jet.Expression, 0, len(filter.Kinds))
		for _, k := range filter.Kinds {
			exprs = append(exprs, jet.String(string(k)))
		}
		cond = cond.AND(t.Kind.IN(exprs...))
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	stmt := selectProjections(notificationColumns(t)).
		FROM(t).
		WHERE(cond).
		ORDER_BY(t.CreatedAt.DESC(), t.ID.DESC()).
		LIMIT(int64(limit))
	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()

	var out []approvals.Notification
	for rows.Next() {
		n, err := scanNotification(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notifications: %w", err)
	}
	return out, nil
}

func (s approvalsStore) MarkNotificationRead(ctx context.Context, id string, readAt time.Time) (approvals.Notification, error) {
	var updated approvals.Notification
	err := withImmediateWrite(ctx, s.db, "mark notification read", func(conn *sql.Conn) error {
		t := table.Notifications
		ts := formatStoredTime(readAt.UTC())
		stmt := t.UPDATE(t.ReadAt).SET(ts).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))).AND(t.ReadAt.IS_NULL()))
		if err := execStatement(ctx, conn, "mark notification read", stmt); err != nil {
			return err
		}
		sel := selectProjections(notificationColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
		selQ, selArgs := sel.Sql()
		n, err := scanNotification(conn.QueryRowContext(ctx, selQ, selArgs...).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: notification %q", approvals.ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		updated = n
		return nil
	})
	if err != nil {
		return approvals.Notification{}, err
	}
	return updated, nil
}

func (s approvalsStore) DismissNotification(ctx context.Context, id string, dismissedAt time.Time) (approvals.Notification, error) {
	var updated approvals.Notification
	err := withImmediateWrite(ctx, s.db, "dismiss notification", func(conn *sql.Conn) error {
		t := table.Notifications
		ts := formatStoredTime(dismissedAt.UTC())
		stmt := t.UPDATE(t.DismissedAt, t.ReadAt).SET(ts, ts).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
		if err := execStatement(ctx, conn, "dismiss notification", stmt); err != nil {
			return err
		}
		sel := selectProjections(notificationColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
		selQ, selArgs := sel.Sql()
		n, err := scanNotification(conn.QueryRowContext(ctx, selQ, selArgs...).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: notification %q", approvals.ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		updated = n
		return nil
	})
	if err != nil {
		return approvals.Notification{}, err
	}
	return updated, nil
}

func (s approvalsStore) MarkApprovalNotificationsRead(ctx context.Context, approvalID string, readAt time.Time) error {
	return withImmediateWrite(ctx, s.db, "mark approval notifications read", func(conn *sql.Conn) error {
		t := table.Notifications
		ts := formatStoredTime(readAt.UTC())
		stmt := t.UPDATE(t.ReadAt).
			SET(ts).
			WHERE(t.ApprovalID.EQ(jet.String(strings.TrimSpace(approvalID))).AND(t.ReadAt.IS_NULL()))
		return execStatement(ctx, conn, "mark approval notifications read", stmt)
	})
}
