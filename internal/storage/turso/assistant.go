package turso

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/assistant"
	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Assistant returns the durable deferred chat tasks persistence port.
func (s *Store) Assistant() assistant.Store { return assistantStore{db: s.db} }

var _ assistant.Store = assistantStore{}

type assistantStore struct{ db *sql.DB }

func deferredTaskColumns(t *table.DeferredChatTasksTable) []jet.Projection {
	return []jet.Projection{
		t.ID, t.ProjectID, t.ThreadID, t.ConversationID,
		t.RequestedByActor, t.RequestedByID, t.TriggerKind,
		t.TriggerBotID, t.RunAt, t.TargetBotID, t.Prompt,
		t.Status, t.StatusReason, t.TriggeredAt, t.CompletedAt,
		t.ResultMessageID, t.RedactionPolicyVersion, t.Version,
		t.CreatedAt, t.UpdatedAt,
	}
}

func scanDeferredTask(scan func(dest ...any) error) (assistant.DeferredTask, error) {
	var (
		task                                            assistant.DeferredTask
		convID, triggerBotID, runAt                     sql.NullString
		actor, triggerKind, targetBotID, status         string
		statusReason, triggeredAt, completedAt, resMsg  sql.NullString
		createdAt, updatedAt                            string
	)
	if err := scan(
		&task.ID, &task.ProjectID, &task.ThreadID, &convID,
		&actor, &task.RequestedByID, &triggerKind,
		&triggerBotID, &runAt, &targetBotID, &task.Prompt,
		&status, &statusReason, &triggeredAt, &completedAt,
		&resMsg, &task.RedactionPolicyVersion, &task.Version,
		&createdAt, &updatedAt,
	); err != nil {
		return assistant.DeferredTask{}, err
	}
	task.ConversationID = convID.String
	task.RequestedByActor = assistant.ActorKind(actor)
	task.TriggerKind = assistant.TriggerKind(triggerKind)
	task.TriggerBotID = bots.BotID(triggerBotID.String)
	task.TargetBotID = bots.BotID(targetBotID)
	task.Status = assistant.TaskStatus(status)
	task.StatusReason = statusReason.String
	task.ResultMessageID = resMsg.String

	var err error
	if task.RunAt, err = parseOptionalProjectStateTime(runAt, "deferred_chat_tasks.run_at"); err != nil {
		return assistant.DeferredTask{}, err
	}
	if task.TriggeredAt, err = parseOptionalProjectStateTime(triggeredAt, "deferred_chat_tasks.triggered_at"); err != nil {
		return assistant.DeferredTask{}, err
	}
	if task.CompletedAt, err = parseOptionalProjectStateTime(completedAt, "deferred_chat_tasks.completed_at"); err != nil {
		return assistant.DeferredTask{}, err
	}
	if task.CreatedAt, err = parseProjectStateTime(createdAt, "deferred_chat_tasks.created_at"); err != nil {
		return assistant.DeferredTask{}, err
	}
	if task.UpdatedAt, err = parseProjectStateTime(updatedAt, "deferred_chat_tasks.updated_at"); err != nil {
		return assistant.DeferredTask{}, err
	}
	return task, nil
}

func (s assistantStore) CreateDeferredTask(ctx context.Context, task assistant.DeferredTask) (assistant.DeferredTask, error) {
	task.CreatedAt = task.CreatedAt.UTC()
	task.UpdatedAt = task.UpdatedAt.UTC()
	if task.RunAt != nil {
		t := task.RunAt.UTC()
		task.RunAt = &t
	}
	if task.Version < 1 {
		task.Version = 1
	}
	err := withImmediateWrite(ctx, s.db, "create deferred chat task", func(conn *sql.Conn) error {
		t := table.DeferredChatTasks
		row := model.DeferredChatTasks{
			ID:                     task.ID,
			ProjectID:              task.ProjectID,
			ThreadID:               task.ThreadID,
			ConversationID:         optionalStringPtr(task.ConversationID),
			RequestedByActor:       string(task.RequestedByActor),
			RequestedByID:          task.RequestedByID,
			TriggerKind:            string(task.TriggerKind),
			TriggerBotID:           optionalStringPtr(string(task.TriggerBotID)),
			RunAt:                  optionalTimePtr(task.RunAt),
			TargetBotID:            string(task.TargetBotID),
			Prompt:                 task.Prompt,
			Status:                 string(task.Status),
			StatusReason:           optionalStringPtr(task.StatusReason),
			TriggeredAt:            optionalTimePtr(task.TriggeredAt),
			CompletedAt:            optionalTimePtr(task.CompletedAt),
			ResultMessageID:        optionalStringPtr(task.ResultMessageID),
			RedactionPolicyVersion: task.RedactionPolicyVersion,
			Version:                task.Version,
			CreatedAt:              formatStoredTime(task.CreatedAt),
			UpdatedAt:              formatStoredTime(task.UpdatedAt),
		}
		return execStatement(ctx, conn, "insert deferred chat task", t.INSERT(t.AllColumns).MODEL(row))
	})
	if err != nil {
		return assistant.DeferredTask{}, err
	}
	return task, nil
}

