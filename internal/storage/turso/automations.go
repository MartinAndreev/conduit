package turso

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/automations"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

const automationsPausedMetadataKey = "automations_paused"

// Automations returns the durable CON-20 event-driven automation rules and
// execution audit log persistence port.
func (s *Store) Automations() automations.Store { return automationsStore{db: s.db} }

var _ automations.Store = automationsStore{}

type automationsStore struct{ db *sql.DB }

func (s automationsStore) UpsertRule(ctx context.Context, rule automations.Rule) (automations.Rule, error) {
	dec := automations.DecideRuleWrite(rule)
	if dec.Kind != automations.RuleWriteValid {
		if strings.Contains(dec.Reason, "explicit trust") {
			return automations.Rule{}, fmt.Errorf("%w: %s", automations.ErrUntrustedRule, dec.Reason)
		}
		return automations.Rule{}, fmt.Errorf("%w: %s", automations.ErrInvalidRequest, dec.Reason)
	}
	norm := dec.Normalized
	if norm.CreatedAt.IsZero() {
		norm.CreatedAt = time.Now().UTC()
	} else {
		norm.CreatedAt = norm.CreatedAt.UTC()
	}
	if norm.UpdatedAt.IsZero() {
		norm.UpdatedAt = norm.CreatedAt
	} else {
		norm.UpdatedAt = norm.UpdatedAt.UTC()
	}

	filterBytes, err := json.Marshal(norm.Filter)
	if err != nil {
		return automations.Rule{}, fmt.Errorf("encode automation rule filter: %w", err)
	}
	row := model.AutomationRules{
		ID:                 norm.ID,
		Name:               norm.Name,
		Description:        optionalStringPtr(norm.Description),
		ProjectID:          optionalStringPtr(norm.ProjectID),
		TriggerKind:        string(norm.TriggerKind),
		FilterJSON:         string(filterBytes),
		TargetBotID:        optionalStringPtr(norm.TargetBotID),
		ActionKind:         string(norm.ActionKind),
		PromptTemplate:     optionalStringPtr(norm.PromptTemplate),
		ExecutionMode:      string(norm.ExecutionMode),
		Enabled:            boolToInt64(norm.Enabled),
		Trusted:            boolToInt64(norm.Trusted),
		Source:             string(norm.Source),
		CooldownSeconds:    int64(norm.CooldownSeconds),
		MaxTriggersPerHour: int64(norm.MaxTriggersPerHour),
		MaxChainDepth:      int64(norm.MaxChainDepth),
		LastTriggeredAt:    optionalTimePtr(norm.LastTriggeredAt),
		CreatedAt:          formatStoredTime(norm.CreatedAt),
		UpdatedAt:          formatStoredTime(norm.UpdatedAt),
	}

	err = withImmediateWrite(ctx, s.db, "upsert automation rule", func(conn *sql.Conn) error {
		t := table.AutomationRules
		existing, found, err := readAutomationRuleRow(ctx, conn, norm.ID)
		if err != nil {
			return err
		}
		if !found {
			return execStatement(ctx, conn, "insert automation rule", t.INSERT(t.AllColumns).MODEL(row))
		}
		norm.CreatedAt = existing.CreatedAt
		row.CreatedAt = formatStoredTime(existing.CreatedAt)
		stmt := t.UPDATE(t.MutableColumns).MODEL(row).WHERE(t.ID.EQ(jet.String(norm.ID)))
		return execStatement(ctx, conn, "update automation rule", stmt)
	})
	if err != nil {
		return automations.Rule{}, err
	}
	return norm, nil
}

func (s automationsStore) GetRule(ctx context.Context, id string) (automations.Rule, bool, error) {
	var (
		found automations.Rule
		ok    bool
	)
	err := withReadSnapshot(ctx, s.db, "get automation rule", func(tx *sql.Tx) error {
		item, exists, err := readAutomationRuleRow(ctx, tx, strings.TrimSpace(id))
		if err != nil {
			return err
		}
		found = item
		ok = exists
		return nil
	})
	return found, ok, err
}

func (s automationsStore) ListRules(ctx context.Context, projectID string) ([]automations.Rule, error) {
	var out []automations.Rule
	err := withReadSnapshot(ctx, s.db, "list automation rules", func(tx *sql.Tx) error {
		t := table.AutomationRules
		stmt := jet.SELECT(t.AllColumns).FROM(t)
		if pid := strings.TrimSpace(projectID); pid != "" {
			stmt = stmt.WHERE(t.ProjectID.EQ(jet.String(pid)).OR(t.ProjectID.IS_NULL()))
		}
		stmt = stmt.ORDER_BY(t.UpdatedAt.DESC(), t.ID.ASC())
		query, args := stmt.Sql()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("list automation rules: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanAutomationRule(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func (s automationsStore) DeleteRule(ctx context.Context, id string) (bool, error) {
	var deleted bool
	err := withImmediateWrite(ctx, s.db, "delete automation rule", func(conn *sql.Conn) error {
		t := table.AutomationRules
		query, args := t.DELETE().WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id)))).Sql()
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("delete automation rule: %w", err)
		}
		affected, _ := res.RowsAffected()
		deleted = affected > 0
		return nil
	})
	return deleted, err
}

