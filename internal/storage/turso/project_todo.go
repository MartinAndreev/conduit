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

// Todos returns the thread TODO persistence port.
func (s *Store) Todos() projectstate.TodoStore { return todoStore{db: s.db} }

// Handovers returns the thread handover checkpoint persistence port.
func (s *Store) Handovers() projectstate.HandoverStore { return handoverStore{db: s.db} }

var (
	_ projectstate.TodoStore     = todoStore{}
	_ projectstate.HandoverStore = handoverStore{}
)

type todoStore struct{ db *sql.DB }

func (s todoStore) Create(ctx context.Context, todo projectstate.Todo) (projectstate.Todo, error) {
	todo.Version = 1
	todo.CreatedAt = todo.CreatedAt.UTC()
	todo.UpdatedAt = todo.UpdatedAt.UTC()
	row := model.ThreadTodos{
		ID:                     todo.ID,
		ProjectID:              todo.ProjectID,
		ThreadID:               todo.ThreadID,
		Ordinal:                todo.Ordinal,
		Title:                  todo.Title,
		Details:                optionalStringPtr(todo.Details),
		Status:                 string(todo.Status),
		OwnerBotID:             optionalStringPtr(todo.OwnerBotID),
		BlockerReason:          optionalStringPtr(todo.BlockerReason),
		RedactionPolicyVersion: todo.RedactionPolicyVersion,
		Version:                todo.Version,
		CreatedAt:              formatStoredTime(todo.CreatedAt),
		UpdatedAt:              formatStoredTime(todo.UpdatedAt),
		CompletedAt:            optionalTimePtr(todo.CompletedAt),
	}
	err := withImmediateWrite(ctx, s.db, "create thread todo", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert thread todo", table.ThreadTodos.INSERT(table.ThreadTodos.AllColumns).MODEL(row))
	})
	if err != nil {
		return projectstate.Todo{}, err
	}
	return todo, nil
}

