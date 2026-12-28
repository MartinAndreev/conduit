package turso

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
)

func recordOnlyDispatch(t *testing.T, store *Store, command execution.Command) {
	t.Helper()
	crashed := dispatch.Service{Store: crashingStore{Store: store.Dispatch(), claim: true}, Now: func() time.Time { return dispatchNow }}
	if _, err := run(crashed, &fakeHarness{}, command); !errors.Is(err, errCrash) {
		t.Fatalf("record-only dispatch %s: %v", command.IntentID, err)
	}
	if got := intentState(t, store, command.IntentID); got != string(execution.StateRecorded) {
		t.Fatalf("intent %s state = %s, want recorded", command.IntentID, got)
	}
}

func assertNoLeakInTables(t *testing.T, store *Store) {
	t.Helper()
	for tableName, rows := range dumpMemoryTables(t, store) {
		for _, row := range rows {
			if strings.Contains(strings.ToLower(row), leakMarker) {
				t.Fatalf("table %s still contains deleted text: %s", tableName, row)
			}
		}
	}
}

func payloadRowState(t *testing.T, store *Store, manifestID string) (status string, hasContent bool, removedAt string) {
	t.Helper()
	var content, removed *string
	err := store.db.QueryRowContext(context.Background(),
		"SELECT status, content, removed_at FROM context_manifest_payloads WHERE manifest_id = ?", manifestID).
		Scan(&status, &content, &removed)
	if err != nil {
		t.Fatalf("read payload %s: %v", manifestID, err)
	}
	if removed != nil {
		removedAt = *removed
	}
	return status, content != nil, removedAt
}

func intentRowState(t *testing.T, store *Store, id execution.IntentID) (state string, version int64, invalidatedAt string) {
	t.Helper()
	var inv *string
	err := store.db.QueryRowContext(context.Background(),
		"SELECT state, version, invalidated_at FROM dispatch_intents WHERE id = ?", string(id)).
		Scan(&state, &version, &inv)
	if err != nil {
		t.Fatalf("read intent %s: %v", id, err)
	}
	if inv != nil {
		invalidatedAt = *inv
	}
	return state, version, invalidatedAt
}

