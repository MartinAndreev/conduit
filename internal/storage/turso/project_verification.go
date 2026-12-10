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

// Verifications returns the verification evidence log persistence port.
func (s *Store) Verifications() projectstate.VerificationStore { return verificationStore{db: s.db} }

var _ projectstate.VerificationStore = verificationStore{}

type verificationStore struct{ db *sql.DB }

func (s verificationStore) Record(ctx context.Context, run projectstate.VerificationRun) (projectstate.VerificationRun, error) {
	run.StartedAt = run.StartedAt.UTC()
	run.FinishedAt = run.FinishedAt.UTC()
	row := model.VerificationRuns{
		ID:                     run.ID,
		ProjectID:              run.ProjectID,
		ThreadID:               optionalStringPtr(run.ThreadID),
		WorktreeID:             optionalStringPtr(run.WorktreeID),
		CommitSha:              optionalStringPtr(run.CommitSHA),
		Kind:                   string(run.Kind),
		Status:                 string(run.Status),
		Command:                run.Command,
		ExitCode:               run.ExitCode,
		DurationMs:             run.DurationMS,
		Summary:                run.Summary,
		EvidenceRef:            optionalStringPtr(run.EvidenceRef),
		RecordedByActor:        string(run.RecordedByActor),
		RecordedByID:           run.RecordedByID,
		RedactionPolicyVersion: run.RedactionPolicyVersion,
		StartedAt:              formatStoredTime(run.StartedAt),
		FinishedAt:             formatStoredTime(run.FinishedAt),
	}
	err := withImmediateWrite(ctx, s.db, "record verification run", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert verification run", table.VerificationRuns.INSERT(table.VerificationRuns.AllColumns).MODEL(row))
	})
	if err != nil {
		return projectstate.VerificationRun{}, err
	}
	return run, nil
}

func (s verificationStore) GetByID(ctx context.Context, projectID, id string) (projectstate.VerificationRun, error) {
	v := table.VerificationRuns
	query, args := selectProjections(verificationProjections()).FROM(v).
		WHERE(v.ID.EQ(jet.String(id)).AND(v.ProjectID.EQ(jet.String(projectID)))).Sql()
	var got projectstate.VerificationRun
	var found bool
	err := withReadSnapshot(ctx, s.db, "get verification run", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			return rows.Err()
		}
		got, err = scanVerificationRun(rows)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return projectstate.VerificationRun{}, err
	}
	if !found {
		return projectstate.VerificationRun{}, projectstate.ErrNotFound
	}
	return got, nil
}

func (s verificationStore) List(ctx context.Context, filter projectstate.VerificationFilter) ([]projectstate.VerificationRun, error) {
	v := table.VerificationRuns
	cond := v.ProjectID.EQ(jet.String(filter.ProjectID))
	if filter.ThreadID != "" {
		cond = cond.AND(v.ThreadID.EQ(jet.String(filter.ThreadID)))
	}
	if filter.WorktreeID != "" {
		cond = cond.AND(v.WorktreeID.EQ(jet.String(filter.WorktreeID)))
	}
	if filter.CommitSHA != "" {
		cond = cond.AND(v.CommitSha.EQ(jet.String(filter.CommitSHA)))
	}
	if filter.Kind != "" {
		cond = cond.AND(v.Kind.EQ(jet.String(string(filter.Kind))))
	}
	if filter.Status != "" {
		cond = cond.AND(v.Status.EQ(jet.String(string(filter.Status))))
	}
	stmt := selectProjections(verificationProjections()).
		FROM(v).
		WHERE(cond).
		ORDER_BY(v.FinishedAt.DESC(), v.ID.DESC())
	if filter.Limit > 0 {
		stmt = stmt.LIMIT(int64(filter.Limit))
	}
	query, args := stmt.Sql()
	var runs []projectstate.VerificationRun
	err := withReadSnapshot(ctx, s.db, "list verification runs", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanVerificationRun(rows)
			if err != nil {
				return err
			}
			runs = append(runs, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return runs, nil
}

// PruneBefore removes verification runs finished strictly before cutoff that
// are not referenced by any thread_handovers.last_verification_id.
func (s verificationStore) PruneBefore(ctx context.Context, projectID string, cutoff time.Time) (int64, error) {
	v, h := table.VerificationRuns, table.ThreadHandovers
	referenced := jet.EXISTS(
		jet.SELECT(jet.Int(1)).FROM(h).WHERE(
			h.LastVerificationID.EQ(v.ID).AND(h.ProjectID.EQ(v.ProjectID)),
		),
	)
	cond := v.FinishedAt.LT(jet.String(formatStoredTime(cutoff))).AND(jet.NOT(referenced))
	if projectID != "" {
		cond = cond.AND(v.ProjectID.EQ(jet.String(projectID)))
	}
	query, args := v.DELETE().WHERE(cond).Sql()
	var deleted int64
	err := withImmediateWrite(ctx, s.db, "prune verification runs", func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("delete old verification runs: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect pruned verification count: %w", err)
		}
		deleted = n
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func verificationProjections() []jet.Projection {
	v := table.VerificationRuns
	return []jet.Projection{
		v.ID, v.ProjectID, v.ThreadID, v.WorktreeID, v.CommitSha, v.Kind, v.Status,
		v.Command, v.ExitCode, v.DurationMs, v.Summary, v.EvidenceRef,
		v.RecordedByActor, v.RecordedByID, v.RedactionPolicyVersion,
		v.StartedAt, v.FinishedAt,
	}
}

func scanVerificationRun(scanner interface{ Scan(...any) error }) (projectstate.VerificationRun, error) {
	var run projectstate.VerificationRun
	var threadID, worktreeID, commitSHA, evidenceRef sql.NullString
	var exitCode sql.NullInt64
	var startedAt, finishedAt string
	if err := scanner.Scan(
		&run.ID, &run.ProjectID, &threadID, &worktreeID, &commitSHA, &run.Kind,
		&run.Status, &run.Command, &exitCode, &run.DurationMS, &run.Summary,
		&evidenceRef, &run.RecordedByActor, &run.RecordedByID,
		&run.RedactionPolicyVersion, &startedAt, &finishedAt,
	); err != nil {
		return projectstate.VerificationRun{}, fmt.Errorf("scan verification run: %w", ErrUndecodableProjectStateRow)
	}
	run.ThreadID = threadID.String
	run.WorktreeID = worktreeID.String
	run.CommitSHA = commitSHA.String
	run.EvidenceRef = evidenceRef.String
	if exitCode.Valid {
		v := exitCode.Int64
		run.ExitCode = &v
	}
	var err error
	if run.StartedAt, err = parseProjectStateTime(startedAt, "verification started_at"); err != nil {
		return projectstate.VerificationRun{}, err
	}
	if run.FinishedAt, err = parseProjectStateTime(finishedAt, "verification finished_at"); err != nil {
		return projectstate.VerificationRun{}, err
	}
	return run, nil
}