func (s assistantStore) GetDeferredTask(ctx context.Context, id string) (assistant.DeferredTask, bool, error) {
	t := table.DeferredChatTasks
	stmt := selectProjections(deferredTaskColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
	query, args := stmt.Sql()
	task, err := scanDeferredTask(s.db.QueryRowContext(ctx, query, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return assistant.DeferredTask{}, false, nil
	}
	if err != nil {
		return assistant.DeferredTask{}, false, fmt.Errorf("read deferred chat task: %w", err)
	}
	return task, true, nil
}

func (s assistantStore) ListDeferredTasks(ctx context.Context, filter assistant.DeferredTaskFilter) ([]assistant.DeferredTask, error) {
	t := table.DeferredChatTasks
	cond := jet.Bool(true)
	if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(pid)))
	}
	if tid := strings.TrimSpace(filter.ThreadID); tid != "" {
		cond = cond.AND(t.ThreadID.EQ(jet.String(tid)))
	}
	if filter.TriggerKind != "" {
		cond = cond.AND(t.TriggerKind.EQ(jet.String(string(filter.TriggerKind))))
	}
	if filter.TriggerBotID != "" {
		cond = cond.AND(t.TriggerBotID.EQ(jet.String(string(filter.TriggerBotID))))
	}
	if len(filter.Statuses) > 0 {
		exprs := make([]jet.Expression, 0, len(filter.Statuses))
		for _, st := range filter.Statuses {
			exprs = append(exprs, jet.String(string(st)))
		}
		cond = cond.AND(t.Status.IN(exprs...))
	}
	if filter.DueBefore != nil {
		cond = cond.AND(t.RunAt.IS_NOT_NULL()).AND(t.RunAt.LT_EQ(jet.String(formatStoredTime(filter.DueBefore.UTC()))))
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	stmt := selectProjections(deferredTaskColumns(t)).
		FROM(t).
		WHERE(cond).
		ORDER_BY(t.CreatedAt.ASC(), t.ID.ASC()).
		LIMIT(int64(limit))
	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list deferred chat tasks: %w", err)
	}
	defer rows.Close()

	var out []assistant.DeferredTask
	for rows.Next() {
		task, err := scanDeferredTask(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan deferred chat task: %w", err)
		}
		out = append(out, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate deferred chat tasks: %w", err)
	}
	return out, nil
}

func (s assistantStore) CountPendingDeferredTasks(ctx context.Context, projectID, threadID string) (int, error) {
	t := table.DeferredChatTasks
	stmt := jet.SELECT(jet.COUNT(jet.STAR)).FROM(t).WHERE(
		t.ProjectID.EQ(jet.String(strings.TrimSpace(projectID))).
			AND(t.ThreadID.EQ(jet.String(strings.TrimSpace(threadID)))).
			AND(t.Status.IN(jet.String(string(assistant.StatusPending)), jet.String(string(assistant.StatusWaitingResume)))),
	)
	query, args := stmt.Sql()
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count pending deferred chat tasks: %w", err)
	}
	return count, nil
}

func (s assistantStore) TransitionDeferredTask(ctx context.Context, req assistant.TaskTransitionRequest) (assistant.DeferredTask, bool, error) {
	var transitioned bool
	var updated assistant.DeferredTask
	err := withImmediateWrite(ctx, s.db, "transition deferred chat task", func(conn *sql.Conn) error {
		t := table.DeferredChatTasks
		nextVersion := req.ExpectedVersion + 1
		stmt := t.UPDATE(
			t.Status, t.StatusReason, t.TriggeredAt, t.CompletedAt,
			t.ResultMessageID, t.Version, t.UpdatedAt,
		).SET(
			string(req.NewStatus),
			optionalStringPtr(req.StatusReason),
			optionalTimePtr(req.TriggeredAt),
			optionalTimePtr(req.CompletedAt),
			optionalStringPtr(req.ResultMessageID),
			nextVersion,
			formatStoredTime(req.UpdatedAt.UTC()),
		).WHERE(
			t.ID.EQ(jet.String(strings.TrimSpace(req.ID))).
				AND(t.Version.EQ(jet.Int(req.ExpectedVersion))),
		)
		query, args := stmt.Sql()
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("transition deferred chat task: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("transition deferred task rows affected: %w", err)
		}
		if affected == 0 {
			return nil
		}
		transitioned = true
		sel := selectProjections(deferredTaskColumns(t)).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(req.ID))))
		selQ, selArgs := sel.Sql()
		task, err := scanDeferredTask(conn.QueryRowContext(ctx, selQ, selArgs...).Scan)
		if err != nil {
			return fmt.Errorf("reload transitioned deferred task: %w", err)
		}
		updated = task
		return nil
	})
	if err != nil {
		return assistant.DeferredTask{}, false, err
	}
	return updated, transitioned, nil
}
