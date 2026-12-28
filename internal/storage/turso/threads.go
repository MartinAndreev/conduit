package turso

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	"github.com/MartinAndreev/conduit/internal/threads"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Threads returns the durable threads and worktree metadata persistence port.
func (s *Store) Threads() threads.Store { return threadsStore{db: s.db} }

var _ threads.Store = threadsStore{}

type threadsStore struct{ db *sql.DB }

func (s threadsStore) CreateThread(ctx context.Context, thread threads.Thread) (threads.Thread, error) {
	thread.CreatedAt = thread.CreatedAt.UTC()
	thread.UpdatedAt = thread.UpdatedAt.UTC()
	if thread.Version < 1 {
		thread.Version = 1
	}
	err := withImmediateWrite(ctx, s.db, "create thread", func(conn *sql.Conn) error {
		t := table.Threads
		// Check duplicate slug in project.
		var one int
		qSlug, aSlug := jet.SELECT(jet.Int(1)).FROM(t).WHERE(
			t.ProjectID.EQ(jet.String(thread.ProjectID)).AND(t.Slug.EQ(jet.String(thread.Slug))),
		).Sql()
		if found, err := scanOne(ctx, conn, "check thread slug", qSlug, aSlug, &one); err != nil {
			return err
		} else if found {
			return threads.ErrDuplicateSlug
		}
		// Check 1:1 task binding uniqueness.
		if thread.LinkedTaskKind != "" && thread.LinkedTaskID != "" {
			qTask, aTask := jet.SELECT(jet.Int(1)).FROM(t).WHERE(
				t.ProjectID.EQ(jet.String(thread.ProjectID)).
					AND(t.LinkedTaskKind.EQ(jet.String(string(thread.LinkedTaskKind)))).
					AND(t.LinkedTaskID.EQ(jet.String(thread.LinkedTaskID))),
			).Sql()
			if found, err := scanOne(ctx, conn, "check linked task", qTask, aTask, &one); err != nil {
				return err
			} else if found {
				return threads.ErrTaskAlreadyLinked
			}
		}

		row := model.Threads{
			ID:                    thread.ID,
			ProjectID:             thread.ProjectID,
			Kind:                  string(thread.Kind),
			Status:                string(thread.Status),
			Title:                 thread.Title,
			Slug:                  thread.Slug,
			IntegrationWorktreeID: optionalStringPtr(thread.IntegrationWorktreeID),
			BaseBranch:            optionalStringPtr(thread.BaseBranch),
			LinkedTaskKind:        optionalStringPtr(string(thread.LinkedTaskKind)),
			LinkedTaskID:          optionalStringPtr(thread.LinkedTaskID),
			Version:               thread.Version,
			CreatedAt:             formatStoredTime(thread.CreatedAt),
			UpdatedAt:             formatStoredTime(thread.UpdatedAt),
			PromotedAt:            optionalTimePtr(thread.PromotedAt),
			ArchivedAt:            optionalTimePtr(thread.ArchivedAt),
		}
		return execStatement(ctx, conn, "insert thread", t.INSERT(t.AllColumns).MODEL(row))
	})
	if err != nil {
		return threads.Thread{}, err
	}
	return thread, nil
}

func (s threadsStore) GetThread(ctx context.Context, projectID, threadID string) (threads.Thread, error) {
	t := table.Threads
	var got threads.Thread
	var found bool
	err := withReadSnapshot(ctx, s.db, "get thread", func(tx *sql.Tx) error {
		var err error
		got, found, err = readThreadRow(ctx, tx, t.ID.EQ(jet.String(threadID)).AND(t.ProjectID.EQ(jet.String(projectID))))
		return err
	})
	if err != nil {
		return threads.Thread{}, err
	}
	if !found {
		return threads.Thread{}, threads.ErrNotFound
	}
	return got, nil
}

func (s threadsStore) FindThreadByTask(ctx context.Context, projectID string, kind threads.LinkedTaskKind, taskID string) (threads.Thread, bool, error) {
	t := table.Threads
	var got threads.Thread
	var found bool
	err := withReadSnapshot(ctx, s.db, "find thread by task", func(tx *sql.Tx) error {
		var err error
		got, found, err = readThreadRow(ctx, tx,
			t.ProjectID.EQ(jet.String(projectID)).
				AND(t.LinkedTaskKind.EQ(jet.String(string(kind)))).
				AND(t.LinkedTaskID.EQ(jet.String(taskID))),
		)
		return err
	})
	return got, found, err
}