// Task 4.3: deleting a memory record removes every present context manifest
// payload that carried it across all 7 dispatch intent states, invalidates
// recorded intents atomically in the same transaction, leaves non-recorded
// intents untouched, records one manifest_payload receipt per removed payload,
// and leaves no trace of the deleted text in any memory_* or context_* table.
func TestDeleteRecordRemovesManifestPayloadsAcrossAllIntentStates(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStore(t)
	doomed := humanAt(t, store, "Решение: чувствителен текст "+leakMarker, 0)

	type seededIntent struct {
		id              execution.IntentID
		wantPayload     memory.PayloadStatus
		wantEffect      memory.IntentEffect
		wantIntentState string
		wantVersion     int64
		wantInvalidated bool
	}

	// 1. recorded
	seedDispatchSession(t, store, "s-recorded")
	req1, comp1 := composeLinked(t, store, doomed.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-1-recorded", "s-recorded"), req1, comp1))

	// 2. dispatching (claimed, settlement crashed)
	seedDispatchSession(t, store, "s-dispatching")
	req2, comp2 := composeLinked(t, store, doomed.RecordID)
	crashedSettle := dispatch.Service{Store: crashingStore{Store: store.Dispatch(), settle: true}, Now: func() time.Time { return dispatchNow }}
	if _, err := run(crashedSettle, &fakeHarness{}, withMemory(startCommandFor("m-2-dispatching", "s-dispatching"), req2, comp2)); !errors.Is(err, errCrash) {
		t.Fatalf("dispatching setup: %v", err)
	}
	if got := intentState(t, store, "m-2-dispatching"); got != string(execution.StateDispatching) {
		t.Fatalf("m-2-dispatching state = %s", got)
	}

	// 3. unknown (harness returned delivery_unknown / possibly_sent error)
	seedDispatchSession(t, store, "s-unknown")
	req3, comp3 := composeLinked(t, store, doomed.RecordID)
	unknownHarness := &fakeHarness{onStart: func(context.Context, provider.StartTurnRequest) (provider.StartTurnResult, error) {
		return provider.StartTurnResult{}, &provider.ProviderError{
			Operation:    provider.OperationStartTurn,
			Code:         provider.ErrorDeliveryUnknown,
			RemoteEffect: provider.RemoteEffectPossiblySent,
		}
	}}
	if res := mustDispatch(t, dispatchService(store), unknownHarness, withMemory(startCommandFor("m-3-unknown", "s-unknown"), req3, comp3)); res.IntentState != execution.StateUnknown {
		t.Fatalf("m-3-unknown = %+v", res)
	}

	// 4. accepted
	seedDispatchSession(t, store, "s-accepted")
	req4, comp4 := composeLinked(t, store, doomed.RecordID)
	if res := mustDispatch(t, dispatchService(store), &fakeHarness{}, withMemory(startCommandFor("m-4-accepted", "s-accepted"), req4, comp4)); res.IntentState != execution.StateAccepted {
		t.Fatalf("m-4-accepted = %+v", res)
	}

	// 5. diverged (steer proved advancement after session binding moved out of band)
	seedDispatchSession(t, store, "s-diverged")
	turn5 := startAccepted(t, store, "s-diverged")
	req5, comp5 := composeLinked(t, store, doomed.RecordID)
	divergedHarness := &fakeHarness{onSteer: func(_ context.Context, r provider.SteerRequest) (provider.DeliveryReceipt, error) {
		mustExec(t, store, "DROP TRIGGER sessions_binding_locked")
		mustExec(t, store, "UPDATE sessions SET revision = 9 WHERE id = 's-diverged'")
		return codexReceipt(r), nil
	}}
	if _, err := run(dispatchService(store), divergedHarness, withMemory(steerCommandFor("m-5-diverged", "s-diverged", turn5), req5, comp5)); !errors.Is(err, dispatch.ErrSessionBindingDiverged) {
		t.Fatalf("m-5-diverged err = %v", err)
	}
	if got := intentState(t, store, "m-5-diverged"); got != string(execution.StateDiverged) {
		t.Fatalf("m-5-diverged state = %s", got)
	}

	// 6. rejected (not_sent provider error)
	seedDispatchSession(t, store, "s-rejected")
	req6, comp6 := composeLinked(t, store, doomed.RecordID)
	rejectedHarness := &fakeHarness{onStart: func(context.Context, provider.StartTurnRequest) (provider.StartTurnResult, error) {
		return provider.StartTurnResult{}, &provider.ProviderError{
			Operation:    provider.OperationStartTurn,
			Code:         provider.ErrorCapabilityUnsupported,
			RemoteEffect: provider.RemoteEffectNotSent,
		}
	}}
	if res := mustDispatch(t, dispatchService(store), rejectedHarness, withMemory(startCommandFor("m-6-rejected", "s-rejected"), req6, comp6)); res.IntentState != execution.StateRejected {
		t.Fatalf("m-6-rejected = %+v", res)
	}

	// 7. invalidated (already invalidated intent whose payload is still present)
	seedDispatchSession(t, store, "s-invalidated")
	req7, comp7 := composeLinked(t, store, doomed.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-7-invalidated", "s-invalidated"), req7, comp7))
	mustExec(t, store, "UPDATE dispatch_intents SET state = 'invalidated', invalidated_at = ?, version = version + 1 WHERE id = 'm-7-invalidated'", memoryTime)

	expected := []seededIntent{
		{id: "m-1-recorded", wantPayload: memory.PayloadRemovedBeforeDispatch, wantEffect: memory.IntentInvalidate, wantIntentState: "invalidated", wantVersion: 2, wantInvalidated: true},
		{id: "m-2-dispatching", wantPayload: memory.PayloadRemovedDeliveryUnknown, wantEffect: memory.IntentForbidRetry, wantIntentState: "dispatching", wantVersion: 2},
		{id: "m-3-unknown", wantPayload: memory.PayloadRemovedDeliveryUnknown, wantEffect: memory.IntentForbidRetry, wantIntentState: "unknown", wantVersion: 3},
		{id: "m-4-accepted", wantPayload: memory.PayloadRemovedAfterDelivery, wantEffect: memory.IntentUnchanged, wantIntentState: "accepted", wantVersion: 3},
		{id: "m-5-diverged", wantPayload: memory.PayloadRemovedAfterDelivery, wantEffect: memory.IntentUnchanged, wantIntentState: "diverged", wantVersion: 4},
		{id: "m-6-rejected", wantPayload: memory.PayloadRemovedBeforeDispatch, wantEffect: memory.IntentUnchanged, wantIntentState: "rejected", wantVersion: 3},
		{id: "m-7-invalidated", wantPayload: memory.PayloadRemovedBeforeDispatch, wantEffect: memory.IntentUnchanged, wantIntentState: "invalidated", wantVersion: 2, wantInvalidated: true},
	}

	got, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: doomed.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != memory.DeletionDelete || got.RecordVersion != 2 || len(got.Payloads) != len(expected) || len(got.Receipts) != 1+len(expected) {
		t.Fatalf("result = %+v", got)
	}

	wantTime := formatStoredTime(deletionNow)
	for i, tc := range expected {
		p := got.Payloads[i]
		if p.ManifestID != string(tc.id) || p.Status != tc.wantPayload || p.IntentEffect != tc.wantEffect {
			t.Fatalf("payload[%d] = %+v, want id=%s status=%s effect=%s", i, p, tc.id, tc.wantPayload, tc.wantEffect)
		}
		status, hasContent, removedAt := payloadRowState(t, store, string(tc.id))
		if status != string(tc.wantPayload) || hasContent || removedAt != wantTime {
			t.Fatalf("%s payload row = (%s, hasContent=%t, removedAt=%q)", tc.id, status, hasContent, removedAt)
		}
		state, version, invAt := intentRowState(t, store, tc.id)
		if state != tc.wantIntentState || version != tc.wantVersion {
			t.Fatalf("%s intent = (%s, v=%d), want (%s, v=%d)", tc.id, state, version, tc.wantIntentState, tc.wantVersion)
		}
		if tc.id == "m-1-recorded" && invAt != wantTime {
			t.Fatalf("m-1-recorded invalidated_at = %q, want %q", invAt, wantTime)
		}
		if tc.id == "m-7-invalidated" && invAt != memoryTime {
			t.Fatalf("m-7-invalidated invalidated_at changed to %q, want %q", invAt, memoryTime)
		}
		if !tc.wantInvalidated && invAt != "" {
			t.Fatalf("%s unexpectedly got invalidated_at = %q", tc.id, invAt)
		}
		// Each removed payload has exactly one receipt matching its manifest's payload_hash.
		manifestHash := queryStrings(t, store, "SELECT payload_hash FROM context_manifests WHERE id = ?", string(tc.id))
		receiptHashes := queryStrings(t, store, "SELECT content_hash FROM context_deletion_receipts WHERE subject_kind = 'manifest_payload' AND subject_id = ?", string(tc.id))
		if !slices.Equal(receiptHashes, manifestHash) {
			t.Fatalf("%s receipt hashes = %v, want %v", tc.id, receiptHashes, manifestHash)
		}
	}

	assertNoLeakInTables(t, store)

	// Repeating the deletion is idempotent and writes nothing.
	afterFirst := dumpMemoryTables(t, store)
	again, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: doomed.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow.Add(time.Minute),
	})
	if err != nil || again.Kind != memory.DeletionAlreadyDeleted || len(again.Payloads) != 0 || len(again.Receipts) != 0 {
		t.Fatalf("repeat = %+v, err = %v", again, err)
	}
	assertUnchanged(t, afterFirst, dumpMemoryTables(t, store))
}

