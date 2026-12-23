package turso

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/kanban"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Kanban returns the durable built-in local Kanban persistence port.
func (s *Store) Kanban() kanban.Store { return kanbanStore{db: s.db} }

var _ kanban.Store = kanbanStore{}

type kanbanStore struct{ db *sql.DB }

func (s kanbanStore) Create(ctx context.Context, card kanban.Card) (kanban.Card, error) {
	card.Version = 1
	card.CreatedAt = card.CreatedAt.UTC()
	card.UpdatedAt = card.UpdatedAt.UTC()

	labelsJSON, err := encodeLabelsJSON(card.Labels)
	if err != nil {
		return kanban.Card{}, err
	}
	row := model.KanbanCards{
		ID:               card.ID,
		ProjectID:        card.ProjectID,
		CardKey:          card.Key,
		Title:            card.Title,
		Description:      optionalStringPtr(card.Description),
		Status:           string(card.Status),
		Priority:         int64(card.Priority),
		Position:         card.Position,
		LabelsJSON:       labelsJSON,
		Assignee:         optionalStringPtr(card.Assignee),
		LinkedThreadID:   optionalStringPtr(card.LinkedThreadID),
		ExternalProvider: optionalStringPtr(card.ExternalProvider),
		ExternalID:       optionalStringPtr(card.ExternalID),
		ExternalURL:      optionalStringPtr(card.ExternalURL),
		Version:          card.Version,
		CreatedAt:        formatStoredTime(card.CreatedAt),
		UpdatedAt:        formatStoredTime(card.UpdatedAt),
	}
	err = withImmediateWrite(ctx, s.db, "create kanban card", func(conn *sql.Conn) error {
		return execStatement(ctx, conn, "insert kanban card", table.KanbanCards.INSERT(table.KanbanCards.AllColumns).MODEL(row))
	})
	if err != nil {
		return kanban.Card{}, err
	}
	return card, nil
}

func (s kanbanStore) Get(ctx context.Context, projectID, cardID string) (kanban.Card, error) {
	var found kanban.Card
	err := withReadSnapshot(ctx, s.db, "get kanban card", func(tx *sql.Tx) error {
		card, ok, err := readKanbanCardRow(ctx, tx, projectID, cardID)
		if err != nil {
			return err
		}
		if !ok {
			return kanban.ErrNotFound
		}
		found = card
		return nil
	})
	return found, err
}

func (s kanbanStore) List(ctx context.Context, filter kanban.CardFilter) ([]kanban.Card, error) {
	var cards []kanban.Card
	err := withReadSnapshot(ctx, s.db, "list kanban cards", func(tx *sql.Tx) error {
		t := table.KanbanCards
		stmt := jet.SELECT(t.AllColumns).FROM(t)
		var cond jet.BoolExpression
		if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
			cond = t.ProjectID.EQ(jet.String(pid))
		}
		if filter.Status != "" {
			stCond := t.Status.EQ(jet.String(string(filter.Status)))
			if cond != nil {
				cond = cond.AND(stCond)
			} else {
				cond = stCond
			}
		}
		if cond != nil {
			stmt = stmt.WHERE(cond)
		}
		stmt = stmt.ORDER_BY(t.Position.ASC(), t.UpdatedAt.DESC())

		query, args := stmt.Sql()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("list kanban cards: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			card, err := scanKanbanCard(rows)
			if err != nil {
				return err
			}
			cards = append(cards, card)
		}
		return rows.Err()
	})
	return cards, err
}

func (s kanbanStore) Update(ctx context.Context, card kanban.Card, expectedVersion int64) (kanban.Card, error) {
	var updated kanban.Card
	err := withImmediateWrite(ctx, s.db, "update kanban card", func(conn *sql.Conn) error {
		existing, ok, err := readKanbanCardRow(ctx, conn, card.ProjectID, card.ID)
		if err != nil {
			return err
		}
		dec := kanban.DecideCardWrite(kanban.WriteFacts{
			IsUpdate:        true,
			ExistingFound:   ok,
			ExistingVersion: existing.Version,
			ExpectedVersion: expectedVersion,
			ProjectID:       card.ProjectID,
			Title:           card.Title,
			Description:     card.Description,
			Status:          card.Status,
			Priority:        card.Priority,
			Position:        card.Position,
			Labels:          card.Labels,
			ExternalURL:     card.ExternalURL,
		})
		switch dec.Kind {
		case kanban.DecisionAllowed:
		case kanban.DecisionNotFound:
			return kanban.ErrNotFound
		case kanban.DecisionVersionConflict:
			return kanban.ErrVersionConflict
		default:
			return fmt.Errorf("%w: %s", kanban.ErrInvalidRequest, dec.Reason)
		}

		labelsJSON, err := encodeLabelsJSON(dec.NormalizedLabels)
		if err != nil {
			return err
		}
		nextVersion := existing.Version + 1
		updatedAt := card.UpdatedAt.UTC()
		t := table.KanbanCards
		stmt := t.UPDATE(
			t.CardKey, t.Title, t.Description, t.Status, t.Priority, t.Position,
			t.LabelsJSON, t.Assignee, t.LinkedThreadID,
			t.ExternalProvider, t.ExternalID, t.ExternalURL,
			t.Version, t.UpdatedAt,
		).MODEL(model.KanbanCards{
			CardKey:          card.Key,
			Title:            strings.TrimSpace(card.Title),
			Description:      optionalStringPtr(card.Description),
			Status:           string(dec.NormalizedStatus),
			Priority:         int64(dec.NormalizedPriority),
			Position:         card.Position,
			LabelsJSON:       labelsJSON,
			Assignee:         optionalStringPtr(card.Assignee),
			LinkedThreadID:   optionalStringPtr(card.LinkedThreadID),
			ExternalProvider: optionalStringPtr(card.ExternalProvider),
			ExternalID:       optionalStringPtr(card.ExternalID),
			ExternalURL:      optionalStringPtr(card.ExternalURL),
			Version:          nextVersion,
			UpdatedAt:        formatStoredTime(updatedAt),
		}).WHERE(
			t.ID.EQ(jet.String(card.ID)).
				AND(t.ProjectID.EQ(jet.String(card.ProjectID))).
				AND(t.Version.EQ(jet.Int(existing.Version))),
		)
		if err := execExpectingRows(ctx, conn, "update kanban card", stmt, 1, kanban.ErrVersionConflict); err != nil {
			return err
		}
		updated = card
		updated.Title = strings.TrimSpace(card.Title)
		updated.Status = dec.NormalizedStatus
		updated.Priority = dec.NormalizedPriority
		updated.Labels = dec.NormalizedLabels
		updated.Version = nextVersion
		updated.CreatedAt = existing.CreatedAt
		updated.UpdatedAt = updatedAt
		return nil
	})
	return updated, err
}