func (s automationsStore) RecordExecution(ctx context.Context, exec automations.Execution) (automations.Execution, error) {
	if exec.StartedAt.IsZero() {
		exec.StartedAt = time.Now().UTC()
	} else {
		exec.StartedAt = exec.StartedAt.UTC()
	}
	row := model.AutomationExecutions{
		ID:          exec.ID,
		RuleID:      exec.RuleID,
		ProjectID:   optionalStringPtr(exec.ProjectID),
		TriggerKind: string(exec.TriggerKind),
		EntityKey:   exec.EntityKey,
		ChainDepth:  int64(exec.ChainDepth),
		Status:      string(exec.Status),
		Reason:      optionalStringPtr(exec.Reason),
		Summary:     optionalStringPtr(exec.Summary),
		WorktreeID:  optionalStringPtr(exec.WorktreeID),
		ThreadID:    optionalStringPtr(exec.ThreadID),
		StartedAt:   formatStoredTime(exec.StartedAt),
		FinishedAt:  optionalTimePtr(exec.FinishedAt),
	}
	err := withImmediateWrite(ctx, s.db, "record automation execution", func(conn *sql.Conn) error {
		t := table.AutomationExecutions
		stmt := t.INSERT(t.AllColumns).MODEL(row).ON_CONFLICT(t.ID).DO_UPDATE(
			jet.SET(
				t.Status.SET(t.EXCLUDED.Status),
				t.Reason.SET(t.EXCLUDED.Reason),
				t.Summary.SET(t.EXCLUDED.Summary),
				t.WorktreeID.SET(t.EXCLUDED.WorktreeID),
				t.ThreadID.SET(t.EXCLUDED.ThreadID),
				t.FinishedAt.SET(t.EXCLUDED.FinishedAt),
			),
		)
		return execStatement(ctx, conn, "upsert automation execution", stmt)
	})
	if err != nil {
		return automations.Execution{}, err
	}
	return exec, nil
}

