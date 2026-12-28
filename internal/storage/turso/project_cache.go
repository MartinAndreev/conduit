package turso

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// WorktreeCache returns the worktree and PR/CI cache persistence port.
func (s *Store) WorktreeCache() projectstate.WorktreeCacheStore { return worktreeCacheStore{db: s.db} }

var _ projectstate.WorktreeCacheStore = worktreeCacheStore{}

type worktreeCacheStore struct{ db *sql.DB }

// UpsertWorktree inserts or updates in place by (project_id, canonical_path),
// preserving existing id and bumping version so composite FKs from
// pull_request_cache and child worktrees remain valid.
func (s worktreeCacheStore) UpsertWorktree(ctx context.Context, worktree projectstate.WorktreeCache, expectedVersion int64) (projectstate.WorktreeCache, error) {
	var stored projectstate.WorktreeCache
	err := withImmediateWrite(ctx, s.db, "upsert worktree cache", func(conn *sql.Conn) error {
		w := table.WorktreeCache
		existing, found, err := readWorktreeRow(ctx, conn,
			w.ProjectID.EQ(jet.String(worktree.ProjectID)).AND(w.CanonicalPath.EQ(jet.String(worktree.CanonicalPath))),
		)
		if err != nil {
			return err
		}
		parentFound := true
		if worktree.ParentWorktreeID != "" {
			parentFound, err = worktreeExists(ctx, conn, worktree.ProjectID, worktree.ParentWorktreeID)
			if err != nil {
				return err
			}
		}
		decision := projectstate.DecideWorktreeCacheWrite(projectstate.WorktreeCacheWriteFacts{
			ExistingFound:    found,
			ExistingID:       existing.ID,
			ExistingVersion:  existing.Version,
			ExpectedVersion:  expectedVersion,
			ProjectID:        worktree.ProjectID,
			ThreadID:         worktree.ThreadID,
			ParentWorktreeID: worktree.ParentWorktreeID,
			ParentFound:      parentFound,
			Role:             worktree.Role,
			CanonicalPath:    worktree.CanonicalPath,
			BranchName:       worktree.BranchName,
			BaseBranch:       worktree.BaseBranch,
			HeadCommitSHA:    worktree.HeadCommitSHA,
			Availability:     worktree.Availability,
			SyncedAt:         worktree.SyncedAt,
		})
		switch decision.Kind {
		case projectstate.WorktreeCacheInsert:
			syncedAt := worktree.SyncedAt.UTC()
			row := model.WorktreeCache{
				ID:               worktree.ID,
				ProjectID:        worktree.ProjectID,
				ThreadID:         optionalStringPtr(worktree.ThreadID),
				ParentWorktreeID: optionalStringPtr(worktree.ParentWorktreeID),
				Role:             string(worktree.Role),
				CanonicalPath:    worktree.CanonicalPath,
				BranchName:       worktree.BranchName,
				BaseBranch:       optionalStringPtr(worktree.BaseBranch),
				HeadCommitSha:    optionalStringPtr(worktree.HeadCommitSHA),
				Dirty:            boolToInt64(worktree.Dirty),
				Availability:     string(worktree.Availability),
				Version:          1,
				SyncedAt:         formatStoredTime(syncedAt),
			}
			if err := execStatement(ctx, conn, "insert worktree cache", w.INSERT(w.AllColumns).MODEL(row)); err != nil {
				return err
			}
			stored = worktree
			stored.Version = 1
			stored.SyncedAt = syncedAt
			return nil
		case projectstate.WorktreeCacheUpdateInPlace:
			nextVersion := existing.Version + 1
			syncedAt := worktree.SyncedAt.UTC()
			stmt := w.UPDATE(
				w.ThreadID, w.ParentWorktreeID, w.Role, w.BranchName, w.BaseBranch,
				w.HeadCommitSha, w.Dirty, w.Availability, w.Version, w.SyncedAt,
			).MODEL(model.WorktreeCache{
				ThreadID:         optionalStringPtr(worktree.ThreadID),
				ParentWorktreeID: optionalStringPtr(worktree.ParentWorktreeID),
				Role:             string(worktree.Role),
				BranchName:       worktree.BranchName,
				BaseBranch:       optionalStringPtr(worktree.BaseBranch),
				HeadCommitSha:    optionalStringPtr(worktree.HeadCommitSHA),
				Dirty:            boolToInt64(worktree.Dirty),
				Availability:     string(worktree.Availability),
				Version:          nextVersion,
				SyncedAt:         formatStoredTime(syncedAt),
			}).WHERE(
				w.ID.EQ(jet.String(existing.ID)).
					AND(w.ProjectID.EQ(jet.String(worktree.ProjectID))).
					AND(w.Version.EQ(jet.Int(existing.Version))),
			)
			if err := execExpectingRows(ctx, conn, "update worktree cache", stmt, 1, projectstate.ErrVersionConflict); err != nil {
				return err
			}
			stored = worktree
			stored.ID = existing.ID
			stored.Version = nextVersion
			stored.SyncedAt = syncedAt
			return nil
		case projectstate.WorktreeCacheParentMissing:
			return projectstate.ErrParentWorktreeNotFound
		case projectstate.WorktreeCacheVersionConflict:
			return projectstate.ErrVersionConflict
		default:
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
	})
	if err != nil {
		return projectstate.WorktreeCache{}, err
	}
	return stored, nil
}

func (s worktreeCacheStore) GetWorktree(ctx context.Context, projectID, id string) (projectstate.WorktreeCache, error) {
	w := table.WorktreeCache
	var got projectstate.WorktreeCache
	var found bool
	err := withReadSnapshot(ctx, s.db, "get worktree cache", func(tx *sql.Tx) error {
		var err error
		got, found, err = readWorktreeRow(ctx, tx, w.ID.EQ(jet.String(id)).AND(w.ProjectID.EQ(jet.String(projectID))))
		return err
	})
	if err != nil {
		return projectstate.WorktreeCache{}, err
	}
	if !found {
		return projectstate.WorktreeCache{}, projectstate.ErrNotFound
	}
	return got, nil
}

func (s worktreeCacheStore) ListWorktrees(ctx context.Context, projectID, threadID string) ([]projectstate.WorktreeCache, error) {
	w := table.WorktreeCache
	cond := w.ProjectID.EQ(jet.String(projectID))
	if threadID != "" {
		cond = cond.AND(w.ThreadID.EQ(jet.String(threadID)))
	}
	query, args := selectProjections(worktreeProjections()).FROM(w).WHERE(cond).ORDER_BY(w.SyncedAt.DESC(), w.ID.ASC()).Sql()
	var items []projectstate.WorktreeCache
	err := withReadSnapshot(ctx, s.db, "list worktree cache", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanWorktree(rows)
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

// DeleteWorktree refuses when child worktrees still reference id; otherwise it
// detaches dependent pull_request_cache rows (worktree_id = NULL) and deletes
// the worktree row in one BEGIN IMMEDIATE transaction.
func (s worktreeCacheStore) DeleteWorktree(ctx context.Context, projectID, id string) (int64, error) {
	var detachedPRs int64
	err := withImmediateWrite(ctx, s.db, "delete worktree cache", func(conn *sql.Conn) error {
		found, err := worktreeExists(ctx, conn, projectID, id)
		if err != nil {
			return err
		}
		var childCount int64
		if found {
			w := table.WorktreeCache
			q, args := jet.SELECT(jet.COUNT(jet.STAR)).FROM(w).WHERE(
				w.ProjectID.EQ(jet.String(projectID)).AND(w.ParentWorktreeID.EQ(jet.String(id))),
			).Sql()
			if err := conn.QueryRowContext(ctx, q, args...).Scan(&childCount); err != nil {
				return fmt.Errorf("count child worktrees: %w", err)
			}
		}
		decision := projectstate.DecideWorktreeDelete(projectstate.WorktreeDeleteFacts{
			ProjectID:  projectID,
			WorktreeID: id,
			Found:      found,
			ChildCount: childCount,
		})
		switch decision.Kind {
		case projectstate.WorktreeDeleteAllowed:
		case projectstate.WorktreeDeleteNotFound:
			return projectstate.ErrNotFound
		case projectstate.WorktreeDeleteHasChildren:
			return projectstate.ErrWorktreeHasChildren
		default:
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
		pr := table.PullRequestCache
		detachQuery, detachArgs := pr.UPDATE(pr.WorktreeID, pr.Version).
			SET(jet.NULL, pr.Version.ADD(jet.Int(1))).
			WHERE(pr.ProjectID.EQ(jet.String(projectID)).AND(pr.WorktreeID.EQ(jet.String(id)))).Sql()
		res, err := conn.ExecContext(ctx, detachQuery, detachArgs...)
		if err != nil {
			return fmt.Errorf("detach pull request cache worktree: %w", err)
		}
		detachedPRs, err = res.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect detached pull request count: %w", err)
		}
		w := table.WorktreeCache
		delStmt := w.DELETE().WHERE(w.ID.EQ(jet.String(id)).AND(w.ProjectID.EQ(jet.String(projectID))))
		return execExpectingRows(ctx, conn, "delete worktree cache", delStmt, 1, projectstate.ErrNotFound)
	})
	if err != nil {
		return 0, err
	}
	return detachedPRs, nil
}

// UpsertPullRequest inserts or updates in place by (project_id, provider,
// external_id), preserving existing id and bumping version.
func (s worktreeCacheStore) UpsertPullRequest(ctx context.Context, pr projectstate.PullRequestCache, expectedVersion int64) (projectstate.PullRequestCache, error) {
	var stored projectstate.PullRequestCache
	err := withImmediateWrite(ctx, s.db, "upsert pull request cache", func(conn *sql.Conn) error {
		p := table.PullRequestCache
		existing, found, err := readPRRow(ctx, conn,
			p.ProjectID.EQ(jet.String(pr.ProjectID)).
				AND(p.Provider.EQ(jet.String(string(pr.Provider)))).
				AND(p.ExternalID.EQ(jet.String(pr.ExternalID))),
		)
		if err != nil {
			return err
		}
		wtFound := true
		if pr.WorktreeID != "" {
			wtFound, err = worktreeExists(ctx, conn, pr.ProjectID, pr.WorktreeID)
			if err != nil {
				return err
			}
		}
		decision := projectstate.DecidePRCacheWrite(projectstate.PRCacheWriteFacts{
			ExistingFound:         found,
			ExistingVersion:       existing.Version,
			ExpectedVersion:       expectedVersion,
			ProjectID:             pr.ProjectID,
			ThreadID:              pr.ThreadID,
			WorktreeID:            pr.WorktreeID,
			WorktreeFound:         wtFound,
			Provider:              pr.Provider,
			ExternalID:            pr.ExternalID,
			SanitizedURL:          pr.URL,
			Title:                 pr.Title,
			HeadBranch:            pr.HeadBranch,
			BaseBranch:            pr.BaseBranch,
			State:                 pr.State,
			CIStatus:              pr.CIStatus,
			UnresolvedReviewCount: pr.UnresolvedReviewCount,
			PolicyVersion:         pr.RedactionPolicyVersion,
			SyncedAt:              pr.SyncedAt,
		})
		switch decision.Kind {
		case projectstate.PRCacheInsert:
			syncedAt := pr.SyncedAt.UTC()
			row := model.PullRequestCache{
				ID:                     pr.ID,
				ProjectID:              pr.ProjectID,
				ThreadID:               optionalStringPtr(pr.ThreadID),
				WorktreeID:             optionalStringPtr(pr.WorktreeID),
				Provider:               string(pr.Provider),
				ExternalID:             pr.ExternalID,
				URL:                    pr.URL,
				Title:                  pr.Title,
				HeadBranch:             pr.HeadBranch,
				BaseBranch:             pr.BaseBranch,
				State:                  string(pr.State),
				CiStatus:               string(pr.CIStatus),
				HasMergeConflicts:      boolToInt64(pr.HasMergeConflicts),
				UnresolvedReviewCount:  pr.UnresolvedReviewCount,
				RedactionPolicyVersion: pr.RedactionPolicyVersion,
				Version:                1,
				SyncedAt:               formatStoredTime(syncedAt),
			}
			if err := execStatement(ctx, conn, "insert pull request cache", p.INSERT(p.AllColumns).MODEL(row)); err != nil {
				return err
			}
			stored = pr
			stored.Version = 1
			stored.SyncedAt = syncedAt
			return nil
		case projectstate.PRCacheUpdateInPlace:
			nextVersion := existing.Version + 1
			syncedAt := pr.SyncedAt.UTC()
			stmt := p.UPDATE(
				p.ThreadID, p.WorktreeID, p.URL, p.Title, p.HeadBranch, p.BaseBranch,
				p.State, p.CiStatus, p.HasMergeConflicts, p.UnresolvedReviewCount,
				p.RedactionPolicyVersion, p.Version, p.SyncedAt,
			).MODEL(model.PullRequestCache{
				ThreadID:               optionalStringPtr(pr.ThreadID),
				WorktreeID:             optionalStringPtr(pr.WorktreeID),
				URL:                    pr.URL,
				Title:                  pr.Title,
				HeadBranch:             pr.HeadBranch,
				BaseBranch:             pr.BaseBranch,
				State:                  string(pr.State),
				CiStatus:               string(pr.CIStatus),
				HasMergeConflicts:      boolToInt64(pr.HasMergeConflicts),
				UnresolvedReviewCount:  pr.UnresolvedReviewCount,
				RedactionPolicyVersion: pr.RedactionPolicyVersion,
				Version:                nextVersion,
				SyncedAt:               formatStoredTime(syncedAt),
			}).WHERE(
				p.ID.EQ(jet.String(existing.ID)).
					AND(p.ProjectID.EQ(jet.String(pr.ProjectID))).
					AND(p.Version.EQ(jet.Int(existing.Version))),
			)
			if err := execExpectingRows(ctx, conn, "update pull request cache", stmt, 1, projectstate.ErrVersionConflict); err != nil {
				return err
			}
			stored = pr
			stored.ID = existing.ID
			stored.Version = nextVersion
			stored.SyncedAt = syncedAt
			return nil
		case projectstate.PRCacheWorktreeMissing:
			return projectstate.ErrWorktreeNotFound
		case projectstate.PRCacheVersionConflict:
			return projectstate.ErrVersionConflict
		default:
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
	})
	if err != nil {
		return projectstate.PullRequestCache{}, err
	}
	return stored, nil
}

func (s worktreeCacheStore) GetPullRequest(ctx context.Context, projectID, id string) (projectstate.PullRequestCache, error) {
	p := table.PullRequestCache
	var got projectstate.PullRequestCache
	var found bool
	err := withReadSnapshot(ctx, s.db, "get pull request cache", func(tx *sql.Tx) error {
		var err error
		got, found, err = readPRRow(ctx, tx, p.ID.EQ(jet.String(id)).AND(p.ProjectID.EQ(jet.String(projectID))))
		return err
	})
	if err != nil {
		return projectstate.PullRequestCache{}, err
	}
	if !found {
		return projectstate.PullRequestCache{}, projectstate.ErrNotFound
	}
	return got, nil
}

func (s worktreeCacheStore) ListPullRequests(ctx context.Context, filter projectstate.PRFilter) ([]projectstate.PullRequestCache, error) {
	p := table.PullRequestCache
	cond := p.ProjectID.EQ(jet.String(filter.ProjectID))
	if filter.ThreadID != "" {
		cond = cond.AND(p.ThreadID.EQ(jet.String(filter.ThreadID)))
	}
	if filter.WorktreeID != "" {
		cond = cond.AND(p.WorktreeID.EQ(jet.String(filter.WorktreeID)))
	}
	if filter.State != "" {
		cond = cond.AND(p.State.EQ(jet.String(string(filter.State))))
	}
	stmt := selectProjections(prProjections()).FROM(p).WHERE(cond).ORDER_BY(p.SyncedAt.DESC(), p.ID.ASC())
	if filter.Limit > 0 {
		stmt = stmt.LIMIT(int64(filter.Limit))
	}
	query, args := stmt.Sql()
	var items []projectstate.PullRequestCache
	err := withReadSnapshot(ctx, s.db, "list pull request cache", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanPR(rows)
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

func worktreeExists(ctx context.Context, db database, projectID, id string) (bool, error) {
	w := table.WorktreeCache
	query, args := jet.SELECT(jet.Int(1)).FROM(w).WHERE(
		w.ID.EQ(jet.String(id)).AND(w.ProjectID.EQ(jet.String(projectID))),
	).Sql()
	var one int
	return scanOne(ctx, db, "check worktree exists", query, args, &one)
}

func worktreeProjections() []jet.Projection {
	w := table.WorktreeCache
	return []jet.Projection{
		w.ID, w.ProjectID, w.ThreadID, w.ParentWorktreeID, w.Role, w.CanonicalPath,
		w.BranchName, w.BaseBranch, w.HeadCommitSha, w.Dirty, w.Availability,
		w.Version, w.SyncedAt,
	}
}

func readWorktreeRow(ctx context.Context, db database, cond jet.BoolExpression) (projectstate.WorktreeCache, bool, error) {
	w := table.WorktreeCache
	query, args := selectProjections(worktreeProjections()).FROM(w).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return projectstate.WorktreeCache{}, false, fmt.Errorf("read worktree cache: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return projectstate.WorktreeCache{}, false, fmt.Errorf("read worktree cache: %w", err)
		}
		return projectstate.WorktreeCache{}, false, nil
	}
	item, err := scanWorktree(rows)
	if err != nil {
		return projectstate.WorktreeCache{}, false, err
	}
	if err := rows.Close(); err != nil {
		return projectstate.WorktreeCache{}, false, fmt.Errorf("read worktree cache: %w", err)
	}
	return item, true, nil
}

func scanWorktree(scanner interface{ Scan(...any) error }) (projectstate.WorktreeCache, error) {
	var wt projectstate.WorktreeCache
	var threadID, parentID, baseBranch, headSHA sql.NullString
	var dirty int64
	var syncedAt string
	if err := scanner.Scan(
		&wt.ID, &wt.ProjectID, &threadID, &parentID, &wt.Role, &wt.CanonicalPath,
		&wt.BranchName, &baseBranch, &headSHA, &dirty, &wt.Availability,
		&wt.Version, &syncedAt,
	); err != nil {
		return projectstate.WorktreeCache{}, fmt.Errorf("scan worktree cache: %w", ErrUndecodableProjectStateRow)
	}
	wt.ThreadID = threadID.String
	wt.ParentWorktreeID = parentID.String
	wt.BaseBranch = baseBranch.String
	wt.HeadCommitSHA = headSHA.String
	wt.Dirty = dirty != 0
	var err error
	if wt.SyncedAt, err = parseProjectStateTime(syncedAt, "worktree synced_at"); err != nil {
		return projectstate.WorktreeCache{}, err
	}
	return wt, nil
}

func prProjections() []jet.Projection {
	p := table.PullRequestCache
	return []jet.Projection{
		p.ID, p.ProjectID, p.ThreadID, p.WorktreeID, p.Provider, p.ExternalID,
		p.URL, p.Title, p.HeadBranch, p.BaseBranch, p.State, p.CiStatus,
		p.HasMergeConflicts, p.UnresolvedReviewCount, p.RedactionPolicyVersion,
		p.Version, p.SyncedAt,
	}
}

func readPRRow(ctx context.Context, db database, cond jet.BoolExpression) (projectstate.PullRequestCache, bool, error) {
	p := table.PullRequestCache
	query, args := selectProjections(prProjections()).FROM(p).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return projectstate.PullRequestCache{}, false, fmt.Errorf("read pull request cache: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return projectstate.PullRequestCache{}, false, fmt.Errorf("read pull request cache: %w", err)
		}
		return projectstate.PullRequestCache{}, false, nil
	}
	item, err := scanPR(rows)
	if err != nil {
		return projectstate.PullRequestCache{}, false, err
	}
	if err := rows.Close(); err != nil {
		return projectstate.PullRequestCache{}, false, fmt.Errorf("read pull request cache: %w", err)
	}
	return item, true, nil
}

func scanPR(scanner interface{ Scan(...any) error }) (projectstate.PullRequestCache, error) {
	var pr projectstate.PullRequestCache
	var threadID, worktreeID sql.NullString
	var conflicts int64
	var syncedAt string
	if err := scanner.Scan(
		&pr.ID, &pr.ProjectID, &threadID, &worktreeID, &pr.Provider, &pr.ExternalID,
		&pr.URL, &pr.Title, &pr.HeadBranch, &pr.BaseBranch, &pr.State, &pr.CIStatus,
		&conflicts, &pr.UnresolvedReviewCount, &pr.RedactionPolicyVersion,
		&pr.Version, &syncedAt,
	); err != nil {
		return projectstate.PullRequestCache{}, fmt.Errorf("scan pull request cache: %w", ErrUndecodableProjectStateRow)
	}
	pr.ThreadID = threadID.String
	pr.WorktreeID = worktreeID.String
	pr.HasMergeConflicts = conflicts != 0
	var err error
	if pr.SyncedAt, err = parseProjectStateTime(syncedAt, "pull request synced_at"); err != nil {
		return projectstate.PullRequestCache{}, err
	}
	return pr, nil
}
