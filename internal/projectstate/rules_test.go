package projectstate

import (
	"strings"
	"testing"
	"time"
)

var ruleTestTime = time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

func int64Ptr(v int64) *int64 { return &v }

func TestDecideTodoWrite(t *testing.T) {
	valid := TodoWriteFacts{
		ProjectID:     "proj-1",
		ThreadID:      "thread-1",
		Ordinal:       0,
		Title:         "Implement migration",
		Status:        TodoPending,
		PolicyVersion: "2",
		Now:           ruleTestTime,
	}
	if d := DecideTodoWrite(valid); d.Kind != TodoWriteAllowed {
		t.Fatalf("valid create = %+v", d)
	}
	blocked := valid
	blocked.Status = TodoBlocked
	blocked.BlockerReason = "waiting for review"
	if d := DecideTodoWrite(blocked); d.Kind != TodoWriteAllowed {
		t.Fatalf("blocked with reason = %+v", d)
	}
	blockedNoReason := valid
	blockedNoReason.Status = TodoBlocked
	if d := DecideTodoWrite(blockedNoReason); d.Kind != TodoWriteRejected {
		t.Fatalf("blocked without reason = %+v", d)
	}
	nonBlockedWithReason := valid
	nonBlockedWithReason.BlockerReason = "leftover"
	if d := DecideTodoWrite(nonBlockedWithReason); d.Kind != TodoWriteRejected {
		t.Fatalf("non-blocked with reason = %+v", d)
	}
	conflict := valid
	conflict.IsUpdate = true
	conflict.ExistingFound = true
	conflict.ExistingVersion = 3
	conflict.ExpectedVersion = 2
	if d := DecideTodoWrite(conflict); d.Kind != TodoWriteVersionConflict {
		t.Fatalf("version conflict = %+v", d)
	}
	oversized := valid
	oversized.Title = strings.Repeat("a", MaxTextFieldBytes+1)
	if d := DecideTodoWrite(oversized); d.Kind != TodoWriteRejected {
		t.Fatalf("oversized title = %+v", d)
	}
}

func TestDecideTodoReorder(t *testing.T) {
	if d := DecideTodoReorder(TodoReorderFacts{
		ProjectID: "p", ThreadID: "t", OrderedIDs: []string{"a", "b"}, Now: ruleTestTime,
	}); d.Kind != TodoReorderAllowed {
		t.Fatalf("valid reorder = %+v", d)
	}
	for name, facts := range map[string]TodoReorderFacts{
		"empty ids":     {ProjectID: "p", ThreadID: "t", Now: ruleTestTime},
		"duplicate id":  {ProjectID: "p", ThreadID: "t", OrderedIDs: []string{"a", "a"}, Now: ruleTestTime},
		"empty item id": {ProjectID: "p", ThreadID: "t", OrderedIDs: []string{""}, Now: ruleTestTime},
		"zero time":     {ProjectID: "p", ThreadID: "t", OrderedIDs: []string{"a"}},
	} {
		if d := DecideTodoReorder(facts); d.Kind != TodoReorderRejected {
			t.Fatalf("%s = %+v, want rejected", name, d)
		}
	}
}

func TestDecideHandoverWrite(t *testing.T) {
	valid := HandoverWriteFacts{
		ProjectID:          "p",
		ThreadID:           "t",
		AuthorActor:        ActorBot,
		AuthorID:           "coder",
		Summary:            "Implemented schema v3",
		CurrentState:       "Tests passing",
		NextStep:           "Open PR",
		LastVerificationID: "verify-1",
		VerificationFound:  true,
		PolicyVersion:      "2",
		Now:                ruleTestTime,
	}
	if d := DecideHandoverWrite(valid); d.Kind != HandoverWriteAllowed {
		t.Fatalf("valid handover = %+v", d)
	}
	missingVer := valid
	missingVer.VerificationFound = false
	if d := DecideHandoverWrite(missingVer); d.Kind != HandoverWriteVerificationMissing {
		t.Fatalf("missing verification = %+v", d)
	}
}

