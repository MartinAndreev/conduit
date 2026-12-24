package turso

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/schedules"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

const schedulerHeartbeatMetadataKey = "scheduler_last_heartbeat"

// Schedules returns the durable global & project scheduled tasks persistence port.
func (s *Store) Schedules() schedules.Store { return schedulesStore{db: s.db} }

var _ schedules.Store = schedulesStore{}

type schedulesStore struct{ db *sql.DB }

func (s schedulesStore) CreateSchedule(ctx context.Context, task schedules.ScheduledTask) (schedules.ScheduledTask, error) {
	task.Version = 1
	task.CreatedAt = task.CreatedAt.UTC()
	task.UpdatedAt = task.UpdatedAt.UTC()
	specJSON, err := json.Marshal(task.Spec)
	if err != nil {
		return schedules.ScheduledTask{}, fmt.Errorf("encode schedule spec: %w", err)
	}
	row := model.ScheduledTasks{
		ID:               task.ID,
		Scope:            string(task.Scope),
		ProjectID:        optionalStringPtr(task.ProjectID),
		Name:             task.Name,
		Prompt:           task.Prompt,
		TargetBotID:      task.TargetBotID,
		TargetThreadID:   optionalStringPtr(task.TargetThreadID),
		HarnessID:        optionalStringPtr(task.HarnessID),
		ExecutionMode:    string(task.ExecutionMode),
		ScheduleSpecJSON: string(specJSON),
		WakePolicy:       string(task.WakePolicy),
		WakeGraceSeconds: task.WakeGraceSeconds,
		Enabled:          boolToInt64(task.Enabled),
		NextRunAt:        optionalTimePtr(task.NextRunAt),
		LastRunAt:        optionalTimePtr(task.LastRunAt),
		LastRunStatus:    optionalStringPtr(string(task.LastRunStatus)),
		Version:          task.Version,
		CreatedAt:        formatStoredTime(task.CreatedAt),
		UpdatedAt:        formatStoredTime(task.UpdatedAt),
	}
	err = withImmediateWrite(ctx, s.db, "create scheduled task", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert scheduled task", table.ScheduledTasks.INSERT(table.ScheduledTasks.AllColumns).MODEL(row))
	})
	if err != nil {
		return schedules.ScheduledTask{}, err
	}
	return task, nil
}

func (s schedulesStore) GetSchedule(ctx context.Context, id string) (schedules.ScheduledTask, error) {
	var found schedules.ScheduledTask
	err := withReadSnapshot(ctx, s.db, "get scheduled task", func(tx *sql.Tx) error {
		item, ok, err := readScheduledTaskRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if !ok {
			return schedules.ErrNotFound
		}
		found = item
		return nil
	})
	return found, err
}