// When two records share a manifest, deleting the first removes the payload
// and invalidates the intent; deleting the second skips the already-removed
// payload with no duplicate receipt and no change to the payload or intent.
func TestDeleteRecordSharedManifestSkipsAlreadyRemovedPayload(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStore(t)
	first := humanAt(t, store, "Първи запис "+leakMarker, 0)
	second := humanAt(t, store, "Втори запис "+leakMarker, 1)

	seedDispatchSession(t, store, "s1")
	req, comp := composeLinked(t, store, first.RecordID, second.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("shared-1", "s1"), req, comp))

	del1, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: first.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
	})
	if err != nil || del1.Kind != memory.DeletionDelete || len(del1.Payloads) != 1 || len(del1.Receipts) != 2 {
		t.Fatalf("first deletion = %+v, err = %v", del1, err)
	}

	del2, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: second.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow.Add(time.Minute),
	})
	if err != nil || del2.Kind != memory.DeletionDelete || len(del2.Payloads) != 0 || len(del2.Receipts) != 1 {
		t.Fatalf("second deletion = %+v, err = %v", del2, err)
	}
	if count := countRows(t, store, "SELECT count(*) FROM context_deletion_receipts WHERE subject_kind = 'manifest_payload' AND subject_id = 'shared-1'"); count != 1 {
		t.Fatalf("manifest_payload receipts = %d, want 1", count)
	}
	status, hasContent, removedAt := payloadRowState(t, store, "shared-1")
	if status != string(memory.PayloadRemovedBeforeDispatch) || hasContent || removedAt != formatStoredTime(deletionNow) {
		t.Fatalf("payload after second deletion = (%s, hasContent=%t, removedAt=%q)", status, hasContent, removedAt)
	}
	state, version, invAt := intentRowState(t, store, "shared-1")
	if state != "invalidated" || version != 2 || invAt != formatStoredTime(deletionNow) {
		t.Fatalf("intent after second deletion = (%s, v=%d, inv=%q)", state, version, invAt)
	}
	assertNoLeakInTables(t, store)
}