func (s threadsStore) ListThreads(ctx context.Context, filter threads.ThreadFilter) ([]threads.Thread, error) {
	t := table.Threads
	cond := t.ProjectID.EQ(jet.String(filter.ProjectID))
	if filter.Kind != "" {
		cond = cond.AND(t.Kind.EQ(jet.String(string(filter.Kind))))
	}
	if filter.Status != "" {
		cond = cond.AND(t.Status.EQ(jet.String(string(filter.Status))))
	}
	stmt := selectProjections(threadProjections()).FROM(t).WHERE(cond).ORDER_BY(t.UpdatedAt.DESC(), t.ID.ASC())
	if filter.Limit > 0 {
		stmt = stmt.LIMIT(int64(filter.Limit))
	}
	query, args := stmt.Sql()
	var items []threads.Thread
	err := withReadSnapshot(ctx, s.db, "list threads", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanThread(rows)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s threadsStore) UpdateThread(ctx context.Context, thread threads.Thread, expectedVersion int64) (threads.Thread, error) {
	if expectedVersion < 1 {
		return threads.Thread{}, fmt.Errorf("%w: expectedVersion must be >= 1", threads.ErrInvalidRequest)
	}
	thread.UpdatedAt = thread.UpdatedAt.UTC()
	nextVersion := expectedVersion + 1
	err := withImmediateWrite(ctx, s.db, "update thread", func(conn *sql.Conn) error {
		t := table.Threads
		existing, found, err := readThreadRow(ctx, conn,
			t.ID.EQ(jet.String(thread.ID)).AND(t.ProjectID.EQ(jet.String(thread.ProjectID))),
		)
		if err != nil {
			return err
		}
		if !found {
			return threads.ErrNotFound
		}
		if existing.Version != expectedVersion {
			return threads.ErrVersionConflict
		}
		if thread.LinkedTaskKind != "" && thread.LinkedTaskID != "" {
			var otherID string
			qTask, aTask := jet.SELECT(t.ID).FROM(t).WHERE(
				t.ProjectID.EQ(jet.String(thread.ProjectID)).
					AND(t.LinkedTaskKind.EQ(jet.String(string(thread.LinkedTaskKind)))).
					AND(t.LinkedTaskID.EQ(jet.String(thread.LinkedTaskID))).
					AND(t.ID.NOT_EQ(jet.String(thread.ID))),
			).Sql()
			if dup, err := scanOne(ctx, conn, "check linked task update", qTask, aTask, &otherID); err != nil {
				return err
			} else if dup {
				return threads.ErrTaskAlreadyLinked
			}
		}

		stmt := t.UPDATE(
			t.Kind, t.Status, t.Title, t.Slug, t.IntegrationWorktreeID, t.BaseBranch,
			t.LinkedTaskKind, t.LinkedTaskID, t.Version, t.UpdatedAt, t.PromotedAt, t.ArchivedAt,
		).MODEL(model.Threads{
			Kind:                  string(thread.Kind),
			Status:                string(thread.Status),
			Title:                 thread.Title,
			Slug:                  thread.Slug,
			IntegrationWorktreeID: optionalStringPtr(thread.IntegrationWorktreeID),
			BaseBranch:            optionalStringPtr(thread.BaseBranch),
			LinkedTaskKind:        optionalStringPtr(string(thread.LinkedTaskKind)),
			LinkedTaskID:          optionalStringPtr(thread.LinkedTaskID),
			Version:               nextVersion,
			UpdatedAt:             formatStoredTime(thread.UpdatedAt),
			PromotedAt:            optionalTimePtr(thread.PromotedAt),
			ArchivedAt:            optionalTimePtr(thread.ArchivedAt),
		}).WHERE(
			t.ID.EQ(jet.String(thread.ID)).
				AND(t.ProjectID.EQ(jet.String(thread.ProjectID))).
				AND(t.Version.EQ(jet.Int(expectedVersion))),
		)
		return execExpectingRows(ctx, conn, "update thread", stmt, 1, threads.ErrVersionConflict)
	})
	if err != nil {
		return threads.Thread{}, err
	}
	thread.Version = nextVersion
	return thread, nil
}

func (s threadsStore) UpsertWorktreeMetadata(ctx context.Context, meta threads.WorktreeMetadata) (threads.WorktreeMetadata, error) {
	meta.UpdatedAt = meta.UpdatedAt.UTC()
	var conflictFilesJSON string
	if len(meta.ConflictFiles) > 0 {
		raw, err := json.Marshal(meta.ConflictFiles)
		if err != nil {
			return threads.WorktreeMetadata{}, fmt.Errorf("encode conflict files: %w", err)
		}
		conflictFilesJSON = string(raw)
	}
	err := withImmediateWrite(ctx, s.db, "upsert worktree metadata", func(conn *sql.Conn) error {
		m := table.WorktreeMetadata
		_, found, err := readWorktreeMetadataRow(ctx, conn,
			m.WorktreeID.EQ(jet.String(meta.WorktreeID)).AND(m.ProjectID.EQ(jet.String(meta.ProjectID))),
		)
		if err != nil {
			return err
		}
		row := model.WorktreeMetadata{
			WorktreeID:        meta.WorktreeID,
			ProjectID:         meta.ProjectID,
			OwnerBotID:        optionalStringPtr(meta.OwnerBotID),
			ConflictFilesJSON: optionalStringPtr(conflictFilesJSON),
			ConflictMessage:   optionalStringPtr(meta.ConflictMessage),
			MergedIntoSha:     optionalStringPtr(meta.MergedIntoSHA),
			MergedAt:          optionalTimePtr(meta.MergedAt),
			UpdatedAt:         formatStoredTime(meta.UpdatedAt),
		}
		if !found {
			return execStatement(ctx, conn, "insert worktree metadata", m.INSERT(m.AllColumns).MODEL(row))
		}
		stmt := m.UPDATE(
			m.OwnerBotID, m.ConflictFilesJSON, m.ConflictMessage, m.MergedIntoSha, m.MergedAt, m.UpdatedAt,
		).MODEL(row).WHERE(
			m.WorktreeID.EQ(jet.String(meta.WorktreeID)).AND(m.ProjectID.EQ(jet.String(meta.ProjectID))),
		)
		return execExpectingRows(ctx, conn, "update worktree metadata", stmt, 1, threads.ErrNotFound)
	})
	if err != nil {
		return threads.WorktreeMetadata{}, err
	}
	return meta, nil
}

func (s threadsStore) GetWorktreeMetadata(ctx context.Context, projectID, worktreeID string) (threads.WorktreeMetadata, bool, error) {
	m := table.WorktreeMetadata
	var got threads.WorktreeMetadata
	var found bool
	err := withReadSnapshot(ctx, s.db, "get worktree metadata", func(tx *sql.Tx) error {
		var err error
		got, found, err = readWorktreeMetadataRow(ctx, tx,
			m.WorktreeID.EQ(jet.String(worktreeID)).AND(m.ProjectID.EQ(jet.String(projectID))),
		)
		return err
	})
	return got, found, err
}

func (s threadsStore) ListWorktreeMetadata(ctx context.Context, projectID string) ([]threads.WorktreeMetadata, error) {
	m := table.WorktreeMetadata
	query, args := selectProjections(worktreeMetadataProjections()).FROM(m).
		WHERE(m.ProjectID.EQ(jet.String(projectID))).
		ORDER_BY(m.UpdatedAt.DESC(), m.WorktreeID.ASC()).Sql()
	var out []threads.WorktreeMetadata
	err := withReadSnapshot(ctx, s.db, "list worktree metadata", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanWorktreeMetadata(rows)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func (s threadsStore) DeleteWorktreeMetadata(ctx context.Context, projectID, worktreeID string) error {
	return withImmediateWrite(ctx, s.db, "delete worktree metadata", func(conn *sql.Conn) error {
		m := table.WorktreeMetadata
		q, args := m.DELETE().WHERE(
			m.WorktreeID.EQ(jet.String(worktreeID)).AND(m.ProjectID.EQ(jet.String(projectID))),
		).Sql()
		_, err := conn.ExecContext(ctx, q, args...)
		return err
	})
}

func threadProjections() []jet.Projection {
	t := table.Threads
	return []jet.Projection{
		t.ID, t.ProjectID, t.Kind, t.Status, t.Title, t.Slug,
		t.IntegrationWorktreeID, t.BaseBranch, t.LinkedTaskKind, t.LinkedTaskID,
		t.Version, t.CreatedAt, t.UpdatedAt, t.PromotedAt, t.ArchivedAt,
	}
}

func readThreadRow(ctx context.Context, db database, cond jet.BoolExpression) (threads.Thread, bool, error) {
	t := table.Threads
	query, args := selectProjections(threadProjections()).FROM(t).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return threads.Thread{}, false, fmt.Errorf("read thread: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return threads.Thread{}, false, fmt.Errorf("read thread: %w", err)
		}
		return threads.Thread{}, false, nil
	}
	item, err := scanThread(rows)
	if err != nil {
		return threads.Thread{}, false, err
	}
	if err := rows.Close(); err != nil {
		return threads.Thread{}, false, fmt.Errorf("read thread: %w", err)
	}
	return item, true, nil
}

func scanThread(scanner interface{ Scan(...any) error }) (threads.Thread, error) {
	var (
		th                                           threads.Thread
		kind, status                                 string
		intWTID, baseBranch, taskKind, taskID        sql.NullString
		createdAt, updatedAt                         string
		promotedAt, archivedAt                       sql.NullString
	)
	if err := scanner.Scan(
		&th.ID, &th.ProjectID, &kind, &status, &th.Title, &th.Slug,
		&intWTID, &baseBranch, &taskKind, &taskID,
		&th.Version, &createdAt, &updatedAt, &promotedAt, &archivedAt,
	); err != nil {
		return threads.Thread{}, fmt.Errorf("scan thread: %w", ErrUndecodableProjectStateRow)
	}
	th.Kind = threads.ThreadKind(kind)
	th.Status = threads.ThreadStatus(status)
	th.IntegrationWorktreeID = intWTID.String
	th.BaseBranch = baseBranch.String
	th.LinkedTaskKind = threads.LinkedTaskKind(taskKind.String)
	th.LinkedTaskID = taskID.String
	var err error
	if th.CreatedAt, err = parseProjectStateTime(createdAt, "threads.created_at"); err != nil {
		return threads.Thread{}, err
	}
	if th.UpdatedAt, err = parseProjectStateTime(updatedAt, "threads.updated_at"); err != nil {
		return threads.Thread{}, err
	}
	if th.PromotedAt, err = parseOptionalProjectStateTime(promotedAt, "threads.promoted_at"); err != nil {
		return threads.Thread{}, err
	}
	if th.ArchivedAt, err = parseOptionalProjectStateTime(archivedAt, "threads.archived_at"); err != nil {
		return threads.Thread{}, err
	}
	return th, nil
}

func worktreeMetadataProjections() []jet.Projection {
	m := table.WorktreeMetadata
	return []jet.Projection{
		m.WorktreeID, m.ProjectID, m.OwnerBotID, m.ConflictFilesJSON,
		m.ConflictMessage, m.MergedIntoSha, m.MergedAt, m.UpdatedAt,
	}
}

func readWorktreeMetadataRow(ctx context.Context, db database, cond jet.BoolExpression) (threads.WorktreeMetadata, bool, error) {
	m := table.WorktreeMetadata
	query, args := selectProjections(worktreeMetadataProjections()).FROM(m).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return threads.WorktreeMetadata{}, false, fmt.Errorf("read worktree metadata: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return threads.WorktreeMetadata{}, false, fmt.Errorf("read worktree metadata: %w", err)
		}
		return threads.WorktreeMetadata{}, false, nil
	}
	item, err := scanWorktreeMetadata(rows)
	if err != nil {
		return threads.WorktreeMetadata{}, false, err
	}
	if err := rows.Close(); err != nil {
		return threads.WorktreeMetadata{}, false, fmt.Errorf("read worktree metadata: %w", err)
	}
	return item, true, nil
}

func scanWorktreeMetadata(scanner interface{ Scan(...any) error }) (threads.WorktreeMetadata, error) {
	var (
		meta                                             threads.WorktreeMetadata
		ownerBot, conflictFiles, conflictMsg, mergedSHA  sql.NullString
		mergedAt                                         sql.NullString
		updatedAt                                        string
	)
	if err := scanner.Scan(
		&meta.WorktreeID, &meta.ProjectID, &ownerBot, &conflictFiles,
		&conflictMsg, &mergedSHA, &mergedAt, &updatedAt,
	); err != nil {
		return threads.WorktreeMetadata{}, fmt.Errorf("scan worktree metadata: %w", ErrUndecodableProjectStateRow)
	}
	meta.OwnerBotID = ownerBot.String
	meta.ConflictMessage = conflictMsg.String
	meta.MergedIntoSHA = mergedSHA.String
	if strings.TrimSpace(conflictFiles.String) != "" {
		if err := json.Unmarshal([]byte(conflictFiles.String), &meta.ConflictFiles); err != nil {
			return threads.WorktreeMetadata{}, fmt.Errorf("decode worktree conflict files: %w", errors.Join(ErrUndecodableProjectStateRow, err))
		}
	}
	var err error
	if meta.MergedAt, err = parseOptionalProjectStateTime(mergedAt, "worktree_metadata.merged_at"); err != nil {
		return threads.WorktreeMetadata{}, err
	}
	if meta.UpdatedAt, err = parseProjectStateTime(updatedAt, "worktree_metadata.updated_at"); err != nil {
		return threads.WorktreeMetadata{}, err
	}
	return meta, nil
}