func (s kanbanStore) Delete(ctx context.Context, projectID, cardID string) error {
	return withImmediateWrite(ctx, s.db, "delete kanban card", func(conn *sql.Conn) error {
		t := table.KanbanCards
		stmt := t.DELETE().WHERE(
			t.ID.EQ(jet.String(cardID)).AND(t.ProjectID.EQ(jet.String(projectID))),
		)
		return execExpectingRows(ctx, conn, "delete kanban card", stmt, 1, kanban.ErrNotFound)
	})
}

func (s kanbanStore) NextKeyNumber(ctx context.Context, projectID string) (int64, error) {
	var count int64
	err := withReadSnapshot(ctx, s.db, "next kanban key number", func(tx *sql.Tx) error {
		t := table.KanbanCards
		q, a := jet.SELECT(jet.COUNT(t.ID)).FROM(t).WHERE(t.ProjectID.EQ(jet.String(projectID))).Sql()
		_, err := scanOne(ctx, tx, "count kanban cards", q, a, &count)
		return err
	})
	if err != nil {
		return 0, err
	}
	return count + 1, nil
}

func readKanbanCardRow(ctx context.Context, db database, projectID, cardID string) (kanban.Card, bool, error) {
	t := table.KanbanCards
	q, a := jet.SELECT(t.AllColumns).FROM(t).WHERE(
		t.ID.EQ(jet.String(cardID)).AND(t.ProjectID.EQ(jet.String(projectID))),
	).Sql()
	rows, err := db.QueryContext(ctx, q, a...)
	if err != nil {
		return kanban.Card{}, false, fmt.Errorf("read kanban card: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return kanban.Card{}, false, rows.Err()
	}
	card, err := scanKanbanCard(rows)
	if err != nil {
		return kanban.Card{}, false, err
	}
	return card, true, nil
}

func scanKanbanCard(rows *sql.Rows) (kanban.Card, error) {
	var (
		c          kanban.Card
		desc       sql.NullString
		status     string
		priority   int64
		labelsJSON sql.NullString
		assignee   sql.NullString
		threadID   sql.NullString
		extProv    sql.NullString
		extID      sql.NullString
		extURL     sql.NullString
		createdRaw string
		updatedRaw string
	)
	if err := rows.Scan(
		&c.ID, &c.ProjectID, &c.Key, &c.Title, &desc,
		&status, &priority, &c.Position, &labelsJSON, &assignee,
		&threadID, &extProv, &extID, &extURL,
		&c.Version, &createdRaw, &updatedRaw,
	); err != nil {
		return kanban.Card{}, fmt.Errorf("scan kanban card: %w", err)
	}
	c.Description = desc.String
	c.Status = kanban.Status(status)
	c.Priority = int(priority)
	c.Assignee = assignee.String
	c.LinkedThreadID = threadID.String
	c.ExternalProvider = extProv.String
	c.ExternalID = extID.String
	c.ExternalURL = extURL.String
	if labelsJSON.Valid && strings.TrimSpace(labelsJSON.String) != "" {
		_ = json.Unmarshal([]byte(labelsJSON.String), &c.Labels)
	}
	createdAt, err := parseProjectStateTime(createdRaw, "kanban_cards.created_at")
	if err != nil {
		return kanban.Card{}, fmt.Errorf("parse kanban card created_at: %w", err)
	}
	updatedAt, err := parseProjectStateTime(updatedRaw, "kanban_cards.updated_at")
	if err != nil {
		return kanban.Card{}, fmt.Errorf("parse kanban card updated_at: %w", err)
	}
	c.CreatedAt = createdAt
	c.UpdatedAt = updatedAt
	return c, nil
}

func encodeLabelsJSON(labels []string) (*string, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(labels)
	if err != nil {
		return nil, fmt.Errorf("encode kanban labels: %w", err)
	}
	s := string(raw)
	return &s, nil
}
