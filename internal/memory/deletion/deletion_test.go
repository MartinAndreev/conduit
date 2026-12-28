package deletion

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory"
)

var deletionTime = time.Date(2026, 11, 11, 10, 0, 0, 5, time.FixedZone("EET", 2*60*60))

// fakeStore records what the procedure did inside its one transaction.
type fakeStore struct {
	facts     RecordFacts
	readErr   error
	deleteErr error
	withinErr error

	transactions int
	readIDs      []string
	deletions    []Deletion
	callbackErr  error
}

func (s *fakeStore) WithinRecordDeletion(ctx context.Context, operation func(Transaction) error) error {
	s.transactions++
	if s.withinErr != nil {
		return s.withinErr
	}
	s.callbackErr = operation(fakeTransaction{s})
	return s.callbackErr
}

type fakeTransaction struct{ store *fakeStore }

func (t fakeTransaction) ReadRecordDeletionFacts(_ context.Context, recordID string) (RecordFacts, error) {
	t.store.readIDs = append(t.store.readIDs, recordID)
	return t.store.facts, t.store.readErr
}

func (t fakeTransaction) DeleteRecordContent(_ context.Context, deletion Deletion) error {
	t.store.deletions = append(t.store.deletions, deletion)
	return t.store.deleteErr
}

func storedRecord() RecordFacts {
	return RecordFacts{
		Found:  true,
		Record: memory.Record{ID: "record", ProjectID: "project", CurrentVersionID: "v2", Version: 4},
		Versions: []memory.VersionDeletionState{
			{VersionID: "v1", ContentHash: "h1", ContentDeleted: true},
			{VersionID: "v2", ContentHash: "h2"},
			{VersionID: "v3", ContentHash: "h3"},
		},
	}
}

func humanRequest() Request {
	return Request{ProjectID: "project", RecordID: "record", ExpectedVersion: 4, Actor: memory.ActorHuman, Now: deletionTime}
}

func sequentialIDs() func(string) (string, error) {
	next := 0
	return func(prefix string) (string, error) {
		next++
		return fmt.Sprintf("%s-%d", prefix, next), nil
	}
}

func TestDeleteRecordDeletesPendingVersionsWithReceipts(t *testing.T) {
	store := &fakeStore{facts: storedRecord()}
	got, err := Service{Store: store, NewID: sequentialIDs()}.DeleteRecord(context.Background(), humanRequest())
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != memory.DeletionDelete || got.RecordVersion != 5 || len(got.Receipts) != 2 {
		t.Fatalf("result = %+v", got)
	}
	if store.transactions != 1 || !slices.Equal(store.readIDs, []string{"record"}) || len(store.deletions) != 1 {
		t.Fatalf("transactions %d, reads %v, deletions %d", store.transactions, store.readIDs, len(store.deletions))
	}
	deletion := store.deletions[0]
	utc := deletionTime.UTC()
	want := []memory.DeletionReceipt{
		{ID: "deletion-1", ProjectID: "project", SubjectKind: memory.DeletionSubjectMemoryVersion, SubjectID: "v2", ContentHash: "h2", DeletedAt: utc},
		{ID: "deletion-2", ProjectID: "project", SubjectKind: memory.DeletionSubjectMemoryVersion, SubjectID: "v3", ContentHash: "h3", DeletedAt: utc},
	}
	if !slices.Equal(deletion.Receipts, want) || !slices.Equal(got.Receipts, want) {
		t.Fatalf("receipts = %+v", deletion.Receipts)
	}
	if deletion.ProjectID != "project" || deletion.RecordID != "record" || deletion.ExpectedVersion != 4 || !deletion.DeletedAt.Equal(utc) || deletion.DeletedAt.Location() != time.UTC {
		t.Fatalf("deletion = %+v", deletion)
	}
	if !slices.Equal(deletion.Versions, storedRecord().Versions[1:]) {
		t.Fatalf("versions = %+v", deletion.Versions)
	}
}