// Payload selection includes ModeReferenced items and older versions of the
// deleted record, while leaving empty manifests, exclusion-only manifests, and
// other projects' manifests untouched.
func TestDeleteRecordPayloadSelectionBoundaries(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStore(t)

	// Record with an older version (v1) and a superseded/updated current version (v2).
	svc := recordService(store, nil)
	v1Req := humanText("Версия едно " + leakMarker)
	v1Req.Sources = []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "specs/" + leakMarker + "/v1.md"}}
	v1, err := svc.CreateRecord(ctx, v1Req)
	if err != nil {
		t.Fatal(err)
	}
	// 1. Manifest carrying v1 as included_text.
	seedDispatchSession(t, store, "s-old-ver")
	reqOld, compOld := composeLinked(t, store, v1.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-old-ver", "s-old-ver"), reqOld, compOld))

	// 2. Manifest carrying v1 in ModeReferenced (sources still appear in payload text).
	seedDispatchSession(t, store, "s-referenced")
	marker, err := render.NewMarker(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	refRendered := render.Render(render.Input{
		Marker: marker,
		Items: []render.Item{{
			RecordID: v1.RecordID, VersionID: v1.VersionID, ContentHash: v1.ContentHash,
			Trust: memory.TrustHumanApproved, Mode: render.ModeReferenced,
			Sources: v1Req.Sources,
		}},
	}, redaction.Policy{})
	if refRendered.Kind != render.RenderedPart || !strings.Contains(refRendered.Part.Text, leakMarker) {
		t.Fatalf("referenced render = %+v", refRendered)
	}
	refReq := compose.Request{ProjectID: "project", AttemptID: "attempt", Snapshot: "snapshot", ExplicitRecordIDs: []string{v1.RecordID}, Marker: marker}
	refComp := compose.Composition{
		Kind:     compose.Composed,
		Part:     refRendered.Part,
		TextHash: refRendered.TextHash,
		Search:   compose.SearchOutcome{Status: compose.SearchDisabled},
		Items: []compose.ItemResult{{
			RecordID: v1.RecordID, VersionID: v1.VersionID, Mode: render.ModeReferenced,
			Reason: "explicit", Trust: memory.TrustHumanApproved, PolicyVersion: refRendered.Items[0].PolicyVersion,
		}},
		Expected: []memory.ExpectedRecordVersion{{RecordID: v1.RecordID, VersionID: v1.VersionID, RecordVersion: 1}},
	}
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-referenced", "s-referenced"), refReq, refComp))

	// Advance the record to a newer current version v2 so m-old-ver and
	// m-referenced both reference an older version of the record.
	v2Content := "Версия две " + leakMarker
	v2 := model.MemoryRecordVersions{
		ID: v1.RecordID + "-v2", RecordID: v1.RecordID, ProjectID: "project",
		Content: &v2Content, ContentHash: "sha256:v2hash", SearchText: optional(normalizeSearchText(v2Content)),
		SearchNormalizationVersion: 1, Author: "martin", Trust: string(memory.TrustHumanApproved),
		RedactionPolicyVersion: "1", Visibility: string(memory.VisibilityProject), Origin: string(memory.OriginHuman),
		CreatedAt: formatStoredTime(recordsNow.Add(time.Minute)),
	}
	if err := insertVersion(ctx, store.db, v2); err != nil {
		t.Fatal(err)
	}
	mustExec(t, store, "UPDATE memory_records SET current_version_id = ?, version = 2 WHERE id = ?", v2.ID, v1.RecordID)

	// 3. Empty manifest (no payload row) on the same project.
	seedDispatchSession(t, store, "s-empty")
	emptyReq, emptyComp := composeLinked(t, store)
	if emptyComp.Kind != compose.ComposedEmpty {
		t.Fatalf("empty comp = %+v", emptyComp)
	}
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-empty", "s-empty"), emptyReq, emptyComp))

	// 4. Manifest that only excluded v1 (keeper is included, v1 is in context_manifest_exclusions).
	keeper := humanAt(t, store, "Запазен запис", 1)
	seedDispatchSession(t, store, "s-excluded")
	reqExcl, compExcl := composeLinked(t, store, keeper.RecordID)
	compExcl.Exclusions = append(compExcl.Exclusions, compose.Exclusion{
		RecordID: v1.RecordID, VersionID: v1.VersionID, Stage: compose.StageAdmission,
		Kind: compose.ExclusionKind("budget_exceeded"), Reason: "budget",
	})
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-excluded", "s-excluded"), reqExcl, compExcl))

	// 5. Manifest in another project.
	otherReq := humanText("Чужд проект запис")
	otherReq.Scope.ProjectID = "other-project"
	otherRec, err := svc.CreateRecord(ctx, otherReq)
	if err != nil {
		t.Fatal(err)
	}
	otherSession := sessions.Record{
		ID: "s-other", ProjectID: "other-project", RunID: "run", AttemptID: "attempt", AssignmentID: "assignment", Revision: 3,
		AdapterSessionID: "adapter-s-other", State: "open", CreatedAt: dispatchNow, UpdatedAt: dispatchNow,
	}
	if _, err := store.Sessions().Save(ctx, otherSession, 0); err != nil {
		t.Fatal(err)
	}
	otherComposer, err := compose.New(store.MemoryReader(), noFiles{}, redaction.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	otherMarker, err := render.NewMarker(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherComposeReq := compose.Request{ProjectID: "other-project", AttemptID: "attempt", Snapshot: "snapshot", ExplicitRecordIDs: []string{otherRec.RecordID}, Marker: otherMarker}
	otherComp, err := otherComposer.ComposeContext(ctx, otherComposeReq)
	if err != nil {
		t.Fatal(err)
	}
	otherCmd := startCommandFor("m-other", "s-other")
	otherCmd.Current.ProjectID = "other-project"
	recordOnlyDispatch(t, store, withMemory(otherCmd, otherComposeReq, otherComp))

	// Delete the record (now at version 2 with versions v1 and v2).
	got, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: v1.RecordID, ExpectedVersion: 2, Actor: memory.ActorHuman, Now: deletionNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != memory.DeletionDelete || len(got.Payloads) != 2 || len(got.Receipts) != 4 {
		t.Fatalf("deletion = %+v, want 2 removed payloads (m-old-ver and m-referenced) and 4 receipts", got)
	}
	for _, id := range []execution.IntentID{"m-old-ver", "m-referenced"} {
		status, hasContent, _ := payloadRowState(t, store, string(id))
		if status != string(memory.PayloadRemovedBeforeDispatch) || hasContent {
			t.Fatalf("%s payload = (%s, hasContent=%t)", id, status, hasContent)
		}
		if state := intentState(t, store, id); state != "invalidated" {
			t.Fatalf("%s state = %s, want invalidated", id, state)
		}
	}
	// Untouched manifests: empty, exclusion-only, and other project.
	if state := intentState(t, store, "m-empty"); state != "recorded" {
		t.Fatalf("m-empty state = %s, want recorded", state)
	}
	for _, id := range []execution.IntentID{"m-excluded", "m-other"} {
		status, hasContent, _ := payloadRowState(t, store, string(id))
		if status != string(memory.PayloadPresent) || !hasContent {
			t.Fatalf("%s payload = (%s, hasContent=%t), want present", id, status, hasContent)
		}
		if state := intentState(t, store, id); state != "recorded" {
			t.Fatalf("%s state = %s, want recorded", id, state)
		}
	}
	assertNoLeakInTables(t, store)
}

// End-to-end deletion around the dispatch claim using the real deletion and
// dispatch services (no manual SQL):
//   - before claim: invalidates the intent, claim returns ResultInvalidated
//     with 0 harness calls, and the session is unlocked for a fresh intent;
//   - after claim (during send): marks payload removed_delivery_unknown, send
//     finishes and settles accepted without restoring the payload;
//   - after delivery: marks payload removed_after_delivery, repetition still
//     returns ResultRecordedOutcome.
func TestDeleteRecordAroundDispatchClaimEndToEnd(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStore(t)
	kept := humanAt(t, store, "Запазено решение", 0)
	doomed1 := humanAt(t, store, "Изтрит преди claim "+leakMarker, 1)
	doomed2 := humanAt(t, store, "Изтрит по време на send "+leakMarker, 2)
	doomed3 := humanAt(t, store, "Изтрит след доставка "+leakMarker, 3)

	// 1. Deletion before claim invalidates intent, blocks send, and unlocks session.
	seedDispatchSession(t, store, "s-before")
	req1, comp1 := composeLinked(t, store, kept.RecordID, doomed1.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("start-before", "s-before"), req1, comp1))

	if res, err := (deletion.Service{Store: store.MemoryDeletion()}).DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: doomed1.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
	}); err != nil || res.Kind != memory.DeletionDelete {
		t.Fatalf("delete before claim = %+v, %v", res, err)
	}

	harness1 := &fakeHarness{}
	if got := mustDispatch(t, dispatchService(store), harness1, stored(startCommandFor("start-before", "s-before"))); got.Kind != dispatch.ResultInvalidated || harness1.calls() != 0 {
		t.Fatalf("claim after deletion = %+v, calls=%d", got, harness1.calls())
	}
	// Session is unlocked: a fresh intent with a fresh composition (without doomed1) succeeds.
	reqFresh, compFresh := composeLinked(t, store, kept.RecordID)
	fresh := mustDispatch(t, dispatchService(store), harness1, withMemory(startCommandFor("start-fresh", "s-before"), reqFresh, compFresh))
	if fresh.Kind != dispatch.ResultDispatched || fresh.IntentState != execution.StateAccepted || harness1.calls() != 1 {
		t.Fatalf("fresh dispatch after invalidation = %+v, calls=%d", fresh, harness1.calls())
	}

	// 2. Deletion after claim (while dispatching) removes payload as removed_delivery_unknown
	// and lets settlement finish cleanly without restoring the payload.
	seedDispatchSession(t, store, "s-during")
	req2, comp2 := composeLinked(t, store, doomed2.RecordID)
	harness2 := &fakeHarness{onStart: func(_ context.Context, r provider.StartTurnRequest) (provider.StartTurnResult, error) {
		res, err := (deletion.Service{Store: store.MemoryDeletion()}).DeleteRecord(ctx, deletion.Request{
			ProjectID: "project", RecordID: doomed2.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
		})
		if err != nil || res.Kind != memory.DeletionDelete || len(res.Payloads) != 1 || res.Payloads[0].Status != memory.PayloadRemovedDeliveryUnknown {
			t.Errorf("delete during send = %+v, %v", res, err)
		}
		return acceptedStart(r), nil
	}}
	during := mustDispatch(t, dispatchService(store), harness2, withMemory(startCommandFor("start-during", "s-during"), req2, comp2))
	if during.Kind != dispatch.ResultDispatched || during.IntentState != execution.StateAccepted || harness2.starts[0].Input[1].Text != comp2.Part.Text {
		t.Fatalf("dispatch during deletion = %+v", during)
	}
	status2, hasContent2, _ := payloadRowState(t, store, "start-during")
	if status2 != string(memory.PayloadRemovedDeliveryUnknown) || hasContent2 {
		t.Fatalf("payload after settlement = (%s, hasContent=%t)", status2, hasContent2)
	}

	// 3. Deletion after delivery removes payload as removed_after_delivery; repetition returns recorded outcome.
	seedDispatchSession(t, store, "s-after")
	req3, comp3 := composeLinked(t, store, doomed3.RecordID)
	harness3 := &fakeHarness{}
	afterFirst := mustDispatch(t, dispatchService(store), harness3, withMemory(startCommandFor("start-after", "s-after"), req3, comp3))
	if res, err := (deletion.Service{Store: store.MemoryDeletion()}).DeleteRecord(ctx, deletion.Request{
		ProjectID: "project", RecordID: doomed3.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
	}); err != nil || res.Kind != memory.DeletionDelete || len(res.Payloads) != 1 || res.Payloads[0].Status != memory.PayloadRemovedAfterDelivery {
		t.Fatalf("delete after delivery = %+v, %v", res, err)
	}
	status3, hasContent3, _ := payloadRowState(t, store, "start-after")
	if status3 != string(memory.PayloadRemovedAfterDelivery) || hasContent3 {
		t.Fatalf("payload after delivery deletion = (%s, hasContent=%t)", status3, hasContent3)
	}
	if again := mustDispatch(t, dispatchService(store), harness3, stored(startCommandFor("start-after", "s-after"))); again.Kind != dispatch.ResultRecordedOutcome || again.Outcome != afterFirst.Outcome || harness3.calls() != 1 {
		t.Fatalf("repetition after delivery deletion = %+v, calls=%d", again, harness3.calls())
	}

	assertNoLeakInTables(t, store)
}