func (s automationsStore) ListExecutions(ctx context.Context, ruleID string, limit int) ([]automations.Execution, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []automations.Execution
	err := withReadSnapshot(ctx, s.db, "list automation executions", func(tx *sql.Tx) error {
		t := table.AutomationExecutions
		stmt := jet.SELECT(t.AllColumns).FROM(t)
		if rid := strings.TrimSpace(ruleID); rid != "" {
			stmt = stmt.WHERE(t.RuleID.EQ(jet.String(rid)))
		}
		stmt = stmt.ORDER_BY(t.StartedAt.DESC(), t.ID.DESC()).LIMIT(int64(limit))
		query, args := stmt.Sql()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("list automation executions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanAutomationExecution(rows)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func (s automationsStore) RecentRuleEntityStats(ctx context.Context, ruleID, entityKey string, since time.Time) (int, *time.Time, error) {
	var (
		count  int
		lastAt *time.Time
	)
	sinceRaw := formatStoredTime(since.UTC())
	err := withReadSnapshot(ctx, s.db, "read automation loop guard stats", func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM automation_executions
			 WHERE rule_id = ? AND entity_key = ? AND status IN (?, ?, ?) AND started_at >= ?`,
			ruleID,
			entityKey,
			string(automations.ExecRunning),
			string(automations.ExecExecuted),
			string(automations.ExecFailed),
			sinceRaw,
		).Scan(&count); err != nil {
			return fmt.Errorf("count recent automation executions: %w", err)
		}

		var latest sql.NullString
		if err := tx.QueryRowContext(
			ctx,
			`SELECT MAX(started_at) FROM automation_executions
			 WHERE rule_id = ? AND entity_key = ? AND status IN (?, ?, ?)`,
			ruleID,
			entityKey,
			string(automations.ExecRunning),
			string(automations.ExecExecuted),
			string(automations.ExecFailed),
		).Scan(&latest); err != nil {
			return fmt.Errorf("read latest automation execution: %w", err)
		}
		if latest.Valid && strings.TrimSpace(latest.String) != "" {
			ts, perr := parseProjectStateTime(latest.String, "started_at")
			if perr == nil {
				u := ts.UTC()
				lastAt = &u
			}
		}
		return nil
	})
	return count, lastAt, err
}

func (s automationsStore) GetGlobalPaused(ctx context.Context) (bool, error) {
	var raw sql.NullString
	err := withReadSnapshot(ctx, s.db, "read automations paused state", func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT value FROM conduit_metadata WHERE key = ?", automationsPausedMetadataKey).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || !raw.Valid {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(raw.String), "true") || strings.TrimSpace(raw.String) == "1", nil
}

func (s automationsStore) SetGlobalPaused(ctx context.Context, paused bool) error {
	val := "false"
	if paused {
		val = "true"
	}
	return withImmediateWrite(ctx, s.db, "write automations paused state", func(conn *sql.Conn) error {
		_, err := conn.ExecContext(
			ctx,
			"INSERT INTO conduit_metadata (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
			automationsPausedMetadataKey,
			val,
		)
		return err
	})
}

func readAutomationRuleRow(ctx context.Context, db database, id string) (automations.Rule, bool, error) {
	t := table.AutomationRules
	query, args := jet.SELECT(t.AllColumns).FROM(t).WHERE(t.ID.EQ(jet.String(id))).Sql()
	item, err := scanAutomationRule(db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return automations.Rule{}, false, nil
	}
	if err != nil {
		return automations.Rule{}, false, err
	}
	return item, true, nil
}

func scanAutomationRule(sc rowScanner) (automations.Rule, error) {
	var (
		id, name, triggerKind, filterJSON, actionKind, execMode, source, createdRaw, updatedRaw string
		description, projectID, targetBot, promptTemplate, lastTrigRaw                          sql.NullString
		enabledInt, trustedInt, cooldownSec, maxPerHr, maxChain                                 int64
	)
	if err := sc.Scan(
		&id, &name, &description, &projectID, &triggerKind, &filterJSON,
		&targetBot, &actionKind, &promptTemplate, &execMode,
		&enabledInt, &trustedInt, &source,
		&cooldownSec, &maxPerHr, &maxChain,
		&lastTrigRaw, &createdRaw, &updatedRaw,
	); err != nil {
		return automations.Rule{}, err
	}
	var filter automations.TriggerFilter
	if err := json.Unmarshal([]byte(filterJSON), &filter); err != nil {
		return automations.Rule{}, fmt.Errorf("decode automation rule filter for %s: %w", id, err)
	}
	createdAt, _ := parseProjectStateTime(createdRaw, "created_at")
	updatedAt, _ := parseProjectStateTime(updatedRaw, "updated_at")
	lastTriggeredAt, _ := parseOptionalProjectStateTime(lastTrigRaw, "last_triggered_at")
	return automations.Rule{
		ID:                 id,
		Name:               name,
		Description:        description.String,
		ProjectID:          projectID.String,
		TriggerKind:        automations.TriggerKind(triggerKind),
		Filter:             filter,
		TargetBotID:        targetBot.String,
		ActionKind:         automations.ActionKind(actionKind),
		PromptTemplate:     promptTemplate.String,
		ExecutionMode:      automations.ExecutionMode(execMode),
		Enabled:            enabledInt == 1,
		Trusted:            trustedInt == 1,
		Source:             automations.RuleSource(source),
		CooldownSeconds:    int(cooldownSec),
		MaxTriggersPerHour: int(maxPerHr),
		MaxChainDepth:      int(maxChain),
		LastTriggeredAt:    lastTriggeredAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func scanAutomationExecution(sc rowScanner) (automations.Execution, error) {
	var (
		id, ruleID, triggerKind, entityKey, status, startedRaw string
		projectID, reason, summary, worktreeID, threadID       sql.NullString
		finishedRaw                                            sql.NullString
		chainDepth                                             int64
	)
	if err := sc.Scan(
		&id, &ruleID, &projectID, &triggerKind, &entityKey, &chainDepth,
		&status, &reason, &summary, &worktreeID, &threadID, &startedRaw, &finishedRaw,
	); err != nil {
		return automations.Execution{}, err
	}
	startedAt, _ := parseProjectStateTime(startedRaw, "started_at")
	finishedAt, _ := parseOptionalProjectStateTime(finishedRaw, "finished_at")
	return automations.Execution{
		ID:          id,
		RuleID:      ruleID,
		ProjectID:   projectID.String,
		TriggerKind: automations.TriggerKind(triggerKind),
		EntityKey:   entityKey,
		ChainDepth:  int(chainDepth),
		Status:      automations.ExecutionStatus(status),
		Reason:      reason.String,
		Summary:     summary.String,
		WorktreeID:  worktreeID.String,
		ThreadID:    threadID.String,
		StartedAt:   startedAt,
		FinishedAt:  finishedAt,
	}, nil
}