func TestDeleteRecordWritesNothingForOtherDecisions(t *testing.T) {
	deleted := storedRecord()
	deleted.Versions[1].ContentDeleted, deleted.Versions[2].ContentDeleted = true, true
	foreign := storedRecord()
	foreign.Record.ProjectID = "other"
	for _, tc := range []struct {
		name   string
		facts  RecordFacts
		mutate func(*Request)
		want   memory.RecordDeletionKind
	}{
		{"already deleted", deleted, func(*Request) {}, memory.DeletionAlreadyDeleted},
		{"stale version", storedRecord(), func(r *Request) { r.ExpectedVersion = 3 }, memory.DeletionVersionConflict},
		{"agent", storedRecord(), func(r *Request) { r.Actor = memory.ActorAgent }, memory.DeletionActorNotAllowed},
		{"system", storedRecord(), func(r *Request) { r.Actor = memory.ActorSystem }, memory.DeletionActorNotAllowed},
		{"missing", RecordFacts{}, func(*Request) {}, memory.DeletionNotFound},
		{"foreign project", foreign, func(*Request) {}, memory.DeletionNotFound},
		{"no actor", storedRecord(), func(r *Request) { r.Actor = "" }, memory.DeletionInvalidFacts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{facts: tc.facts}
			request := humanRequest()
			tc.mutate(&request)
			got, err := Service{Store: store, NewID: func(string) (string, error) { t.Fatal("receipt id drawn"); return "", nil }}.DeleteRecord(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if got.Kind != tc.want || got.Reason == "" || got.Receipts != nil || got.RecordVersion != 0 {
				t.Fatalf("result = %+v", got)
			}
			if store.transactions != 1 || len(store.deletions) != 0 || store.callbackErr != nil {
				t.Fatalf("transactions %d, deletions %d, callback %v", store.transactions, len(store.deletions), store.callbackErr)
			}
		})
	}
}

func TestDeleteRecordPropagatesFailures(t *testing.T) {
	readFailure, deleteFailure, beginFailure, idFailure := errors.New("read"), errors.New("write"), errors.New("begin"), errors.New("entropy")
	for _, tc := range []struct {
		name      string
		store     *fakeStore
		newID     func(string) (string, error)
		cause     error
		deletions int
	}{
		{"read", &fakeStore{facts: storedRecord(), readErr: readFailure}, sequentialIDs(), readFailure, 0},
		{"write", &fakeStore{facts: storedRecord(), deleteErr: deleteFailure}, sequentialIDs(), deleteFailure, 1},
		{"transaction", &fakeStore{facts: storedRecord(), withinErr: beginFailure}, sequentialIDs(), beginFailure, 0},
		{"receipt id", &fakeStore{facts: storedRecord()}, func(string) (string, error) { return "", idFailure }, idFailure, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Service{Store: tc.store, NewID: tc.newID}.DeleteRecord(context.Background(), humanRequest())
			if !errors.Is(err, tc.cause) || got.Kind != "" || got.Receipts != nil {
				t.Fatalf("result %+v, error %v", got, err)
			}
			if tc.name != "transaction" && !errors.Is(tc.store.callbackErr, tc.cause) {
				t.Fatalf("callback returned %v, so the store would commit", tc.store.callbackErr)
			}
			if len(tc.store.deletions) != tc.deletions {
				t.Fatalf("deletions = %d", len(tc.store.deletions))
			}
		})
	}
}

func TestDeleteRecordRequiresTime(t *testing.T) {
	store := &fakeStore{facts: storedRecord()}
	request := humanRequest()
	request.Now = time.Time{}
	if _, err := (Service{Store: store}).DeleteRecord(context.Background(), request); !errors.Is(err, ErrInvalidRequest) || store.transactions != 0 {
		t.Fatalf("error %v, transactions %d", err, store.transactions)
	}
}

func TestDeleteRecordDefaultsToRandomReceiptIDs(t *testing.T) {
	store := &fakeStore{facts: storedRecord()}
	got, err := Service{Store: store}.DeleteRecord(context.Background(), humanRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Receipts) != 2 || got.Receipts[0].ID == got.Receipts[1].ID || !strings.HasPrefix(got.Receipts[0].ID, "deletion-") {
		t.Fatalf("receipts = %+v", got.Receipts)
	}
}

