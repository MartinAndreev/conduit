package turso

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// BotTrust returns the repository .conduit/ trust persistence port.
func (s *Store) BotTrust() bots.TrustStore { return botTrustStore{db: s.db} }

// BotMemoryHistory returns the 2-layer Bot Memory revision history port.
func (s *Store) BotMemoryHistory() bots.MemoryHistoryStore { return botMemoryHistoryStore{db: s.db} }

var (
	_ bots.TrustStore         = botTrustStore{}
	_ bots.MemoryHistoryStore = botMemoryHistoryStore{}
)

type botTrustStore struct{ db *sql.DB }
type botMemoryHistoryStore struct{ db *sql.DB }

func (s botTrustStore) GetRepoTrust(ctx context.Context, projectID string) (bots.RepoTrustRecord, bool, error) {
	t := table.RepoTrustApprovals
	stmt := jet.SELECT(
		t.ProjectID, t.CanonicalPath, t.ManifestHash, t.Status,
		t.AllowWrite, t.AllowShell, t.AllowAutoTriggers,
		t.ApprovedAt, t.UpdatedAt,
	).FROM(t).WHERE(t.ProjectID.EQ(jet.String(strings.TrimSpace(projectID))))

	query, args := stmt.Sql()
	var rec bots.RepoTrustRecord
	var status string
	var allowWrite, allowShell, allowAuto int64
	var approvedAt sql.NullString
	var updatedAt string
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&rec.ProjectID, &rec.CanonicalPath, &rec.ManifestHash, &status,
		&allowWrite, &allowShell, &allowAuto,
		&approvedAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return bots.RepoTrustRecord{}, false, nil
	}
	if err != nil {
		return bots.RepoTrustRecord{}, false, fmt.Errorf("read repo trust approval: %w", err)
	}
	rec.Status = bots.TrustStatus(status)
	rec.AllowWrite = allowWrite != 0
	rec.AllowShell = allowShell != 0
	rec.AllowAutoTriggers = allowAuto != 0
	parsedApproved, err := parseOptionalProjectStateTime(approvedAt, "repo_trust_approvals.approved_at")
	if err != nil {
		return bots.RepoTrustRecord{}, false, err
	}
	parsedUpdated, err := parseProjectStateTime(updatedAt, "repo_trust_approvals.updated_at")
	if err != nil {
		return bots.RepoTrustRecord{}, false, err
	}
	rec.ApprovedAt = parsedApproved
	rec.UpdatedAt = parsedUpdated
	return rec, true, nil
}

func (s botTrustStore) UpsertRepoTrust(ctx context.Context, rec bots.RepoTrustRecord) (bots.RepoTrustRecord, error) {
	rec.ProjectID = strings.TrimSpace(rec.ProjectID)
	rec.CanonicalPath = strings.TrimSpace(rec.CanonicalPath)
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	if rec.ApprovedAt != nil {
		t := rec.ApprovedAt.UTC()
		rec.ApprovedAt = &t
	}
	err := withImmediateWrite(ctx, s.db, "upsert repo trust approval", func(conn *sql.Conn) error {
		t := table.RepoTrustApprovals
		row := model.RepoTrustApprovals{
			ProjectID:         rec.ProjectID,
			CanonicalPath:     rec.CanonicalPath,
			ManifestHash:      rec.ManifestHash,
			Status:            string(rec.Status),
			AllowWrite:        boolToInt64(rec.AllowWrite),
			AllowShell:        boolToInt64(rec.AllowShell),
			AllowAutoTriggers: boolToInt64(rec.AllowAutoTriggers),
			ApprovedAt:        optionalTimePtr(rec.ApprovedAt),
			UpdatedAt:         formatStoredTime(rec.UpdatedAt),
		}
		stmt := t.INSERT(t.AllColumns).MODEL(row).ON_CONFLICT(t.ProjectID).DO_UPDATE(
			jet.SET(
				t.CanonicalPath.SET(t.EXCLUDED.CanonicalPath),
				t.ManifestHash.SET(t.EXCLUDED.ManifestHash),
				t.Status.SET(t.EXCLUDED.Status),
				t.AllowWrite.SET(t.EXCLUDED.AllowWrite),
				t.AllowShell.SET(t.EXCLUDED.AllowShell),
				t.AllowAutoTriggers.SET(t.EXCLUDED.AllowAutoTriggers),
				t.ApprovedAt.SET(t.EXCLUDED.ApprovedAt),
				t.UpdatedAt.SET(t.EXCLUDED.UpdatedAt),
			),
		)
		return execStatement(ctx, conn, "upsert repo trust approval", stmt)
	})
	if err != nil {
		return bots.RepoTrustRecord{}, err
	}
	return rec, nil
}

func botMemoryScopeKey(scope bots.MemoryScope, projectID string) string {
	if scope == bots.MemoryScopeProject {
		return strings.TrimSpace(projectID)
	}
	return ""
}

func (s botMemoryHistoryStore) LatestBotMemoryRevision(ctx context.Context, botID bots.BotID, scope bots.MemoryScope, projectID string) (bots.BotMemoryRevision, bool, error) {
	list, err := s.ListBotMemoryRevisions(ctx, botID, scope, projectID, 1)
	if err != nil {
		return bots.BotMemoryRevision{}, false, err
	}
	if len(list) == 0 {
		return bots.BotMemoryRevision{}, false, nil
	}
	return list[0], true, nil
}

