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

// CrossLinks returns the project cross-link persistence port.
func (s *Store) CrossLinks() projectstate.CrossLinkStore { return crossLinkStore{db: s.db} }

var _ projectstate.CrossLinkStore = crossLinkStore{}

type crossLinkStore struct{ db *sql.DB }

// AddLink performs a check-then-insert inside BEGIN IMMEDIATE so duplicate
// (project_id, from, to, relation) tuples return Created: false cleanly without
// using INSERT OR IGNORE (which would mask CHECK constraint violations).
func (s crossLinkStore) AddLink(ctx context.Context, link projectstate.CrossLink) (projectstate.AddLinkResult, error) {
	var result projectstate.AddLinkResult
	err := withImmediateWrite(ctx, s.db, "add cross link", func(conn *sql.Conn) error {
		l := table.ProjectCrossLinks
		cond := l.ProjectID.EQ(jet.String(link.ProjectID)).
			AND(l.FromKind.EQ(jet.String(string(link.FromKind)))).
			AND(l.FromID.EQ(jet.String(link.FromID))).
			AND(l.ToKind.EQ(jet.String(string(link.ToKind)))).
			AND(l.ToID.EQ(jet.String(link.ToID))).
			AND(l.Relation.EQ(jet.String(string(link.Relation))))
		existing, found, err := readCrossLinkRow(ctx, conn, cond)
		if err != nil {
			return err
		}
		if found {
			result = projectstate.AddLinkResult{Link: existing, Created: false}
			return nil
		}
		createdAt := link.CreatedAt.UTC()
		row := model.ProjectCrossLinks{
			ID:             link.ID,
			ProjectID:      link.ProjectID,
			FromKind:       string(link.FromKind),
			FromID:         link.FromID,
			ToKind:         string(link.ToKind),
			ToID:           link.ToID,
			Relation:       string(link.Relation),
			CreatedByActor: string(link.CreatedByActor),
			CreatedByID:    link.CreatedByID,
			CreatedAt:      formatStoredTime(createdAt),
		}
		if err := execStatement(ctx, conn, "insert cross link", l.INSERT(l.AllColumns).MODEL(row)); err != nil {
			return err
		}
		stored := link
		stored.CreatedAt = createdAt
		result = projectstate.AddLinkResult{Link: stored, Created: true}
		return nil
	})
	if err != nil {
		return projectstate.AddLinkResult{}, err
	}
	return result, nil
}

func (s crossLinkStore) RemoveLink(ctx context.Context, projectID, id string) error {
	l := table.ProjectCrossLinks
	stmt := l.DELETE().WHERE(l.ID.EQ(jet.String(id)).AND(l.ProjectID.EQ(jet.String(projectID))))
	return withImmediateWrite(ctx, s.db, "remove cross link", func(conn *sql.Conn) error {
		return execExpectingRows(ctx, conn, "remove cross link", stmt, 1, projectstate.ErrNotFound)
	})
}

func (s crossLinkStore) ListLinksForEntity(ctx context.Context, projectID string, kind projectstate.LinkEntityKind, entityID string) ([]projectstate.CrossLink, error) {
	l := table.ProjectCrossLinks
	outgoing := l.FromKind.EQ(jet.String(string(kind))).AND(l.FromID.EQ(jet.String(entityID)))
	incoming := l.ToKind.EQ(jet.String(string(kind))).AND(l.ToID.EQ(jet.String(entityID)))
	query, args := selectProjections(crossLinkProjections()).
		FROM(l).
		WHERE(l.ProjectID.EQ(jet.String(projectID)).AND(outgoing.OR(incoming))).
		ORDER_BY(l.CreatedAt.ASC(), l.ID.ASC()).Sql()
	var links []projectstate.CrossLink
	err := withReadSnapshot(ctx, s.db, "list cross links for entity", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanCrossLink(rows)
			if err != nil {
				return err
			}
			links = append(links, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return links, nil
}

func crossLinkProjections() []jet.Projection {
	l := table.ProjectCrossLinks
	return []jet.Projection{
		l.ID, l.ProjectID, l.FromKind, l.FromID, l.ToKind, l.ToID,
		l.Relation, l.CreatedByActor, l.CreatedByID, l.CreatedAt,
	}
}

func readCrossLinkRow(ctx context.Context, db database, cond jet.BoolExpression) (projectstate.CrossLink, bool, error) {
	l := table.ProjectCrossLinks
	query, args := selectProjections(crossLinkProjections()).FROM(l).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return projectstate.CrossLink{}, false, fmt.Errorf("read cross link: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return projectstate.CrossLink{}, false, fmt.Errorf("read cross link: %w", err)
		}
		return projectstate.CrossLink{}, false, nil
	}
	item, err := scanCrossLink(rows)
	if err != nil {
		return projectstate.CrossLink{}, false, err
	}
	if err := rows.Close(); err != nil {
		return projectstate.CrossLink{}, false, fmt.Errorf("read cross link: %w", err)
	}
	return item, true, nil
}

func scanCrossLink(scanner interface{ Scan(...any) error }) (projectstate.CrossLink, error) {
	var link projectstate.CrossLink
	var createdAt string
	if err := scanner.Scan(
		&link.ID, &link.ProjectID, &link.FromKind, &link.FromID, &link.ToKind,
		&link.ToID, &link.Relation, &link.CreatedByActor, &link.CreatedByID,
		&createdAt,
	); err != nil {
		return projectstate.CrossLink{}, fmt.Errorf("scan cross link: %w", ErrUndecodableProjectStateRow)
	}
	var err error
	if link.CreatedAt, err = parseProjectStateTime(createdAt, "cross link created_at"); err != nil {
		return projectstate.CrossLink{}, err
	}
	return link, nil
}