// DeleteWithin runs the deletion in the caller's transaction and leaves the
// commit to it; a refusal writes nothing.
func TestDeleteWithinUsesTheCallersTransaction(t *testing.T) {
	store := &fakeStore{facts: storedRecord()}
	service := Service{Store: store, NewID: sequentialIDs()}
	got, err := service.DeleteWithin(context.Background(), fakeTransaction{store}, humanRequest())
	if err != nil || got.Kind != memory.DeletionDelete || got.RecordVersion != 5 || len(store.deletions) != 1 || store.transactions != 0 {
		t.Fatalf("result %+v, error %v, deletions %d, transactions %d", got, err, len(store.deletions), store.transactions)
	}
	stale := &fakeStore{facts: storedRecord()}
	request := humanRequest()
	request.ExpectedVersion = 3
	if got, err := service.DeleteWithin(context.Background(), fakeTransaction{stale}, request); err != nil || got.Kind != memory.DeletionVersionConflict || len(stale.deletions) != 0 {
		t.Fatalf("result %+v, error %v", got, err)
	}
	request.Now = time.Time{}
	if _, err := service.DeleteWithin(context.Background(), fakeTransaction{stale}, request); !errors.Is(err, ErrInvalidRequest) || len(stale.readIDs) != 1 {
		t.Fatalf("error %v, reads %v", err, stale.readIDs)
	}
}

func TestDeleteRecordRemovesManifestPayloadsByDispatchState(t *testing.T) {
	facts := storedRecord()
	facts.Payloads = []ManifestPayloadFacts{
		{ManifestID: "m-recorded", IntentID: "i-recorded", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded},
		{ManifestID: "m-unknown", IntentID: "i-unknown", IntentVersion: 2, PayloadHash: "ph2", Status: memory.PayloadPresent, Dispatch: memory.DispatchDeliveryUnknown},
		{ManifestID: "m-delivered", IntentID: "i-delivered", IntentVersion: 3, PayloadHash: "ph3", Status: memory.PayloadPresent, Dispatch: memory.DispatchDelivered},
		{ManifestID: "m-not-dispatched", IntentID: "i-not-dispatched", IntentVersion: 4, PayloadHash: "ph4", Status: memory.PayloadPresent, Dispatch: memory.DispatchNotDispatched},
		{ManifestID: "m-already", IntentID: "i-already", IntentVersion: 5, PayloadHash: "ph5", Status: memory.PayloadRemovedBeforeDispatch, Dispatch: memory.DispatchNotDispatched},
	}
	store := &fakeStore{facts: facts}
	got, err := Service{Store: store, NewID: sequentialIDs()}.DeleteRecord(context.Background(), humanRequest())
	if err != nil {
		t.Fatal(err)
	}
	wantPayloads := []PayloadRemoval{
		{ManifestID: "m-recorded", IntentID: "i-recorded", IntentVersion: 1, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentInvalidate},
		{ManifestID: "m-unknown", IntentID: "i-unknown", IntentVersion: 2, Status: memory.PayloadRemovedDeliveryUnknown, IntentEffect: memory.IntentForbidRetry},
		{ManifestID: "m-delivered", IntentID: "i-delivered", IntentVersion: 3, Status: memory.PayloadRemovedAfterDelivery, IntentEffect: memory.IntentUnchanged},
		{ManifestID: "m-not-dispatched", IntentID: "i-not-dispatched", IntentVersion: 4, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentUnchanged},
	}
	if got.Kind != memory.DeletionDelete || got.RecordVersion != 5 || !slices.Equal(got.Payloads, wantPayloads) {
		t.Fatalf("result = %+v", got)
	}
	if len(store.deletions) != 1 || !slices.Equal(store.deletions[0].Payloads, wantPayloads) {
		t.Fatalf("deletions = %+v", store.deletions)
	}
	utc := deletionTime.UTC()
	wantReceipts := []memory.DeletionReceipt{
		{ID: "deletion-1", ProjectID: "project", SubjectKind: memory.DeletionSubjectMemoryVersion, SubjectID: "v2", ContentHash: "h2", DeletedAt: utc},
		{ID: "deletion-2", ProjectID: "project", SubjectKind: memory.DeletionSubjectMemoryVersion, SubjectID: "v3", ContentHash: "h3", DeletedAt: utc},
		{ID: "deletion-3", ProjectID: "project", SubjectKind: memory.DeletionSubjectManifestPayload, SubjectID: "m-recorded", ContentHash: "ph1", DeletedAt: utc},
		{ID: "deletion-4", ProjectID: "project", SubjectKind: memory.DeletionSubjectManifestPayload, SubjectID: "m-unknown", ContentHash: "ph2", DeletedAt: utc},
		{ID: "deletion-5", ProjectID: "project", SubjectKind: memory.DeletionSubjectManifestPayload, SubjectID: "m-delivered", ContentHash: "ph3", DeletedAt: utc},
		{ID: "deletion-6", ProjectID: "project", SubjectKind: memory.DeletionSubjectManifestPayload, SubjectID: "m-not-dispatched", ContentHash: "ph4", DeletedAt: utc},
	}
	if !slices.Equal(got.Receipts, wantReceipts) || !slices.Equal(store.deletions[0].Receipts, wantReceipts) {
		t.Fatalf("receipts = %+v\nwant     = %+v", got.Receipts, wantReceipts)
	}
}