func (s botMemoryHistoryStore) ListBotMemoryRevisions(ctx context.Context, botID bots.BotID, scope bots.MemoryScope, projectID string, limit int) ([]bots.BotMemoryRevision, error) {
	if limit <= 0 {
		limit = 50
	}
	t := table.BotMemoryRevisions
	scopeKey := botMemoryScopeKey(scope, projectID)
	stmt := jet.SELECT(
		t.ID, t.BotID, t.Scope, t.ProjectID, t.Version,
		t.Content, t.ContentHash, t.Actor, t.Summary,
		t.RedactionPolicyVersion, t.CreatedAt,
	).FROM(t).WHERE(
		t.BotID.EQ(jet.String(string(botID))).
			AND(t.Scope.EQ(jet.String(string(scope)))).
			AND(t.ScopeProjectKey.EQ(jet.String(scopeKey))),
	).ORDER_BY(t.Version.DESC()).LIMIT(int64(limit))

	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list bot memory revisions: %w", err)
	}
	defer rows.Close()

	var out []bots.BotMemoryRevision
	for rows.Next() {
		rev, err := scanBotMemoryRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bot memory revisions: %w", err)
	}
	return out, nil
}

func (s botMemoryHistoryStore) GetBotMemoryRevision(ctx context.Context, botID bots.BotID, scope bots.MemoryScope, projectID string, version int64) (bots.BotMemoryRevision, bool, error) {
	t := table.BotMemoryRevisions
	scopeKey := botMemoryScopeKey(scope, projectID)
	stmt := jet.SELECT(
		t.ID, t.BotID, t.Scope, t.ProjectID, t.Version,
		t.Content, t.ContentHash, t.Actor, t.Summary,
		t.RedactionPolicyVersion, t.CreatedAt,
	).FROM(t).WHERE(
		t.BotID.EQ(jet.String(string(botID))).
			AND(t.Scope.EQ(jet.String(string(scope)))).
			AND(t.ScopeProjectKey.EQ(jet.String(scopeKey))).
			AND(t.Version.EQ(jet.Int(version))),
	)
	query, args := stmt.Sql()
	row := s.db.QueryRowContext(ctx, query, args...)
	rev, err := scanBotMemoryRevision(row)
	if errors.Is(err, sql.ErrNoRows) {
		return bots.BotMemoryRevision{}, false, nil
	}
	if err != nil {
		return bots.BotMemoryRevision{}, false, fmt.Errorf("get bot memory revision: %w", err)
	}
	return rev, true, nil
}

func (s botMemoryHistoryStore) AppendBotMemoryRevision(ctx context.Context, rev bots.BotMemoryRevision) (bots.BotMemoryRevision, error) {
	rev.CreatedAt = rev.CreatedAt.UTC()
	scopeKey := botMemoryScopeKey(rev.Scope, rev.ProjectID)
	var projectPtr *string
	if rev.Scope == bots.MemoryScopeProject {
		p := scopeKey
		projectPtr = &p
	}
	err := withImmediateWrite(ctx, s.db, "append bot memory revision", func(conn *sql.Conn) error {
		t := table.BotMemoryRevisions
		row := model.BotMemoryRevisions{
			ID:                     rev.ID,
			BotID:                  string(rev.BotID),
			Scope:                  string(rev.Scope),
			ScopeProjectKey:        scopeKey,
			ProjectID:              projectPtr,
			Version:                rev.Version,
			Content:                rev.Content,
			ContentHash:            rev.ContentHash,
			Actor:                  string(rev.Actor),
			Summary:                optionalStringPtr(rev.Summary),
			RedactionPolicyVersion: rev.RedactionPolicyVersion,
			CreatedAt:              formatStoredTime(rev.CreatedAt),
		}
		stmt := t.INSERT(t.AllColumns).MODEL(row)
		err := execStatement(ctx, conn, "insert bot memory revision", stmt)
		if err != nil && isUniqueConstraintError(err) {
			return bots.ErrVersionConflict
		}
		return err
	})
	if err != nil {
		return bots.BotMemoryRevision{}, err
	}
	return rev, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBotMemoryRevision(s rowScanner) (bots.BotMemoryRevision, error) {
	var rev bots.BotMemoryRevision
	var botID, scope, actor, createdAt string
	var projectID, summary sql.NullString
	if err := s.Scan(
		&rev.ID, &botID, &scope, &projectID, &rev.Version,
		&rev.Content, &rev.ContentHash, &actor, &summary,
		&rev.RedactionPolicyVersion, &createdAt,
	); err != nil {
		return bots.BotMemoryRevision{}, err
	}
	parsedCreated, err := parseProjectStateTime(createdAt, "bot_memory_revisions.created_at")
	if err != nil {
		return bots.BotMemoryRevision{}, err
	}
	rev.BotID = bots.BotID(botID)
	rev.Scope = bots.MemoryScope(scope)
	rev.ProjectID = projectID.String
	rev.Actor = bots.MemoryActor(actor)
	rev.Summary = summary.String
	rev.CreatedAt = parsedCreated
	return rev, nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "constraint")
}
