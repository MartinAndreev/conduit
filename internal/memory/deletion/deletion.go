// Package deletion owns the DeleteRecord procedure: a human deletes the
// content of every version of one memory record, removes every present
// context manifest payload that carried the record, and atomically invalidates
// recorded dispatch intents whose payload was removed
// (memory.DecideRecordDeletion and memory.DecidePayloadRemoval). The facts,
// decisions and writes happen in one storage transaction through a
// consumer-side port.
package deletion

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/memory"
)

// Store runs one record deletion in one storage transaction.
type Store interface {
	// WithinRecordDeletion runs operation in one write transaction that holds
	// the database write lock from before its first read, so no other writer
	// changes the facts between the read and the writes. It commits when
	// operation returns nil and rolls back otherwise; a failed commit is
	// rolled back too.
	WithinRecordDeletion(ctx context.Context, operation func(Transaction) error) error
}

// Transaction is the read and the write of one deletion, valid only inside
// WithinRecordDeletion.
type Transaction interface {
	// ReadRecordDeletionFacts reads the record with recordID in any project,
	// all its versions, and every manifest payload of the record's project
	// whose manifest included any version of the record (with its dispatch
	// state). A missing record is Found false, not an error.
	ReadRecordDeletionFacts(ctx context.Context, recordID string) (RecordFacts, error)
	// DeleteRecordContent performs the deletion as one logical effect: it
	// clears content and search text and sets content_deleted_at on each
	// listed version, deletes the sources and clears the review reasons of
	// every version of the record, clears each listed manifest payload (and
	// invalidates its recorded dispatch intent when IntentEffect is
	// memory.IntentInvalidate), bumps the record's version by one from
	// ExpectedVersion and sets updated_at, and appends the receipts. It fails
	// without writing anything visible if a listed version is already deleted,
	// the record's version is not ExpectedVersion, a listed payload is no
	// longer present, or an invalidated intent is no longer recorded at its
	// expected version.
	DeleteRecordContent(ctx context.Context, deletion Deletion) error
}

// ManifestPayloadFacts is one context_manifest_payloads row that carried a
// version of the record being deleted, together with its manifest payload hash
// and dispatch state as read in the deletion transaction.
type ManifestPayloadFacts struct {
	ManifestID    string
	IntentID      string
	IntentVersion int64
	PayloadHash   string
	Status        memory.PayloadStatus
	Dispatch      memory.DispatchState
}

// PayloadRemoval is one manifest payload removal decided by
// memory.DecidePayloadRemoval.
type PayloadRemoval struct {
	ManifestID    string
	IntentID      string
	IntentVersion int64
	Status        memory.PayloadStatus
	IntentEffect  memory.IntentEffect
}

// RecordFacts is the stored record, its versions, and the manifest payloads
// that carried any of its versions.
type RecordFacts struct {
	Found    bool
	Record   memory.Record
	Versions []memory.VersionDeletionState
	// Payloads are the context_manifest_payloads rows of the record's project
	// whose manifest included any version of the record, in deterministic
	// order. Empty manifests have no payload row and are absent.
	Payloads []ManifestPayloadFacts
}

// Deletion is what DeleteRecordContent writes.
type Deletion struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
	Versions        []memory.VersionDeletionState
	// Payloads are the present manifest payloads to clear and (when
	// IntentEffect is memory.IntentInvalidate) the recorded intents to
	// invalidate in the same transaction.
	Payloads []PayloadRemoval
	// Receipts hold one memory_version receipt per listed version followed by
	// one manifest_payload receipt per listed payload.
	Receipts  []memory.DeletionReceipt
	DeletedAt time.Time
}

// Request is one deletion request.
type Request struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
	// Actor is established by the presentation entry point, never copied from
	// a request field or an agent binding.
	Actor memory.Actor
	Now   time.Time
}

// Result reports the decision. Receipts, RecordVersion (the record's new
// optimistic version) and Payloads are set only for memory.DeletionDelete.
type Result struct {
	Kind          memory.RecordDeletionKind
	Reason        string
	Receipts      []memory.DeletionReceipt
	RecordVersion int64
	Payloads      []PayloadRemoval
}

// Service exposes the deletion procedure.
type Service struct {
	Store Store
	// NewID creates receipt IDs; nil means id.New.
	NewID func(prefix string) (string, error)
}

var (
	// ErrInvalidRequest reports a request without a time. Other invalid fields
	// are an invalid_facts decision.
	ErrInvalidRequest = errors.New("memory deletion request needs the current time")
	// ErrInvalidPayloadFacts reports stored manifest payload or dispatch state
	// facts that violate memory.DecidePayloadRemoval's invariants. Nothing is
	// written and the transaction rolls back.
	ErrInvalidPayloadFacts = errors.New("memory deletion: invalid manifest payload facts")
)

// DeleteRecord reads the record's facts, decides with
// memory.DecideRecordDeletion and, only for a delete decision, deletes in the
// same transaction. Any other decision writes nothing. An error before the
// commit means nothing was written; a failed commit may leave the outcome
// unknown. Repeating the request is then safe: a committed deletion decides
// already_deleted and writes nothing more.
func (s Service) DeleteRecord(ctx context.Context, request Request) (Result, error) {
	if request.Now.IsZero() {
		return Result{}, ErrInvalidRequest
	}
	var result Result
	err := s.Store.WithinRecordDeletion(ctx, func(tx Transaction) error {
		var err error
		result, err = s.deleteIn(ctx, tx, request)
		return err
	})
	if err != nil {
		return Result{}, fmt.Errorf("delete memory record: %w", err)
	}
	return result, nil
}