// Concurrent DeleteRecord and DispatchStartTurn claim on a recorded intent
// serialize on the database write lock: either deletion wins (invalidated, 0
// calls, removed_before_dispatch) or claim wins (accepted, 1 call,
// removed_delivery_unknown or removed_after_delivery).
func TestDeleteRecordRacesDispatchClaimOnRecordedIntent(t *testing.T) {
	ctx := context.Background()
	for iter := range 10 {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("race-%d.db", iter))
		storeA, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		storeB, err := Open(ctx, path)
		if err != nil {
			storeA.Close()
			t.Fatal(err)
		}
		doomed := humanAt(t, storeA, fmt.Sprintf("Състезание %d %s", iter, leakMarker), 0)
		seedDispatchSession(t, storeA, "s-race")
		req, comp := composeLinked(t, storeA, doomed.RecordID)
		recordOnlyDispatch(t, storeA, withMemory(startCommandFor("race-1", "s-race"), req, comp))

		harness := &fakeHarness{}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var dispRes dispatch.Result
		var dispErr error
		var delRes deletion.Result
		var delErr error
		go func() {
			defer wg.Done()
			<-start
			dispRes, dispErr = dispatchService(storeA).DispatchStartTurn(ctx, harness, stored(startCommandFor("race-1", "s-race")))
		}()
		go func() {
			defer wg.Done()
			<-start
			delRes, delErr = (deletion.Service{Store: storeB.MemoryDeletion()}).DeleteRecord(ctx, deletion.Request{
				ProjectID: "project", RecordID: doomed.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow,
			})
		}()
		close(start)
		wg.Wait()

		if dispErr != nil || delErr != nil {
			storeA.Close()
			storeB.Close()
			t.Fatalf("iter %d: dispErr=%v delErr=%v", iter, dispErr, delErr)
		}
		if delRes.Kind != memory.DeletionDelete || len(delRes.Payloads) != 1 {
			storeA.Close()
			storeB.Close()
			t.Fatalf("iter %d: delRes = %+v", iter, delRes)
		}
		status, hasContent, _ := payloadRowState(t, storeA, "race-1")
		if hasContent {
			storeA.Close()
			storeB.Close()
			t.Fatalf("iter %d: payload content remained", iter)
		}
		switch dispRes.Kind {
		case dispatch.ResultInvalidated:
			if harness.calls() != 0 || status != string(memory.PayloadRemovedBeforeDispatch) || intentState(t, storeA, "race-1") != "invalidated" {
				storeA.Close()
				storeB.Close()
				t.Fatalf("iter %d invalidated invariant broken: calls=%d status=%s state=%s", iter, harness.calls(), status, intentState(t, storeA, "race-1"))
			}
		case dispatch.ResultDispatched:
			if harness.calls() != 1 || intentState(t, storeA, "race-1") != "accepted" ||
				(status != string(memory.PayloadRemovedDeliveryUnknown) && status != string(memory.PayloadRemovedAfterDelivery)) {
				storeA.Close()
				storeB.Close()
				t.Fatalf("iter %d dispatched invariant broken: calls=%d status=%s state=%s", iter, harness.calls(), status, intentState(t, storeA, "race-1"))
			}
		default:
			storeA.Close()
			storeB.Close()
			t.Fatalf("iter %d unexpected dispatch result = %+v", iter, dispRes)
		}
		if count := countRows(t, storeA, "SELECT count(*) FROM context_deletion_receipts WHERE subject_kind = 'manifest_payload' AND subject_id = 'race-1'"); count != 1 {
			storeA.Close()
			storeB.Close()
			t.Fatalf("iter %d receipts = %d, want 1", iter, count)
		}
		assertNoLeakInTables(t, storeA)
		storeA.Close()
		storeB.Close()
	}
}