func (s todoStore) Update(ctx context.Context, todo projectstate.Todo, expectedVersion int64) (projectstate.Todo, error) {
	var updated projectstate.Todo
	err := withImmediateWrite(ctx, s.db, "update thread todo", func(conn *sql.Conn) error {
		existing, found, err := readTodoRow(ctx, conn, todo.ProjectID, todo.ID)
		if err != nil {
			return err
		}
		decision := projectstate.DecideTodoWrite(projectstate.TodoWriteFacts{
			IsUpdate:        true,
			ExistingFound:   found,
			ExistingVersion: existing.Version,
			ExpectedVersion: expectedVersion,
			ProjectID:       todo.ProjectID,
			ThreadID:        todo.ThreadID,
			Ordinal:         todo.Ordinal,
			Title:           todo.Title,
			Details:         todo.Details,
			Status:          todo.Status,
			OwnerBotID:      todo.OwnerBotID,
			BlockerReason:   todo.BlockerReason,
			PolicyVersion:   todo.RedactionPolicyVersion,
			Now:             todo.UpdatedAt,
		})
		switch decision.Kind {
		case projectstate.TodoWriteAllowed:
		case projectstate.TodoWriteVersionConflict:
			return projectstate.ErrVersionConflict
		default:
			if !found {
				return projectstate.ErrNotFound
			}
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
		t := table.ThreadTodos
		nextVersion := existing.Version + 1
		updatedAt := todo.UpdatedAt.UTC()
		stmt := t.UPDATE(
			t.ThreadID, t.Ordinal, t.Title, t.Details, t.Status, t.OwnerBotID,
			t.BlockerReason, t.RedactionPolicyVersion, t.Version, t.UpdatedAt, t.CompletedAt,
		).MODEL(model.ThreadTodos{
			ThreadID:               todo.ThreadID,
			Ordinal:                todo.Ordinal,
			Title:                  todo.Title,
			Details:                optionalStringPtr(todo.Details),
			Status:                 string(todo.Status),
			OwnerBotID:             optionalStringPtr(todo.OwnerBotID),
			BlockerReason:          optionalStringPtr(todo.BlockerReason),
			RedactionPolicyVersion: todo.RedactionPolicyVersion,
			Version:                nextVersion,
			UpdatedAt:              formatStoredTime(updatedAt),
			CompletedAt:            optionalTimePtr(todo.CompletedAt),
		}).WHERE(
			t.ID.EQ(jet.String(todo.ID)).
				AND(t.ProjectID.EQ(jet.String(todo.ProjectID))).
				AND(t.Version.EQ(jet.Int(expectedVersion))),
		)
		if err := execExpectingRows(ctx, conn, "update thread todo", stmt, 1, projectstate.ErrVersionConflict); err != nil {
			return err
		}
		updated = todo
		updated.Version = nextVersion
		updated.CreatedAt = existing.CreatedAt
		updated.UpdatedAt = updatedAt
		return nil
	})
	if err != nil {
		return projectstate.Todo{}, err
	}
	return updated, nil
}

func (s todoStore) ReorderByThread(ctx context.Context, projectID, threadID string, orderedIDs []string, updatedAt time.Time) error {
	decision := projectstate.DecideTodoReorder(projectstate.TodoReorderFacts{
		ProjectID:  projectID,
		ThreadID:   threadID,
		OrderedIDs: orderedIDs,
		Now:        updatedAt,
	})
	if decision.Kind != projectstate.TodoReorderAllowed {
		return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
	}
	formatted := formatStoredTime(updatedAt)
	t := table.ThreadTodos
	return withImmediateWrite(ctx, s.db, "reorder thread todos", func(conn *sql.Conn) error {
		for index, id := range orderedIDs {
			stmt := t.UPDATE(t.Ordinal, t.Version, t.UpdatedAt).
				SET(jet.Int(int64(index)), t.Version.ADD(jet.Int(1)), jet.String(formatted)).
				WHERE(
					t.ID.EQ(jet.String(id)).
						AND(t.ProjectID.EQ(jet.String(projectID))).
						AND(t.ThreadID.EQ(jet.String(threadID))),
				)
			if err := execExpectingRows(ctx, conn, "reorder thread todo", stmt, 1, projectstate.ErrNotFound); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s todoStore) Get(ctx context.Context, projectID, id string) (projectstate.Todo, error) {
	var got projectstate.Todo
	var found bool
	err := withReadSnapshot(ctx, s.db, "get thread todo", func(tx *sql.Tx) error {
		var err error
		got, found, err = readTodoRow(ctx, tx, projectID, id)
		return err
	})
	if err != nil {
		return projectstate.Todo{}, err
	}
	if !found {
		return projectstate.Todo{}, projectstate.ErrNotFound
	}
	return got, nil
}

func (s todoStore) ListByThread(ctx context.Context, projectID, threadID string, filter projectstate.TodoFilter) ([]projectstate.Todo, error) {
	if !projectstate.ValidTodoStatusesCheck(filter.Statuses) {
		return nil, fmt.Errorf("%w: invalid status filter", projectstate.ErrInvalidRequest)
	}
	t := table.ThreadTodos
	cond := t.ProjectID.EQ(jet.String(projectID)).AND(t.ThreadID.EQ(jet.String(threadID)))
	if len(filter.Statuses) > 0 {
		statusVals := make([]jet.Expression, len(filter.Statuses))
		for i, st := range filter.Statuses {
			statusVals[i] = jet.String(string(st))
		}
		cond = cond.AND(t.Status.IN(statusVals...))
	}
	stmt := selectProjections(todoProjections()).
		FROM(t).
		WHERE(cond).
		ORDER_BY(t.Ordinal.ASC(), t.CreatedAt.ASC(), t.ID.ASC())
	query, args := stmt.Sql()
	var result []projectstate.Todo
	err := withReadSnapshot(ctx, s.db, "list thread todos", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanTodo(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s todoStore) Delete(ctx context.Context, projectID, id string) error {
	t := table.ThreadTodos
	stmt := t.DELETE().WHERE(t.ID.EQ(jet.String(id)).AND(t.ProjectID.EQ(jet.String(projectID))))
	return withImmediateWrite(ctx, s.db, "delete thread todo", func(conn *sql.Conn) error {
		return execExpectingRows(ctx, conn, "delete thread todo", stmt, 1, projectstate.ErrNotFound)
	})
}

func todoProjections() []jet.Projection {
	t := table.ThreadTodos
	return []jet.Projection{
		t.ID, t.ProjectID, t.ThreadID, t.Ordinal, t.Title, t.Details, t.Status,
		t.OwnerBotID, t.BlockerReason, t.RedactionPolicyVersion, t.Version,
		t.CreatedAt, t.UpdatedAt, t.CompletedAt,
	}
}

func readTodoRow(ctx context.Context, db database, projectID, id string) (projectstate.Todo, bool, error) {
	t := table.ThreadTodos
	query, args := selectProjections(todoProjections()).FROM(t).
		WHERE(t.ID.EQ(jet.String(id)).AND(t.ProjectID.EQ(jet.String(projectID)))).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return projectstate.Todo{}, false, fmt.Errorf("read thread todo: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return projectstate.Todo{}, false, fmt.Errorf("read thread todo: %w", err)
		}
		return projectstate.Todo{}, false, nil
	}
	item, err := scanTodo(rows)
	if err != nil {
		return projectstate.Todo{}, false, err
	}
	if err := rows.Close(); err != nil {
		return projectstate.Todo{}, false, fmt.Errorf("read thread todo: %w", err)
	}
	return item, true, nil
}

func scanTodo(scanner interface{ Scan(...any) error }) (projectstate.Todo, error) {
	var item projectstate.Todo
	var details, ownerBot, blocker, completedAt sql.NullString
	var createdAt, updatedAt string
	if err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.ThreadID, &item.Ordinal, &item.Title,
		&details, &item.Status, &ownerBot, &blocker, &item.RedactionPolicyVersion,
		&item.Version, &createdAt, &updatedAt, &completedAt,
	); err != nil {
		return projectstate.Todo{}, fmt.Errorf("scan thread todo: %w", ErrUndecodableProjectStateRow)
	}
	item.Details, item.OwnerBotID, item.BlockerReason = details.String, ownerBot.String, blocker.String
	var err error
	if item.CreatedAt, err = parseProjectStateTime(createdAt, "todo created_at"); err != nil {
		return projectstate.Todo{}, err
	}
	if item.UpdatedAt, err = parseProjectStateTime(updatedAt, "todo updated_at"); err != nil {
		return projectstate.Todo{}, err
	}
	if item.CompletedAt, err = parseOptionalProjectStateTime(completedAt, "todo completed_at"); err != nil {
		return projectstate.Todo{}, err
	}
	return item, nil
}

type handoverStore struct{ db *sql.DB }

func (s handoverStore) Append(ctx context.Context, handover projectstate.Handover) (projectstate.Handover, error) {
	var stored projectstate.Handover
	err := withImmediateWrite(ctx, s.db, "append thread handover", func(conn *sql.Conn) error {
		verificationFound := true
		if handover.LastVerificationID != "" {
			var err error
			verificationFound, err = verificationExists(ctx, conn, handover.ProjectID, handover.LastVerificationID)
			if err != nil {
				return err
			}
		}
		decision := projectstate.DecideHandoverWrite(projectstate.HandoverWriteFacts{
			ProjectID:          handover.ProjectID,
			ThreadID:           handover.ThreadID,
			AuthorActor:        handover.AuthorActor,
			AuthorID:           handover.AuthorID,
			WorktreeID:         handover.WorktreeID,
			BranchName:         handover.BranchName,
			CommitSHA:          handover.CommitSHA,
			Summary:            handover.Summary,
			CurrentState:       handover.CurrentState,
			NextStep:           handover.NextStep,
			OpenRisks:          handover.OpenRisks,
			LastVerificationID: handover.LastVerificationID,
			VerificationFound:  verificationFound,
			PolicyVersion:      handover.RedactionPolicyVersion,
			Now:                handover.CreatedAt,
		})
		switch decision.Kind {
		case projectstate.HandoverWriteAllowed:
		case projectstate.HandoverWriteVerificationMissing:
			return projectstate.ErrVerificationNotFound
		default:
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
		h := table.ThreadHandovers
		seqQuery, seqArgs := jet.SELECT(jet.COALESCE(jet.MAX(h.Sequence), jet.Int(0))).
			FROM(h).
			WHERE(h.ProjectID.EQ(jet.String(handover.ProjectID)).AND(h.ThreadID.EQ(jet.String(handover.ThreadID)))).Sql()
		var lastSeq int64
		if err := conn.QueryRowContext(ctx, seqQuery, seqArgs...).Scan(&lastSeq); err != nil {
			return fmt.Errorf("read handover sequence: %w", err)
		}
		nextSeq := lastSeq + 1
		createdAt := handover.CreatedAt.UTC()
		row := model.ThreadHandovers{
			ID:                     handover.ID,
			ProjectID:              handover.ProjectID,
			ThreadID:               handover.ThreadID,
			Sequence:               nextSeq,
			AuthorActor:            string(handover.AuthorActor),
			AuthorID:               handover.AuthorID,
			WorktreeID:             optionalStringPtr(handover.WorktreeID),
			BranchName:             optionalStringPtr(handover.BranchName),
			CommitSha:              optionalStringPtr(handover.CommitSHA),
			Summary:                handover.Summary,
			CurrentState:           handover.CurrentState,
			NextStep:               handover.NextStep,
			OpenRisks:              optionalStringPtr(handover.OpenRisks),
			LastVerificationID:     optionalStringPtr(handover.LastVerificationID),
			RedactionPolicyVersion: handover.RedactionPolicyVersion,
			CreatedAt:              formatStoredTime(createdAt),
		}
		if err := execStatement(ctx, conn, "insert thread handover", h.INSERT(h.AllColumns).MODEL(row)); err != nil {
			return err
		}
		stored = handover
		stored.Sequence = nextSeq
		stored.CreatedAt = createdAt
		return nil
	})
	if err != nil {
		return projectstate.Handover{}, err
	}
	return stored, nil
}

func (s handoverStore) GetLatest(ctx context.Context, projectID, threadID string) (projectstate.Handover, error) {
	items, err := s.ListByThread(ctx, projectID, threadID, 1)
	if err != nil {
		return projectstate.Handover{}, err
	}
	if len(items) == 0 {
		return projectstate.Handover{}, projectstate.ErrNotFound
	}
	return items[0], nil
}

func (s handoverStore) ListByThread(ctx context.Context, projectID, threadID string, limit int) ([]projectstate.Handover, error) {
	h := table.ThreadHandovers
	stmt := selectProjections(handoverProjections()).
		FROM(h).
		WHERE(h.ProjectID.EQ(jet.String(projectID)).AND(h.ThreadID.EQ(jet.String(threadID)))).
		ORDER_BY(h.Sequence.DESC())
	if limit > 0 {
		stmt = stmt.LIMIT(int64(limit))
	}
	query, args := stmt.Sql()
	var result []projectstate.Handover
	err := withReadSnapshot(ctx, s.db, "list thread handovers", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanHandover(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func handoverProjections() []jet.Projection {
	h := table.ThreadHandovers
	return []jet.Projection{
		h.ID, h.ProjectID, h.ThreadID, h.Sequence, h.AuthorActor, h.AuthorID,
		h.WorktreeID, h.BranchName, h.CommitSha, h.Summary, h.CurrentState,
		h.NextStep, h.OpenRisks, h.LastVerificationID, h.RedactionPolicyVersion,
		h.CreatedAt,
	}
}

func scanHandover(scanner interface{ Scan(...any) error }) (projectstate.Handover, error) {
	var item projectstate.Handover
	var worktreeID, branchName, commitSHA, openRisks, lastVerificationID sql.NullString
	var createdAt string
	if err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.ThreadID, &item.Sequence, &item.AuthorActor,
		&item.AuthorID, &worktreeID, &branchName, &commitSHA, &item.Summary,
		&item.CurrentState, &item.NextStep, &openRisks, &lastVerificationID,
		&item.RedactionPolicyVersion, &createdAt,
	); err != nil {
		return projectstate.Handover{}, fmt.Errorf("scan thread handover: %w", ErrUndecodableProjectStateRow)
	}
	item.WorktreeID = worktreeID.String
	item.BranchName = branchName.String
	item.CommitSHA = commitSHA.String
	item.OpenRisks = openRisks.String
	item.LastVerificationID = lastVerificationID.String
	var err error
	if item.CreatedAt, err = parseProjectStateTime(createdAt, "handover created_at"); err != nil {
		return projectstate.Handover{}, err
	}
	return item, nil
}

func verificationExists(ctx context.Context, db database, projectID, id string) (bool, error) {
	v := table.VerificationRuns
	query, args := jet.SELECT(jet.Int(1)).FROM(v).
		WHERE(v.ID.EQ(jet.String(id)).AND(v.ProjectID.EQ(jet.String(projectID)))).Sql()
	var one int
	return scanOne(ctx, db, "check verification exists", query, args, &one)
}