// DeleteWithin is DeleteRecord inside the caller's transaction tx: it reads
// the record's facts, decides with memory.DecideRecordDeletion and, only for
// a delete decision, deletes. A procedure that must decide something else in
// the same transaction first, such as the confirmation of an agent's delete
// suggestion, calls it; the caller owns the commit. Any other decision writes
// nothing.
func (s Service) DeleteWithin(ctx context.Context, tx Transaction, request Request) (Result, error) {
	if request.Now.IsZero() {
		return Result{}, ErrInvalidRequest
	}
	return s.deleteIn(ctx, tx, request)
}

// deleteIn reads, decides and, only for a delete decision, deletes in tx.
func (s Service) deleteIn(ctx context.Context, tx Transaction, request Request) (Result, error) {
	facts, err := tx.ReadRecordDeletionFacts(ctx, request.RecordID)
	if err != nil {
		return Result{}, fmt.Errorf("read deletion facts: %w", err)
	}
	decision := memory.DecideRecordDeletion(memory.RecordDeletionFacts{
		RequestProjectID: request.ProjectID,
		RequestRecordID:  request.RecordID,
		ExpectedVersion:  request.ExpectedVersion,
		Actor:            request.Actor,
		RecordFound:      facts.Found,
		Record:           facts.Record,
		Versions:         facts.Versions,
	})
	result := Result{Kind: decision.Kind, Reason: decision.Reason}
	if decision.Kind != memory.DeletionDelete {
		return result, nil
	}
	payloads, payloadHashes, err := decidePayloadRemovals(facts.Payloads)
	if err != nil {
		return Result{}, err
	}
	deletion, err := s.deletion(request, decision.Versions, payloads, payloadHashes)
	if err != nil {
		return Result{}, err
	}
	if err := tx.DeleteRecordContent(ctx, deletion); err != nil {
		return Result{}, fmt.Errorf("delete record content: %w", err)
	}
	result.Receipts, result.RecordVersion, result.Payloads = deletion.Receipts, request.ExpectedVersion+1, deletion.Payloads
	return result, nil
}

// decidePayloadRemovals runs memory.DecidePayloadRemoval on each manifest
// payload that carried the record, returning the present payloads to clear and
// their hashes in fact order. Already-removed payloads are skipped; any
// invalid fact fails the transaction before writes happen.
func decidePayloadRemovals(facts []ManifestPayloadFacts) ([]PayloadRemoval, []string, error) {
	if len(facts) == 0 {
		return nil, nil, nil
	}
	seen := make(map[string]bool, len(facts))
	var removals []PayloadRemoval
	var hashes []string
	for _, p := range facts {
		if p.ManifestID == "" || p.IntentID == "" || p.PayloadHash == "" || p.IntentVersion < 1 || seen[p.ManifestID] {
			return nil, nil, fmt.Errorf("%w: manifest %q needs unique non-empty manifest/intent ids, payload hash and positive intent version", ErrInvalidPayloadFacts, p.ManifestID)
		}
		seen[p.ManifestID] = true
		decision := memory.DecidePayloadRemoval(memory.PayloadRemovalFacts{
			Status:   p.Status,
			Dispatch: p.Dispatch,
		})
		switch decision.Kind {
		case memory.PayloadAlreadyRemoved:
			continue
		case memory.PayloadRemove:
			removals = append(removals, PayloadRemoval{
				ManifestID:    p.ManifestID,
				IntentID:      p.IntentID,
				IntentVersion: p.IntentVersion,
				Status:        decision.Status,
				IntentEffect:  decision.Intent,
			})
			hashes = append(hashes, p.PayloadHash)
		default:
			return nil, nil, fmt.Errorf("%w: manifest %q: %s", ErrInvalidPayloadFacts, p.ManifestID, decision.Reason)
		}
	}
	return removals, hashes, nil
}

// deletion builds the writes with one receipt per version followed by one
// receipt per removed manifest payload.
func (s Service) deletion(request Request, versions []memory.VersionDeletionState, payloads []PayloadRemoval, payloadHashes []string) (Deletion, error) {
	newID := s.NewID
	if newID == nil {
		newID = id.New
	}
	deletedAt := request.Now.UTC()
	receipts := make([]memory.DeletionReceipt, 0, len(versions)+len(payloads))
	for _, version := range versions {
		receiptID, err := newID("deletion")
		if err != nil {
			return Deletion{}, err
		}
		receipts = append(receipts, memory.DeletionReceipt{
			ID:          receiptID,
			ProjectID:   request.ProjectID,
			SubjectKind: memory.DeletionSubjectMemoryVersion,
			SubjectID:   version.VersionID,
			ContentHash: version.ContentHash,
			DeletedAt:   deletedAt,
		})
	}
	for index, payload := range payloads {
		receiptID, err := newID("deletion")
		if err != nil {
			return Deletion{}, err
		}
		receipts = append(receipts, memory.DeletionReceipt{
			ID:          receiptID,
			ProjectID:   request.ProjectID,
			SubjectKind: memory.DeletionSubjectManifestPayload,
			SubjectID:   payload.ManifestID,
			ContentHash: payloadHashes[index],
			DeletedAt:   deletedAt,
		})
	}
	return Deletion{
		ProjectID:       request.ProjectID,
		RecordID:        request.RecordID,
		ExpectedVersion: request.ExpectedVersion,
		Versions:        versions,
		Payloads:        payloads,
		Receipts:        receipts,
		DeletedAt:       deletedAt,
	}, nil
}