// Guarded payload/intent writes roll back the entire transaction on divergence,
// and a failed COMMIT rolls back record, payload, intent and receipts together.
func TestDeleteRecordRollsBackPayloadAndIntentOnDivergenceOrCommitFailure(t *testing.T) {
	ctx := context.Background()

	t.Run("diverged payload or intent rolls back everything", func(t *testing.T) {
		store := openMemoryStore(t)
		doomed := humanAt(t, store, "Откат "+leakMarker, 0)
		seedDispatchSession(t, store, "s-rec")
		req1, comp1 := composeLinked(t, store, doomed.RecordID)
		recordOnlyDispatch(t, store, withMemory(startCommandFor("m-rec", "s-rec"), req1, comp1))

		seedDispatchSession(t, store, "s-done")
		req2, comp2 := composeLinked(t, store, doomed.RecordID)
		mustDispatch(t, dispatchService(store), &fakeHarness{}, withMemory(startCommandFor("m-done", "s-done"), req2, comp2))

		// Another project's manifest.
		otherReq := humanText("Чужд")
		otherReq.Scope.ProjectID = "other"
		otherRec, err := recordService(store, nil).CreateRecord(ctx, otherReq)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Sessions().Save(ctx, sessions.Record{
			ID: "s-other", ProjectID: "other", RunID: "run", AttemptID: "attempt", AssignmentID: "assignment", Revision: 3,
			AdapterSessionID: "adapter-s-other", State: "open", CreatedAt: dispatchNow, UpdatedAt: dispatchNow,
		}, 0); err != nil {
			t.Fatal(err)
		}
		otherComposer, err := compose.New(store.MemoryReader(), noFiles{}, redaction.Policy{})
		if err != nil {
			t.Fatal(err)
		}
		otherMarker, err := render.NewMarker(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		otherComposeReq := compose.Request{ProjectID: "other", AttemptID: "attempt", Snapshot: "snapshot", ExplicitRecordIDs: []string{otherRec.RecordID}, Marker: otherMarker}
		otherComp, err := otherComposer.ComposeContext(ctx, otherComposeReq)
		if err != nil {
			t.Fatal(err)
		}
		otherCmd := startCommandFor("m-other", "s-other")
		otherCmd.Current.ProjectID = "other"
		recordOnlyDispatch(t, store, withMemory(otherCmd, otherComposeReq, otherComp))

		versions := []memory.VersionDeletionState{{VersionID: doomed.VersionID, ContentHash: doomed.ContentHash}}
		before := dumpMemoryTables(t, store)
		beforeIntents := queryStrings(t, store, "SELECT id || ':' || state || ':' || CAST(version AS TEXT) FROM dispatch_intents ORDER BY id")

		cases := map[string][]deletion.PayloadRemoval{
			"missing manifest": {{ManifestID: "no-such", IntentID: "m-rec", IntentVersion: 1, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentInvalidate}},
			"foreign project":  {{ManifestID: "m-other", IntentID: "m-other", IntentVersion: 1, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentInvalidate}},
			"stale intent ver": {{ManifestID: "m-rec", IntentID: "m-rec", IntentVersion: 99, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentInvalidate}},
			"non-recorded inv": {{ManifestID: "m-done", IntentID: "m-done", IntentVersion: 3, Status: memory.PayloadRemovedBeforeDispatch, IntentEffect: memory.IntentInvalidate}},
		}
		for name, payloads := range cases {
			err := store.MemoryDeletion().WithinRecordDeletion(ctx, func(tx deletion.Transaction) error {
				return tx.DeleteRecordContent(ctx, deletion.Deletion{
					ProjectID: "project", RecordID: doomed.RecordID, ExpectedVersion: 1,
					Versions: versions, Payloads: payloads, DeletedAt: deletionNow,
				})
			})
			if !errors.Is(err, ErrMemoryDeletionDiverged) {
				t.Fatalf("%s: err = %v, want ErrMemoryDeletionDiverged", name, err)
			}
			assertUnchanged(t, before, dumpMemoryTables(t, store))
			afterIntents := queryStrings(t, store, "SELECT id || ':' || state || ':' || CAST(version AS TEXT) FROM dispatch_intents ORDER BY id")
			if !slices.Equal(beforeIntents, afterIntents) {
				t.Fatalf("%s: intents changed %v -> %v", name, beforeIntents, afterIntents)
			}
		}
	})

	t.Run("commit failure rolls back payload and intent invalidation", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commit-fail.db")
		seeded, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		doomed := humanAt(t, seeded, "Запис за commit fail "+leakMarker, 0)
		seedDispatchSession(t, seeded, "s1")
		req, comp := composeLinked(t, seeded, doomed.RecordID)
		recordOnlyDispatch(t, seeded, withMemory(startCommandFor("m-fail", "s1"), req, comp))
		if err := seeded.Close(); err != nil {
			t.Fatal(err)
		}

		db, connector := openFaulty(t, path, 5000)
		store := &Store{db: db}
		before := dumpMemoryTables(t, store)
		commitErr := errors.New("injected commit failure")
		connector.inject("COMMIT", commitErr, 1)

		deleteReq := deletion.Request{ProjectID: "project", RecordID: doomed.RecordID, ExpectedVersion: 1, Actor: memory.ActorHuman, Now: deletionNow}
		if _, err := (deletion.Service{Store: store.MemoryDeletion()}).DeleteRecord(ctx, deleteReq); !errors.Is(err, commitErr) {
			t.Fatalf("expected commit failure, got %v", err)
		}
		assertUnchanged(t, before, dumpMemoryTables(t, store))
		if state := intentState(t, store, "m-fail"); state != "recorded" {
			t.Fatalf("intent state after failed commit = %s, want recorded", state)
		}

		got, err := deletion.Service{Store: store.MemoryDeletion()}.DeleteRecord(ctx, deleteReq)
		if err != nil || got.Kind != memory.DeletionDelete || len(got.Payloads) != 1 || len(got.Receipts) != 2 {
			t.Fatalf("retry after rollback = %+v, %v", got, err)
		}
		if state := intentState(t, store, "m-fail"); state != "invalidated" {
			t.Fatalf("intent state after retry = %s, want invalidated", state)
		}
		assertNoLeakInTables(t, store)
	})
}