func TestDeleteRecordRejectsInvalidPayloadFactsWithoutWriting(t *testing.T) {
	valid := ManifestPayloadFacts{
		ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1",
		Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded,
	}
	for _, tc := range []struct {
		name     string
		payloads []ManifestPayloadFacts
	}{
		{"unknown status", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1", Status: "bogus", Dispatch: memory.DispatchIntentRecorded}}},
		{"unknown dispatch", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadPresent, Dispatch: "bogus"}}},
		{"empty dispatch", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadPresent}}},
		{"already removed with unknown dispatch", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadRemovedAfterDelivery, Dispatch: "bogus"}}},
		{"empty manifest id", []ManifestPayloadFacts{{IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded}}},
		{"empty intent id", []ManifestPayloadFacts{{ManifestID: "m1", IntentVersion: 1, PayloadHash: "ph1", Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded}}},
		{"empty payload hash", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 1, Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded}}},
		{"non-positive intent version", []ManifestPayloadFacts{{ManifestID: "m1", IntentID: "i1", IntentVersion: 0, PayloadHash: "ph1", Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded}}},
		{"duplicate manifest id", []ManifestPayloadFacts{valid, valid}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := storedRecord()
			facts.Payloads = tc.payloads
			store := &fakeStore{facts: facts}
			got, err := Service{Store: store, NewID: func(string) (string, error) { t.Fatal("receipt id drawn"); return "", nil }}.DeleteRecord(context.Background(), humanRequest())
			if !errors.Is(err, ErrInvalidPayloadFacts) || got.Kind != "" || got.Receipts != nil || got.Payloads != nil {
				t.Fatalf("result %+v, error %v", got, err)
			}
			if !errors.Is(store.callbackErr, ErrInvalidPayloadFacts) || len(store.deletions) != 0 {
				t.Fatalf("callback %v, deletions %d", store.callbackErr, len(store.deletions))
			}
		})
	}
}

func TestDeleteRecordRefusalIgnoresPayloads(t *testing.T) {
	facts := storedRecord()
	facts.Payloads = []ManifestPayloadFacts{{ManifestID: "m1", Status: "bogus"}}
	store := &fakeStore{facts: facts}
	request := humanRequest()
	request.Actor = memory.ActorAgent
	got, err := Service{Store: store, NewID: func(string) (string, error) { t.Fatal("receipt id drawn"); return "", nil }}.DeleteRecord(context.Background(), request)
	if err != nil || got.Kind != memory.DeletionActorNotAllowed || got.Payloads != nil || len(store.deletions) != 0 {
		t.Fatalf("result %+v, err %v, deletions %d", got, err, len(store.deletions))
	}
}

func TestDeleteWithinRemovesPayloadsInCallersTransaction(t *testing.T) {
	facts := storedRecord()
	facts.Payloads = []ManifestPayloadFacts{{
		ManifestID: "m1", IntentID: "i1", IntentVersion: 1, PayloadHash: "ph1",
		Status: memory.PayloadPresent, Dispatch: memory.DispatchIntentRecorded,
	}}
	store := &fakeStore{facts: facts}
	got, err := Service{Store: store, NewID: sequentialIDs()}.DeleteWithin(context.Background(), fakeTransaction{store}, humanRequest())
	if err != nil || got.Kind != memory.DeletionDelete || len(got.Payloads) != 1 || got.Payloads[0].IntentEffect != memory.IntentInvalidate || len(got.Receipts) != 3 || store.transactions != 0 {
		t.Fatalf("result %+v, err %v, transactions %d", got, err, store.transactions)
	}
}