// Unicode lowercasing can expand UTF-8 byte length (in Go's strings.ToLower,
// 'Ⱥ' U+023A is 2 UTF-8 bytes and lowercases to 'ⱥ' U+2C65 which is 3 UTF-8
// bytes). DecideNoteWrite measures the post-normalization SearchTextBytes and
// refuses cleanly before SQLite CHECK.
func TestDecideNoteWritePostNormalizationUnicodeExpansion(t *testing.T) {
	// Content at exact MaxStoredContentBytes using 2-byte 'Ⱥ' (U+023A): raw
	// bytes fit the content cap, but strings.ToLower expands every 2-byte 'Ⱥ'
	// to 3-byte 'ⱥ' (196608 bytes), overflowing MaxNoteSearchBytes (135169).
	expandingContent := strings.Repeat("\u023A", MaxStoredContentBytes/2) // 131072 raw bytes
	if len(expandingContent) != MaxStoredContentBytes {
		t.Fatalf("setup raw length = %d", len(expandingContent))
	}
	lowered := strings.ToLower("Title\n" + expandingContent)
	if len(lowered) <= MaxNoteSearchBytes {
		t.Fatalf("expected Unicode lowercasing to expand beyond %d, got %d", MaxNoteSearchBytes, len(lowered))
	}
	decision := DecideNoteWrite(NoteWriteFacts{
		ProjectID:       "p",
		Slug:            "unicode-expansion",
		Title:           "Title",
		Content:         expandingContent,
		SearchTextBytes: int64(len(lowered)),
		Actor:           ActorHuman,
		ActorID:         "martin",
		PolicyVersion:   "2",
		Now:             ruleTestTime,
	})
	if decision.Kind != NoteWriteRejected {
		t.Fatalf("post-normalization overflow decision = %+v, want rejected", decision)
	}

	// Turkish dotted capital I (İ, U+0130) and capital sharp S (ẞ, U+1E9E) within cap are accepted.
	mixedUnicode := strings.Repeat("İẞ", 100)
	mixedLower := strings.ToLower("Title\n" + mixedUnicode)
	if d := DecideNoteWrite(NoteWriteFacts{
		ProjectID:       "p",
		Slug:            "mixed-unicode",
		Title:           "Title",
		Content:         mixedUnicode,
		SearchTextBytes: int64(len(mixedLower)),
		Actor:           ActorHuman,
		ActorID:         "martin",
		PolicyVersion:   "2",
		Now:             ruleTestTime,
	}); d.Kind != NoteWriteAllowed {
		t.Fatalf("mixed unicode note = %+v, want allowed", d)
	}

	// Slug with whitespace is rejected.
	if d := DecideNoteWrite(NoteWriteFacts{
		ProjectID: "p", Slug: "bad slug", Title: "T", SearchTextBytes: 1,
		Actor: ActorHuman, ActorID: "martin", PolicyVersion: "2", Now: ruleTestTime,
	}); d.Kind != NoteWriteRejected {
		t.Fatalf("whitespace slug = %+v, want rejected", d)
	}
}

func TestDecideVerificationWriteFourArmExitCode(t *testing.T) {
	base := VerificationWriteFacts{
		ProjectID:       "p",
		Kind:            VerificationTest,
		Command:         "go test ./...",
		DurationMS:      150,
		Summary:         "ok",
		RecordedByActor: ActorSystem,
		RecordedByID:    "runner",
		PolicyVersion:   "2",
		StartedAt:       ruleTestTime,
		FinishedAt:      ruleTestTime.Add(time.Second),
	}
	for name, tc := range map[string]struct {
		status VerificationStatus
		code   *int64
		want   VerificationWriteKind
	}{
		"passed with 0":        {VerificationPassed, int64Ptr(0), VerificationWriteAllowed},
		"passed with non-zero": {VerificationPassed, int64Ptr(1), VerificationWriteRejected},
		"passed with nil":      {VerificationPassed, nil, VerificationWriteRejected},
		"failed with 1":        {VerificationFailed, int64Ptr(1), VerificationWriteAllowed},
		"failed with 0":        {VerificationFailed, int64Ptr(0), VerificationWriteRejected},
		"failed with nil":      {VerificationFailed, nil, VerificationWriteRejected},
		"skipped with nil":     {VerificationSkipped, nil, VerificationWriteAllowed},
		"skipped with 0":       {VerificationSkipped, int64Ptr(0), VerificationWriteRejected},
		"error with nil":       {VerificationError, nil, VerificationWriteAllowed},
		"error with 137":       {VerificationError, int64Ptr(137), VerificationWriteAllowed},
		"error with 0":         {VerificationError, int64Ptr(0), VerificationWriteRejected},
	} {
		t.Run(name, func(t *testing.T) {
			f := base
			f.Status, f.ExitCode = tc.status, tc.code
			if d := DecideVerificationWrite(f); d.Kind != tc.want {
				t.Fatalf("decision = %+v, want %s", d, tc.want)
			}
		})
	}
	backwards := base
	backwards.Status, backwards.ExitCode = VerificationPassed, int64Ptr(0)
	backwards.FinishedAt = ruleTestTime.Add(-time.Second)
	if d := DecideVerificationWrite(backwards); d.Kind != VerificationWriteRejected {
		t.Fatalf("finished before started = %+v, want rejected", d)
	}
}

func TestDecideQuotaWindow(t *testing.T) {
	sofia := time.FixedZone("UTC+2", 2*3600)
	ref := time.Date(2026, 12, 10, 1, 30, 0, 0, sofia) // 2026-12-09T23:30:00Z

	day := DecideQuotaWindow(QuotaWindowFacts{Kind: QuotaWindowDay, Now: ref})
	if day.Kind != QuotaWindowValid || !day.Since.Equal(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)) || !day.Until.Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("day window = %+v", day)
	}
	month := DecideQuotaWindow(QuotaWindowFacts{Kind: QuotaWindowMonth, Now: ref})
	if month.Kind != QuotaWindowValid || !month.Since.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !month.Until.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month window = %+v", month)
	}
	custom := DecideQuotaWindow(QuotaWindowFacts{Kind: QuotaWindowCustom, Since: ref, Until: ref.Add(time.Hour)})
	if custom.Kind != QuotaWindowValid || custom.Since.Location() != time.UTC || custom.Until.Location() != time.UTC {
		t.Fatalf("custom window = %+v", custom)
	}
	if d := DecideQuotaWindow(QuotaWindowFacts{Kind: QuotaWindowCustom, Since: ref, Until: ref}); d.Kind != QuotaWindowInvalid {
		t.Fatalf("empty custom window = %+v", d)
	}
	if d := DecideQuotaWindow(QuotaWindowFacts{Kind: "week", Now: ref}); d.Kind != QuotaWindowInvalid {
		t.Fatalf("unknown window = %+v", d)
	}
}