func (s schedulesStore) ListSchedules(ctx context.Context, filter schedules.ScheduleFilter) ([]schedules.ScheduledTask, error) {
	var out []schedules.ScheduledTask
	err := withReadSnapshot(ctx, s.db, "list scheduled tasks", func(tx *sql.Tx) error {
		t := table.ScheduledTasks
		stmt := jet.SELECT(t.AllColumns).FROM(t)
		var cond jet.BoolExpression
		appendCond := func(next jet.BoolExpression) {
			if cond == nil {
				cond = next
			} else {
				cond = cond.AND(next)
			}
		}
		if filter.Scope != "" {
			appendCond(t.Scope.EQ(jet.String(string(filter.Scope))))
		}
		if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
			appendCond(t.ProjectID.EQ(jet.String(pid)))
		}
		if filter.EnabledOnly {
			appendCond(t.Enabled.EQ(jet.Int(1)))
		}
		if cond != nil {
			stmt = stmt.WHERE(cond)
		}
		stmt = stmt.ORDER_BY(t.UpdatedAt.DESC(), t.ID.ASC())

		query, args := stmt.Sql()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("list scheduled tasks: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanScheduledTask(rows)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func (s schedulesStore) UpdateSchedule(ctx context.Context, task schedules.ScheduledTask, expectedVersion int64) (schedules.ScheduledTask, error) {
	var updated schedules.ScheduledTask
	err := withImmediateWrite(ctx, s.db, "update scheduled task", func(conn *sql.Conn) error {
		existing, ok, err := readScheduledTaskRow(ctx, conn, task.ID)
		if err != nil {
			return err
		}
		dec := schedules.DecideScheduleWrite(schedules.WriteFacts{
			IsUpdate:         true,
			ExistingFound:    ok,
			ExistingVersion:  existing.Version,
			ExpectedVersion:  expectedVersion,
			Scope:            task.Scope,
			ProjectID:        task.ProjectID,
			Name:             task.Name,
			Prompt:           task.Prompt,
			TargetBotID:      task.TargetBotID,
			ExecutionMode:    task.ExecutionMode,
			Spec:             task.Spec,
			WakePolicy:       task.WakePolicy,
			WakeGraceSeconds: task.WakeGraceSeconds,
		})
		switch dec.Kind {
		case schedules.DecisionAllowed:
		case schedules.DecisionNotFound:
			return schedules.ErrNotFound
		case schedules.DecisionVersionConflict:
			return fmt.Errorf("%w: %s", schedules.ErrVersionConflict, dec.Reason)
		default:
			return fmt.Errorf("%w: %s", schedules.ErrInvalidRequest, dec.Reason)
		}

		task.Scope = dec.NormalizedScope
		task.ExecutionMode = dec.NormalizedMode
		task.WakePolicy = dec.NormalizedWakePolicy
		task.WakeGraceSeconds = dec.NormalizedWakeGrace
		task.Spec = dec.NormalizedSpec
		task.TargetBotID = dec.NormalizedTargetBotID
		task.Version = existing.Version + 1
		task.CreatedAt = existing.CreatedAt
		task.UpdatedAt = task.UpdatedAt.UTC()

		specJSON, err := json.Marshal(task.Spec)
		if err != nil {
			return fmt.Errorf("encode schedule spec: %w", err)
		}
		t := table.ScheduledTasks
		row := model.ScheduledTasks{
			ID:               task.ID,
			Scope:            string(task.Scope),
			ProjectID:        optionalStringPtr(task.ProjectID),
			Name:             task.Name,
			Prompt:           task.Prompt,
			TargetBotID:      task.TargetBotID,
			TargetThreadID:   optionalStringPtr(task.TargetThreadID),
			HarnessID:        optionalStringPtr(task.HarnessID),
			ExecutionMode:    string(task.ExecutionMode),
			ScheduleSpecJSON: string(specJSON),
			WakePolicy:       string(task.WakePolicy),
			WakeGraceSeconds: task.WakeGraceSeconds,
			Enabled:          boolToInt64(task.Enabled),
			NextRunAt:        optionalTimePtr(task.NextRunAt),
			LastRunAt:        optionalTimePtr(task.LastRunAt),
			LastRunStatus:    optionalStringPtr(string(task.LastRunStatus)),
			Version:          task.Version,
			CreatedAt:        formatStoredTime(task.CreatedAt),
			UpdatedAt:        formatStoredTime(task.UpdatedAt),
		}
		stmt := t.UPDATE(t.MutableColumns).MODEL(row).WHERE(t.ID.EQ(jet.String(task.ID)).AND(t.Version.EQ(jet.Int(existing.Version))))
		if err := execStatement(ctx, conn, "update scheduled task", stmt); err != nil {
			return err
		}
		updated = task
		return nil
	})
	return updated, err
}

func (s schedulesStore) DeleteSchedule(ctx context.Context, id string) error {
	return withImmediateWrite(ctx, s.db, "delete scheduled task", func(conn *sql.Conn) error {
		t := table.ScheduledTasks
		query, args := t.DELETE().WHERE(t.ID.EQ(jet.String(id))).Sql()
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("delete scheduled task: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return schedules.ErrNotFound
		}
		return nil
	})
}

func (s schedulesStore) CreateRun(ctx context.Context, run schedules.ScheduleRun) (schedules.ScheduleRun, error) {
	run.StartedAt = run.StartedAt.UTC()
	row := model.ScheduleRuns{
		ID:            run.ID,
		ScheduleID:    run.ScheduleID,
		ScheduleName:  run.ScheduleName,
		Scope:         string(run.Scope),
		ProjectID:     optionalStringPtr(run.ProjectID),
		TargetBotID:   run.TargetBotID,
		TriggerKind:   string(run.TriggerKind),
		ExecutionMode: string(run.ExecutionMode),
		Status:        string(run.Status),
		ThreadID:      optionalStringPtr(run.ThreadID),
		WorktreeID:    optionalStringPtr(run.WorktreeID),
		DraftPrURL:    optionalStringPtr(run.DraftPRURL),
		Summary:       optionalStringPtr(run.Summary),
		ErrorReason:   optionalStringPtr(run.ErrorReason),
		InputTokens:   run.InputTokens,
		OutputTokens:  run.OutputTokens,
		CostMicroUsd:  run.CostMicroUSD,
		ScheduledFor:  optionalTimePtr(run.ScheduledFor),
		StartedAt:     formatStoredTime(run.StartedAt),
		FinishedAt:    optionalTimePtr(run.FinishedAt),
	}
	err := withImmediateWrite(ctx, s.db, "create schedule run", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert schedule run", table.ScheduleRuns.INSERT(table.ScheduleRuns.AllColumns).MODEL(row))
	})
	if err != nil {
		return schedules.ScheduleRun{}, err
	}
	return run, nil
}

func (s schedulesStore) FinishRun(ctx context.Context, run schedules.ScheduleRun) (schedules.ScheduleRun, error) {
	t := table.ScheduleRuns
	row := model.ScheduleRuns{
		ID:            run.ID,
		ScheduleID:    run.ScheduleID,
		ScheduleName:  run.ScheduleName,
		Scope:         string(run.Scope),
		ProjectID:     optionalStringPtr(run.ProjectID),
		TargetBotID:   run.TargetBotID,
		TriggerKind:   string(run.TriggerKind),
		ExecutionMode: string(run.ExecutionMode),
		Status:        string(run.Status),
		ThreadID:      optionalStringPtr(run.ThreadID),
		WorktreeID:    optionalStringPtr(run.WorktreeID),
		DraftPrURL:    optionalStringPtr(run.DraftPRURL),
		Summary:       optionalStringPtr(run.Summary),
		ErrorReason:   optionalStringPtr(run.ErrorReason),
		InputTokens:   run.InputTokens,
		OutputTokens:  run.OutputTokens,
		CostMicroUsd:  run.CostMicroUSD,
		ScheduledFor:  optionalTimePtr(run.ScheduledFor),
		StartedAt:     formatStoredTime(run.StartedAt.UTC()),
		FinishedAt:    optionalTimePtr(run.FinishedAt),
	}
	err := withImmediateWrite(ctx, s.db, "finish schedule run", func(conn *sql.Conn) error {
		stmt := t.UPDATE(t.MutableColumns).MODEL(row).WHERE(t.ID.EQ(jet.String(run.ID)))
		return execStatement(ctx, conn, "update schedule run", stmt)
	})
	if err != nil {
		return schedules.ScheduleRun{}, err
	}
	return run, nil
}

func (s schedulesStore) ListRuns(ctx context.Context, filter schedules.RunFilter) ([]schedules.ScheduleRun, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []schedules.ScheduleRun
	err := withReadSnapshot(ctx, s.db, "list schedule runs", func(tx *sql.Tx) error {
		t := table.ScheduleRuns
		stmt := jet.SELECT(t.AllColumns).FROM(t)
		var cond jet.BoolExpression
		appendCond := func(next jet.BoolExpression) {
			if cond == nil {
				cond = next
			} else {
				cond = cond.AND(next)
			}
		}
		if sid := strings.TrimSpace(filter.ScheduleID); sid != "" {
			appendCond(t.ScheduleID.EQ(jet.String(sid)))
		}
		if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
			appendCond(t.ProjectID.EQ(jet.String(pid)))
		}
		if cond != nil {
			stmt = stmt.WHERE(cond)
		}
		stmt = stmt.ORDER_BY(t.StartedAt.DESC(), t.ID.DESC()).LIMIT(int64(limit))

		query, args := stmt.Sql()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("list schedule runs: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanScheduleRun(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func (s schedulesStore) ReadLastHeartbeat(ctx context.Context) (time.Time, bool, error) {
	var raw sql.NullString
	err := withReadSnapshot(ctx, s.db, "read scheduler heartbeat", func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT value FROM conduit_metadata WHERE key = ?", schedulerHeartbeatMetadataKey).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return time.Time{}, false, err
	}
	ts, perr := parseProjectStateTime(raw.String, "scheduler_last_heartbeat")
	if perr != nil {
		return time.Time{}, false, nil
	}
	return ts.UTC(), true, nil
}

func (s schedulesStore) WriteLastHeartbeat(ctx context.Context, ts time.Time) error {
	val := formatStoredTime(ts.UTC())
	return withImmediateWrite(ctx, s.db, "write scheduler heartbeat", func(conn *sql.Conn) error {
		_, err := conn.ExecContext(
			ctx,
			"INSERT INTO conduit_metadata (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
			schedulerHeartbeatMetadataKey,
			val,
		)
		return err
	})
}

func readScheduledTaskRow(ctx context.Context, db database, id string) (schedules.ScheduledTask, bool, error) {
	t := table.ScheduledTasks
	query, args := jet.SELECT(t.AllColumns).FROM(t).WHERE(t.ID.EQ(jet.String(id))).Sql()
	row := db.QueryRowContext(ctx, query, args...)
	item, err := scanScheduledTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return schedules.ScheduledTask{}, false, nil
	}
	if err != nil {
		return schedules.ScheduledTask{}, false, err
	}
	return item, true, nil
}

func scanScheduledTask(sc rowScanner) (schedules.ScheduledTask, error) {
	var (
		id, scope, name, prompt, targetBot, execMode, specJSON, wakePolicy, createdRaw, updatedRaw string
		projectID, targetThread, harnessID, nextRunRaw, lastRunRaw, lastStatus                     sql.NullString
		wakeGrace, enabledInt, version                                                             int64
	)
	if err := sc.Scan(
		&id, &scope, &projectID, &name, &prompt, &targetBot, &targetThread, &harnessID,
		&execMode, &specJSON, &wakePolicy, &wakeGrace, &enabledInt,
		&nextRunRaw, &lastRunRaw, &lastStatus, &version, &createdRaw, &updatedRaw,
	); err != nil {
		return schedules.ScheduledTask{}, err
	}
	var spec schedules.ScheduleSpec
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return schedules.ScheduledTask{}, fmt.Errorf("decode schedule spec for %s: %w", id, err)
	}
	createdAt, _ := parseProjectStateTime(createdRaw, "created_at")
	updatedAt, _ := parseProjectStateTime(updatedRaw, "updated_at")
	nextRunAt, _ := parseOptionalProjectStateTime(nextRunRaw, "next_run_at")
	lastRunAt, _ := parseOptionalProjectStateTime(lastRunRaw, "last_run_at")
	return schedules.ScheduledTask{
		ID:               id,
		Scope:            schedules.Scope(scope),
		ProjectID:        projectID.String,
		Name:             name,
		Prompt:           prompt,
		TargetBotID:      targetBot,
		TargetThreadID:   targetThread.String,
		HarnessID:        harnessID.String,
		ExecutionMode:    schedules.ExecutionMode(execMode),
		Spec:             spec,
		WakePolicy:       schedules.WakePolicy(wakePolicy),
		WakeGraceSeconds: wakeGrace,
		Enabled:          enabledInt == 1,
		NextRunAt:        nextRunAt,
		LastRunAt:        lastRunAt,
		LastRunStatus:    schedules.RunStatus(lastStatus.String),
		Version:          version,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	}, nil
}

func scanScheduleRun(sc rowScanner) (schedules.ScheduleRun, error) {
	var (
		id, scheduleID, scheduleName, scope, targetBot, triggerKind, execMode, status, startedRaw string
		projectID, threadID, worktreeID, draftPRURL, summary, errReason, schedForRaw, finRaw      sql.NullString
		inTok, outTok, costMicro                                                                  int64
	)
	if err := sc.Scan(
		&id, &scheduleID, &scheduleName, &scope, &projectID, &targetBot,
		&triggerKind, &execMode, &status, &threadID, &worktreeID, &draftPRURL,
		&summary, &errReason, &inTok, &outTok, &costMicro,
		&schedForRaw, &startedRaw, &finRaw,
	); err != nil {
		return schedules.ScheduleRun{}, err
	}
	startedAt, _ := parseProjectStateTime(startedRaw, "started_at")
	scheduledFor, _ := parseOptionalProjectStateTime(schedForRaw, "scheduled_for")
	finishedAt, _ := parseOptionalProjectStateTime(finRaw, "finished_at")
	return schedules.ScheduleRun{
		ID:            id,
		ScheduleID:    scheduleID,
		ScheduleName:  scheduleName,
		Scope:         schedules.Scope(scope),
		ProjectID:     projectID.String,
		TargetBotID:   targetBot,
		TriggerKind:   schedules.TriggerKind(triggerKind),
		ExecutionMode: schedules.ExecutionMode(execMode),
		Status:        schedules.RunStatus(status),
		ThreadID:      threadID.String,
		WorktreeID:    worktreeID.String,
		DraftPRURL:    draftPRURL.String,
		Summary:       summary.String,
		ErrorReason:   errReason.String,
		InputTokens:   inTok,
		OutputTokens:  outTok,
		CostMicroUSD:  costMicro,
		ScheduledFor:  scheduledFor,
		StartedAt:     startedAt,
		FinishedAt:    finishedAt,
	}, nil
}
