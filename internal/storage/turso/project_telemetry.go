package turso

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Telemetry returns the usage, token, cost, and loop telemetry persistence port.
func (s *Store) Telemetry() projectstate.TelemetryStore { return telemetryStore{db: s.db} }

var _ projectstate.TelemetryStore = telemetryStore{}

type telemetryStore struct{ db *sql.DB }

func (s telemetryStore) Record(ctx context.Context, event projectstate.TelemetryEvent) (projectstate.TelemetryEvent, error) {
	event.ObservedAt = event.ObservedAt.UTC()
	row := model.TelemetryEvents{
		ID:                     event.ID,
		ProjectID:              event.ProjectID,
		ThreadID:               optionalStringPtr(event.ThreadID),
		RunID:                  optionalStringPtr(event.RunID),
		SessionID:              optionalStringPtr(event.SessionID),
		BotID:                  optionalStringPtr(event.BotID),
		HarnessID:              event.HarnessID,
		ModelID:                optionalStringPtr(event.ModelID),
		EventKind:              string(event.EventKind),
		InputTokens:            event.InputTokens,
		OutputTokens:           event.OutputTokens,
		CacheReadTokens:        event.CacheReadTokens,
		CacheWriteTokens:       event.CacheWriteTokens,
		CostMicroUsd:           event.CostMicroUSD,
		DurationMs:             event.DurationMS,
		HopCount:               event.HopCount,
		ErrorCode:              optionalStringPtr(event.ErrorCode),
		ErrorSummary:           optionalStringPtr(event.ErrorSummary),
		RedactionPolicyVersion: event.RedactionPolicyVersion,
		ObservedAt:             formatStoredTime(event.ObservedAt),
	}
	err := withImmediateWrite(ctx, s.db, "record telemetry event", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert telemetry event", table.TelemetryEvents.INSERT(table.TelemetryEvents.AllColumns).MODEL(row))
	})
	if err != nil {
		return projectstate.TelemetryEvent{}, err
	}
	return event, nil
}

func (s telemetryStore) List(ctx context.Context, filter projectstate.TelemetryFilter) ([]projectstate.TelemetryEvent, error) {
	t := table.TelemetryEvents
	cond := jet.Bool(true)
	if filter.ProjectID != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(filter.ProjectID)))
	}
	if filter.ThreadID != "" {
		cond = cond.AND(t.ThreadID.EQ(jet.String(filter.ThreadID)))
	}
	if filter.HarnessID != "" {
		cond = cond.AND(t.HarnessID.EQ(jet.String(filter.HarnessID)))
	}
	if filter.BotID != "" {
		cond = cond.AND(t.BotID.EQ(jet.String(filter.BotID)))
	}
	if filter.EventKind != "" {
		cond = cond.AND(t.EventKind.EQ(jet.String(string(filter.EventKind))))
	}
	if filter.Since != nil {
		cond = cond.AND(t.ObservedAt.GT_EQ(jet.String(formatStoredTime(*filter.Since))))
	}
	if filter.Until != nil {
		cond = cond.AND(t.ObservedAt.LT(jet.String(formatStoredTime(*filter.Until))))
	}
	stmt := selectProjections(telemetryProjections()).
		FROM(t).
		WHERE(cond).
		ORDER_BY(t.ObservedAt.DESC(), t.ID.DESC())
	if filter.Limit > 0 {
		stmt = stmt.LIMIT(int64(filter.Limit))
	}
	query, args := stmt.Sql()
	var events []projectstate.TelemetryEvent
	err := withReadSnapshot(ctx, s.db, "list telemetry events", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanTelemetryEvent(rows)
			if err != nil {
				return err
			}
			events = append(events, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

func (s telemetryStore) SummarizeQuota(ctx context.Context, filter projectstate.QuotaFilter) ([]projectstate.HarnessQuotaSummary, error) {
	if filter.Since.IsZero() || filter.Until.IsZero() || !filter.Until.After(filter.Since) {
		return nil, fmt.Errorf("summarize quota: %w: invalid UTC half-open window", projectstate.ErrInvalidRequest)
	}
	t := table.TelemetryEvents
	cond := t.ObservedAt.GT_EQ(jet.String(formatStoredTime(filter.Since))).
		AND(t.ObservedAt.LT(jet.String(formatStoredTime(filter.Until))))
	if filter.ProjectID != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(filter.ProjectID)))
	}
	if filter.HarnessID != "" {
		cond = cond.AND(t.HarnessID.EQ(jet.String(filter.HarnessID)))
	}
	errorCount := jet.COALESCE(
		jet.SUMi(jet.IntExp(jet.CASE().WHEN(t.ErrorCode.IS_NOT_NULL()).THEN(jet.Int(1)).ELSE(jet.Int(0)))),
		jet.Int(0),
	)
	stmt := jet.SELECT(
		t.HarnessID,
		jet.COUNT(jet.STAR),
		jet.COALESCE(jet.SUMi(t.InputTokens), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.OutputTokens), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.CacheReadTokens), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.CacheWriteTokens), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.CostMicroUsd), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.DurationMs), jet.Int(0)),
		jet.COALESCE(jet.SUMi(t.HopCount), jet.Int(0)),
		errorCount,
	).FROM(t).WHERE(cond).GROUP_BY(t.HarnessID).ORDER_BY(t.HarnessID.ASC())
	query, args := stmt.Sql()
	var summaries []projectstate.HarnessQuotaSummary
	err := withReadSnapshot(ctx, s.db, "summarize telemetry quota", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s projectstate.HarnessQuotaSummary
			if err := rows.Scan(
				&s.HarnessID, &s.EventCount, &s.InputTokens, &s.OutputTokens,
				&s.CacheReadTokens, &s.CacheWriteTokens, &s.CostMicroUSD,
				&s.DurationMS, &s.HopCount, &s.ErrorCount,
			); err != nil {
				return fmt.Errorf("scan quota summary: %w", ErrUndecodableProjectStateRow)
			}
			summaries = append(summaries, s)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return summaries, nil
}