func TestSanitizePRURL(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  string
		want string
		ok   bool
	}{
		"strips userinfo query and fragment": {
			raw:  "https://oauth2:glpat-secret@gitlab.example.com/org/repo/-/merge_requests/42?token=abc#note_1",
			want: "https://gitlab.example.com/org/repo/-/merge_requests/42",
			ok:   true,
		},
		"clean github pr": {
			raw:  "HTTPS://github.com/MartinAndreev/conduit/pull/21",
			want: "https://github.com/MartinAndreev/conduit/pull/21",
			ok:   true,
		},
		"rejects non-http":   {raw: "javascript:alert(1)", ok: false},
		"rejects empty host": {raw: "https:///pull/1", ok: false},
		"rejects empty":      {raw: "   ", ok: false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := SanitizePRURL(tc.raw)
			if (err == nil) != tc.ok {
				t.Fatalf("SanitizePRURL(%q) err=%v, want ok=%v", tc.raw, err, tc.ok)
			}
			if tc.ok && got != tc.want {
				t.Fatalf("SanitizePRURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestDecideWorktreeCacheWriteAndDelete(t *testing.T) {
	base := WorktreeCacheWriteFacts{
		ProjectID:     "p",
		Role:          WorktreeIntegration,
		CanonicalPath: "/tmp/wt-main",
		BranchName:    "feature/con-3",
		Availability:  WorktreeAvailable,
		SyncedAt:      ruleTestTime,
	}
	if d := DecideWorktreeCacheWrite(base); d.Kind != WorktreeCacheInsert {
		t.Fatalf("insert = %+v", d)
	}
	upd := base
	upd.ExistingFound, upd.ExistingID, upd.ExistingVersion = true, "wt-1", 2
	if d := DecideWorktreeCacheWrite(upd); d.Kind != WorktreeCacheUpdateInPlace {
		t.Fatalf("update in place = %+v", d)
	}
	selfParent := upd
	selfParent.ParentWorktreeID, selfParent.ParentFound = "wt-1", true
	if d := DecideWorktreeCacheWrite(selfParent); d.Kind != WorktreeCacheRejected {
		t.Fatalf("self parent = %+v", d)
	}
	childNoParent := base
	childNoParent.Role = WorktreeChild
	if d := DecideWorktreeCacheWrite(childNoParent); d.Kind != WorktreeCacheRejected {
		t.Fatalf("child without parent = %+v", d)
	}
	if d := DecideWorktreeDelete(WorktreeDeleteFacts{ProjectID: "p", WorktreeID: "wt-1", Found: true, ChildCount: 1}); d.Kind != WorktreeDeleteHasChildren {
		t.Fatalf("delete with children = %+v", d)
	}
	if d := DecideWorktreeDelete(WorktreeDeleteFacts{ProjectID: "p", WorktreeID: "wt-1", Found: true, ChildCount: 0}); d.Kind != WorktreeDeleteAllowed {
		t.Fatalf("delete without children = %+v", d)
	}
}

func TestDecideCrossLinkAndRetention(t *testing.T) {
	validLink := CrossLinkWriteFacts{
		ProjectID:      "p",
		FromKind:       LinkNote,
		FromID:         "note-1",
		ToKind:         LinkFile,
		ToID:           "internal/storage/turso/schema/schema.go",
		Relation:       LinkDocuments,
		CreatedByActor: ActorHuman,
		CreatedByID:    "martin",
		CreatedAt:      ruleTestTime,
	}
	if d := DecideCrossLinkWrite(validLink); d.Kind != CrossLinkAllowed {
		t.Fatalf("valid file cross-link = %+v", d)
	}
	selfLink := validLink
	selfLink.ToKind, selfLink.ToID = LinkNote, "note-1"
	if d := DecideCrossLinkWrite(selfLink); d.Kind != CrossLinkRejected {
		t.Fatalf("self link = %+v", d)
	}

	ret := DecideRetentionCutoff(RetentionFacts{ProjectID: "p", Now: ruleTestTime, Retention: 30 * 24 * time.Hour})
	if ret.Kind != RetentionAllowed || !ret.Cutoff.Equal(ruleTestTime.Add(-30*24*time.Hour)) {
		t.Fatalf("retention = %+v", ret)
	}
	if d := DecideRetentionCutoff(RetentionFacts{Now: ruleTestTime, Retention: 0}); d.Kind != RetentionRejected {
		t.Fatalf("zero retention = %+v", d)
	}
}