// Confirming an agent's delete suggestion via audit.Service.ConfirmSuggestion
// runs deletion.Service.DeleteWithin in the same transaction, removing present
// manifest payloads and invalidating recorded intents atomically.
func TestAuditConfirmDeleteSuggestionRemovesPayloadAndInvalidatesIntent(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStore(t)
	doomed := humanAt(t, store, "Стар запис за одит "+leakMarker, 0)
	seedDispatchSession(t, store, "s-audit")
	req, comp := composeLinked(t, store, doomed.RecordID)
	recordOnlyDispatch(t, store, withMemory(startCommandFor("m-audit", "s-audit"), req, comp))

	svc := auditService(store)
	recorded, err := svc.RecordSuggestions(ctx, audit.RecordRequest{
		Report:    auditReport(suggestionEntry(doomed, memory.SuggestDelete, "вече не е вярно")),
		ProjectID: "project", Reviewer: "audit-agent", Now: recordsNow.Add(time.Minute),
	})
	if err != nil || len(recorded.Recorded) != 1 || recorded.Recorded[0].Result.ReviewID == "" {
		t.Fatalf("record suggestions = %+v, %v", recorded, err)
	}

	confirmed, err := svc.ConfirmSuggestion(ctx, audit.ConfirmRequest{
		ProjectID: "project", ReviewID: recorded.Recorded[0].Result.ReviewID, ExpectedVersion: 1,
		Actor: memory.ActorHuman, Reviewer: "martin", Now: deletionNow,
	})
	if err != nil || confirmed.Kind != memory.SuggestionApplies || !confirmed.Applied || len(confirmed.Deletion.Payloads) != 1 {
		t.Fatalf("confirm delete = %+v, %v", confirmed, err)
	}
	status, hasContent, _ := payloadRowState(t, store, "m-audit")
	if status != string(memory.PayloadRemovedBeforeDispatch) || hasContent {
		t.Fatalf("payload = (%s, hasContent=%t)", status, hasContent)
	}
	if state := intentState(t, store, "m-audit"); state != "invalidated" {
		t.Fatalf("intent state = %s, want invalidated", state)
	}
	harness := &fakeHarness{}
	if got := mustDispatch(t, dispatchService(store), harness, stored(startCommandFor("m-audit", "s-audit"))); got.Kind != dispatch.ResultInvalidated || harness.calls() != 0 {
		t.Fatalf("claim after audit delete = %+v, calls=%d", got, harness.calls())
	}
	assertNoLeakInTables(t, store)
}