func (s telemetryStore) PruneBefore(ctx context.Context, projectID string, cutoff time.Time) (int64, error) {
	t := table.TelemetryEvents
	cond := t.ObservedAt.LT(jet.String(formatStoredTime(cutoff)))
	if projectID != "" {
		cond = cond.AND(t.ProjectID.EQ(jet.String(projectID)))
	}
	query, args := t.DELETE().WHERE(cond).Sql()
	var deleted int64
	err := withImmediateWrite(ctx, s.db, "prune telemetry events", func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("delete old telemetry events: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect pruned telemetry count: %w", err)
		}
		deleted = n
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func telemetryProjections() []jet.Projection {
	t := table.TelemetryEvents
	return []jet.Projection{
		t.ID, t.ProjectID, t.ThreadID, t.RunID, t.SessionID, t.BotID, t.HarnessID,
		t.ModelID, t.EventKind, t.InputTokens, t.OutputTokens, t.CacheReadTokens,
		t.CacheWriteTokens, t.CostMicroUsd, t.DurationMs, t.HopCount, t.ErrorCode,
		t.ErrorSummary, t.RedactionPolicyVersion, t.ObservedAt,
	}
}

func scanTelemetryEvent(scanner interface{ Scan(...any) error }) (projectstate.TelemetryEvent, error) {
	var e projectstate.TelemetryEvent
	var threadID, runID, sessionID, botID, modelID, errorCode, errorSummary sql.NullString
	var observedAt string
	if err := scanner.Scan(
		&e.ID, &e.ProjectID, &threadID, &runID, &sessionID, &botID, &e.HarnessID,
		&modelID, &e.EventKind, &e.InputTokens, &e.OutputTokens, &e.CacheReadTokens,
		&e.CacheWriteTokens, &e.CostMicroUSD, &e.DurationMS, &e.HopCount,
		&errorCode, &errorSummary, &e.RedactionPolicyVersion, &observedAt,
	); err != nil {
		return projectstate.TelemetryEvent{}, fmt.Errorf("scan telemetry event: %w", ErrUndecodableProjectStateRow)
	}
	e.ThreadID = threadID.String
	e.RunID = runID.String
	e.SessionID = sessionID.String
	e.BotID = botID.String
	e.ModelID = modelID.String
	e.ErrorCode = errorCode.String
	e.ErrorSummary = errorSummary.String
	var err error
	if e.ObservedAt, err = parseProjectStateTime(observedAt, "telemetry observed_at"); err != nil {
		return projectstate.TelemetryEvent{}, err
	}
	return e, nil
}
