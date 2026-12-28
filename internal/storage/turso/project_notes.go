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

// Notes returns the project Markdown notes persistence port.
func (s *Store) Notes() projectstate.NoteStore { return noteStore{db: s.db} }

var _ projectstate.NoteStore = noteStore{}

type noteStore struct{ db *sql.DB }

func buildNoteSearchText(title, content string) string {
	if content == "" {
		return normalizeSearchText(title)
	}
	return normalizeSearchText(title + "\n" + content)
}

func (noteStore) NoteSearchTextBytes(title, content string) int64 {
	return int64(len(buildNoteSearchText(title, content)))
}

func (s noteStore) Create(ctx context.Context, note projectstate.Note) (projectstate.Note, error) {
	searchText := buildNoteSearchText(note.Title, note.Content)
	note.Version = 1
	note.CreatedAt = note.CreatedAt.UTC()
	note.UpdatedAt = note.UpdatedAt.UTC()
	if note.ContentHash == "" {
		note.ContentHash = projectstate.ContentHash(note.Content)
	}
	err := withImmediateWrite(ctx, s.db, "create project note", func(conn *sql.Conn) error {
		exists, err := noteSlugExists(ctx, conn, note.ProjectID, note.Slug, "")
		if err != nil {
			return err
		}
		if exists {
			return projectstate.ErrDuplicateSlug
		}
		row := model.ProjectNotes{
			ID:                         note.ID,
			ProjectID:                  note.ProjectID,
			ThreadID:                   optionalStringPtr(note.ThreadID),
			Slug:                       note.Slug,
			Title:                      note.Title,
			Content:                    optionalStringPtr(note.Content),
			ContentHash:                note.ContentHash,
			SearchText:                 searchText,
			SearchNormalizationVersion: searchNormalizationVersion,
			Pinned:                     boolToInt64(note.Pinned),
			ArchivedAt:                 optionalTimePtr(note.ArchivedAt),
			AuthorActor:                string(note.AuthorActor),
			AuthorID:                   note.AuthorID,
			UpdatedByActor:             string(note.UpdatedByActor),
			UpdatedByID:                note.UpdatedByID,
			RedactionPolicyVersion:     note.RedactionPolicyVersion,
			Version:                    note.Version,
			CreatedAt:                  formatStoredTime(note.CreatedAt),
			UpdatedAt:                  formatStoredTime(note.UpdatedAt),
		}
		return execStatement(ctx, conn, "insert project note", table.ProjectNotes.INSERT(table.ProjectNotes.AllColumns).MODEL(row))
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	return note, nil
}

func (s noteStore) Update(ctx context.Context, note projectstate.Note, expectedVersion int64) (projectstate.Note, error) {
	var updated projectstate.Note
	searchText := buildNoteSearchText(note.Title, note.Content)
	if note.ContentHash == "" {
		note.ContentHash = projectstate.ContentHash(note.Content)
	}
	err := withImmediateWrite(ctx, s.db, "update project note", func(conn *sql.Conn) error {
		existing, found, err := readNoteRow(ctx, conn, table.ProjectNotes.ID.EQ(jet.String(note.ID)).AND(table.ProjectNotes.ProjectID.EQ(jet.String(note.ProjectID))))
		if err != nil {
			return err
		}
		decision := projectstate.DecideNoteWrite(projectstate.NoteWriteFacts{
			IsUpdate:        true,
			ExistingFound:   found,
			ExistingVersion: existing.Version,
			ExpectedVersion: expectedVersion,
			ProjectID:       note.ProjectID,
			ThreadID:        note.ThreadID,
			Slug:            note.Slug,
			Title:           note.Title,
			Content:         note.Content,
			SearchTextBytes: int64(len(searchText)),
			Actor:           note.UpdatedByActor,
			ActorID:         note.UpdatedByID,
			PolicyVersion:   note.RedactionPolicyVersion,
			Now:             note.UpdatedAt,
		})
		switch decision.Kind {
		case projectstate.NoteWriteAllowed:
		case projectstate.NoteWriteVersionConflict:
			return projectstate.ErrVersionConflict
		default:
			if !found {
				return projectstate.ErrNotFound
			}
			return fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, decision.Reason)
		}
		if note.Slug != existing.Slug {
			exists, err := noteSlugExists(ctx, conn, note.ProjectID, note.Slug, note.ID)
			if err != nil {
				return err
			}
			if exists {
				return projectstate.ErrDuplicateSlug
			}
		}
		n := table.ProjectNotes
		nextVersion := existing.Version + 1
		updatedAt := note.UpdatedAt.UTC()
		stmt := n.UPDATE(
			n.ThreadID, n.Slug, n.Title, n.Content, n.ContentHash,
			n.SearchText, n.SearchNormalizationVersion, n.Pinned, n.ArchivedAt,
			n.UpdatedByActor, n.UpdatedByID, n.RedactionPolicyVersion, n.Version, n.UpdatedAt,
		).MODEL(model.ProjectNotes{
			ThreadID:                   optionalStringPtr(note.ThreadID),
			Slug:                       note.Slug,
			Title:                      note.Title,
			Content:                    optionalStringPtr(note.Content),
			ContentHash:                note.ContentHash,
			SearchText:                 searchText,
			SearchNormalizationVersion: searchNormalizationVersion,
			Pinned:                     boolToInt64(note.Pinned),
			ArchivedAt:                 optionalTimePtr(note.ArchivedAt),
			UpdatedByActor:             string(note.UpdatedByActor),
			UpdatedByID:                note.UpdatedByID,
			RedactionPolicyVersion:     note.RedactionPolicyVersion,
			Version:                    nextVersion,
			UpdatedAt:                  formatStoredTime(updatedAt),
		}).WHERE(
			n.ID.EQ(jet.String(note.ID)).
				AND(n.ProjectID.EQ(jet.String(note.ProjectID))).
				AND(n.Version.EQ(jet.Int(expectedVersion))),
		)
		if err := execExpectingRows(ctx, conn, "update project note", stmt, 1, projectstate.ErrVersionConflict); err != nil {
			return err
		}
		updated = note
		updated.AuthorActor = existing.AuthorActor
		updated.AuthorID = existing.AuthorID
		updated.CreatedAt = existing.CreatedAt
		updated.Version = nextVersion
		updated.UpdatedAt = updatedAt
		return nil
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	return updated, nil
}

func (s noteStore) GetByID(ctx context.Context, projectID, id string) (projectstate.Note, error) {
	n := table.ProjectNotes
	return s.getOne(ctx, "get project note", n.ID.EQ(jet.String(id)).AND(n.ProjectID.EQ(jet.String(projectID))))
}

func (s noteStore) GetBySlug(ctx context.Context, projectID, slug string) (projectstate.Note, error) {
	n := table.ProjectNotes
	return s.getOne(ctx, "get project note by slug", n.ProjectID.EQ(jet.String(projectID)).AND(n.Slug.EQ(jet.String(slug))))
}

func (s noteStore) getOne(ctx context.Context, action string, cond jet.BoolExpression) (projectstate.Note, error) {
	var got projectstate.Note
	var found bool
	err := withReadSnapshot(ctx, s.db, action, func(tx *sql.Tx) error {
		var err error
		got, found, err = readNoteRow(ctx, tx, cond)
		return err
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	if !found {
		return projectstate.Note{}, projectstate.ErrNotFound
	}
	return got, nil
}

func (s noteStore) List(ctx context.Context, filter projectstate.NoteFilter) ([]projectstate.Note, error) {
	n := table.ProjectNotes
	cond := n.ProjectID.EQ(jet.String(filter.ProjectID))
	if filter.OnlyProjectWide {
		cond = cond.AND(n.ThreadID.IS_NULL())
	} else if filter.ThreadID != "" {
		cond = cond.AND(n.ThreadID.EQ(jet.String(filter.ThreadID)))
	}
	if !filter.IncludeArchived {
		cond = cond.AND(n.ArchivedAt.IS_NULL())
	}
	stmt := selectProjections(noteProjections()).
		FROM(n).
		WHERE(cond).
		ORDER_BY(n.Pinned.DESC(), n.UpdatedAt.DESC(), n.ID.DESC())
	if filter.Limit > 0 {
		stmt = stmt.LIMIT(int64(filter.Limit))
	}
	query, args := stmt.Sql()
	var notes []projectstate.Note
	err := withReadSnapshot(ctx, s.db, "list project notes", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanNote(rows)
			if err != nil {
				return err
			}
			notes = append(notes, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return notes, nil
}

// Search scans up to query.ScanLimit newest notes of the project (ordered by
// updated_at DESC, id DESC) matching at least one normalized query term.
func (s noteStore) Search(ctx context.Context, query projectstate.NoteSearchQuery) (projectstate.NoteSearchResult, error) {
	if query.ScanLimit <= 0 {
		return projectstate.NoteSearchResult{}, fmt.Errorf("search project notes: %w: scan limit must be positive", projectstate.ErrInvalidRequest)
	}
	terms := searchTerms(query.Text)
	result := projectstate.NoteSearchResult{QueryTerms: len(terms)}
	if len(terms) == 0 {
		return result, nil
	}
	err := withReadSnapshot(ctx, s.db, "search project notes", func(tx *sql.Tx) error {
		hits, limitReached, err := scanNoteSearchWindow(ctx, tx, query, terms)
		if err != nil {
			return err
		}
		result.Hits, result.LimitReached = hits, limitReached
		return nil
	})
	if err != nil {
		return projectstate.NoteSearchResult{}, err
	}
	return result, nil
}

func scanNoteSearchWindow(ctx context.Context, tx *sql.Tx, q projectstate.NoteSearchQuery, terms []string) ([]projectstate.NoteSearchHit, bool, error) {
	n := table.ProjectNotes
	window := jet.CTE("note_search_window")
	position := jet.IntegerColumn("position").From(window)
	windowID := n.ID.From(window)
	searchText := n.SearchText.From(window)
	normalization := n.SearchNormalizationVersion.From(window)

	windowWhere := n.ProjectID.EQ(jet.String(q.ProjectID))
	if !q.IncludeArchived {
		windowWhere = windowWhere.AND(n.ArchivedAt.IS_NULL())
	}

	projections := []jet.Projection{position, normalization}
	anyTerm := make([]jet.BoolExpression, 0, len(terms))
	for _, term := range terms {
		flag := likeEscaped(searchText, likeContains(term))
		projections = append(projections, flag)
		anyTerm = append(anyTerm, flag)
	}
	projections = append(projections, noteProjections()...)

	statement := jet.WITH(
		window.AS(
			jet.SELECT(
				jet.ROW_NUMBER().OVER(jet.ORDER_BY(n.UpdatedAt.DESC(), n.ID.DESC())).AS("position"),
				n.ID, n.SearchText, n.SearchNormalizationVersion,
			).FROM(n).WHERE(windowWhere).ORDER_BY(n.UpdatedAt.DESC(), n.ID.DESC()).LIMIT(int64(q.ScanLimit)+1),
		),
	)(
		jet.SELECT(projections[0], projections[1:]...).
			FROM(window.INNER_JOIN(n, n.ID.EQ(windowID))).
			WHERE(
				position.GT(jet.Int(int64(q.ScanLimit))).
					OR(normalization.NOT_EQ(jet.Int(searchNormalizationVersion))).
					OR(jet.OR(anyTerm...)),
			).
			ORDER_BY(position.ASC()),
	)
	sqlText, args := statement.Sql()
	rows, err := tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, false, fmt.Errorf("scan note search window: %w", err)
	}
	defer rows.Close()

	var hits []projectstate.NoteSearchHit
	limitReached := false
	matched := make([]bool, len(terms))
	for rows.Next() {
		var rowPos, normalizedBy int64
		var nr noteScanRow
		destinations := make([]any, 0, 2+len(matched)+17)
		destinations = append(destinations, &rowPos, &normalizedBy)
		for index := range matched {
			destinations = append(destinations, &matched[index])
		}
		destinations = append(destinations, nr.destinations()...)
		if err := rows.Scan(destinations...); err != nil {
			return nil, false, fmt.Errorf("scan note search window: %w", ErrUndecodableProjectStateRow)
		}
		if rowPos > int64(q.ScanLimit) {
			limitReached = true
			continue
		}
		if normalizedBy != searchNormalizationVersion {
			return nil, false, fmt.Errorf("scan note search window: %w", projectstate.ErrSearchNormalizationMismatch)
		}
		note, err := nr.note()
		if err != nil {
			return nil, false, err
		}
		hits = append(hits, projectstate.NoteSearchHit{Note: note, MatchedTerms: countTrue(matched)})
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("scan note search window: %w", err)
	}
	return hits, limitReached, nil
}

func noteSlugExists(ctx context.Context, db database, projectID, slug, excludeID string) (bool, error) {
	n := table.ProjectNotes
	cond := n.ProjectID.EQ(jet.String(projectID)).AND(n.Slug.EQ(jet.String(slug)))
	if excludeID != "" {
		cond = cond.AND(n.ID.NOT_EQ(jet.String(excludeID)))
	}
	query, args := jet.SELECT(jet.Int(1)).FROM(n).WHERE(cond).Sql()
	var one int
	return scanOne(ctx, db, "check note slug", query, args, &one)
}

func noteProjections() []jet.Projection {
	n := table.ProjectNotes
	return []jet.Projection{
		n.ID, n.ProjectID, n.ThreadID, n.Slug, n.Title, n.Content, n.ContentHash,
		n.Pinned, n.ArchivedAt, n.AuthorActor, n.AuthorID, n.UpdatedByActor,
		n.UpdatedByID, n.RedactionPolicyVersion, n.Version, n.CreatedAt, n.UpdatedAt,
	}
}

type noteScanRow struct {
	noteValue            projectstate.Note
	threadID, content    sql.NullString
	pinned               int64
	archivedAt           sql.NullString
	createdAt, updatedAt string
}

func (r *noteScanRow) destinations() []any {
	n := &r.noteValue
	return []any{
		&n.ID, &n.ProjectID, &r.threadID, &n.Slug, &n.Title, &r.content, &n.ContentHash,
		&r.pinned, &r.archivedAt, &n.AuthorActor, &n.AuthorID, &n.UpdatedByActor,
		&n.UpdatedByID, &n.RedactionPolicyVersion, &n.Version, &r.createdAt, &r.updatedAt,
	}
}

func (r *noteScanRow) note() (projectstate.Note, error) {
	n := r.noteValue
	n.ThreadID = r.threadID.String
	n.Content = r.content.String
	n.Pinned = r.pinned != 0
	var err error
	if n.ArchivedAt, err = parseOptionalProjectStateTime(r.archivedAt, "note archived_at"); err != nil {
		return projectstate.Note{}, err
	}
	if n.CreatedAt, err = parseProjectStateTime(r.createdAt, "note created_at"); err != nil {
		return projectstate.Note{}, err
	}
	if n.UpdatedAt, err = parseProjectStateTime(r.updatedAt, "note updated_at"); err != nil {
		return projectstate.Note{}, err
	}
	return n, nil
}

func readNoteRow(ctx context.Context, db database, cond jet.BoolExpression) (projectstate.Note, bool, error) {
	n := table.ProjectNotes
	query, args := selectProjections(noteProjections()).FROM(n).WHERE(cond).Sql()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return projectstate.Note{}, false, fmt.Errorf("read project note: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return projectstate.Note{}, false, fmt.Errorf("read project note: %w", err)
		}
		return projectstate.Note{}, false, nil
	}
	item, err := scanNote(rows)
	if err != nil {
		return projectstate.Note{}, false, err
	}
	if err := rows.Close(); err != nil {
		return projectstate.Note{}, false, fmt.Errorf("read project note: %w", err)
	}
	return item, true, nil
}

func scanNote(scanner interface{ Scan(...any) error }) (projectstate.Note, error) {
	var row noteScanRow
	if err := scanner.Scan(row.destinations()...); err != nil {
		return projectstate.Note{}, fmt.Errorf("scan project note: %w", ErrUndecodableProjectStateRow)
	}
	return row.note()
}
