package turso

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso/schema"
)

func openProjectStateTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "project-state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestProjectStateBoundsMatchSchema(t *testing.T) {
	if schema.MaxIdentityBytes != projectstate.MaxIdentityBytes {
		t.Fatalf("MaxIdentityBytes: schema=%d domain=%d", schema.MaxIdentityBytes, projectstate.MaxIdentityBytes)
	}
	if schema.MaxTimestampBytes != projectstate.MaxTimestampBytes {
		t.Fatalf("MaxTimestampBytes: schema=%d domain=%d", schema.MaxTimestampBytes, projectstate.MaxTimestampBytes)
	}
	if schema.MaxTextFieldBytes != projectstate.MaxTextFieldBytes {
		t.Fatalf("MaxTextFieldBytes: schema=%d domain=%d", schema.MaxTextFieldBytes, projectstate.MaxTextFieldBytes)
	}
	if schema.MaxStoredContentBytes != projectstate.MaxStoredContentBytes {
		t.Fatalf("MaxStoredContentBytes: schema=%d domain=%d", schema.MaxStoredContentBytes, projectstate.MaxStoredContentBytes)
	}
	if schema.MaxNoteSearchBytes != projectstate.MaxNoteSearchBytes {
		t.Fatalf("MaxNoteSearchBytes: schema=%d domain=%d", schema.MaxNoteSearchBytes, projectstate.MaxNoteSearchBytes)
	}
	if schema.ContentHashBytes != projectstate.ContentHashBytes {
		t.Fatalf("ContentHashBytes: schema=%d domain=%d", schema.ContentHashBytes, projectstate.ContentHashBytes)
	}
}

func TestProjectStateEnumerationsMatchDomain(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)

	for _, status := range projectstate.TodoStatuses() {
		var blocker, completed any
		if status == projectstate.TodoBlocked {
			blocker = "blocked"
		}
		if status.IsTerminal() {
			completed = memoryTime
		}
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO thread_todos (id, project_id, thread_id, ordinal, title, status, blocker_reason, redaction_policy_version, version, created_at, updated_at, completed_at)
			 VALUES (?, 'p', 't', 0, 'title', ?, ?, '2', 1, ?, ?, ?)`,
			"todo-"+string(status), string(status), blocker, memoryTime, memoryTime, completed); err != nil {
			t.Fatalf("todo status %s rejected: %v", status, err)
		}
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO thread_todos (id, project_id, thread_id, ordinal, title, status, redaction_policy_version, version, created_at, updated_at)
		 VALUES ('todo-bad', 'p', 't', 0, 'title', 'unknown', '2', 1, ?, ?)`, memoryTime, memoryTime); err == nil {
		t.Fatal("unknown todo status accepted")
	}

	for _, kind := range projectstate.VerificationKinds() {
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO verification_runs (id, project_id, kind, status, command, exit_code, duration_ms, summary, recorded_by_actor, recorded_by_id, redaction_policy_version, started_at, finished_at)
			 VALUES (?, 'p', ?, 'passed', 'cmd', 0, 10, 'ok', 'system', 'sys', '2', ?, ?)`,
			"vkind-"+string(kind), string(kind), memoryTime, memoryTime); err != nil {
			t.Fatalf("verification kind %s rejected: %v", kind, err)
		}
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO verification_runs (id, project_id, kind, status, command, exit_code, duration_ms, summary, recorded_by_actor, recorded_by_id, redaction_policy_version, started_at, finished_at)
		 VALUES ('vkind-bad', 'p', 'unknown', 'passed', 'cmd', 0, 10, 'ok', 'system', 'sys', '2', ?, ?)`, memoryTime, memoryTime); err == nil {
		t.Fatal("unknown verification kind accepted")
	}

	// Verify 4-arm exit_code CHECK parity with DecideVerificationWrite.
	for name, tc := range map[string]struct {
		status projectstate.VerificationStatus
		code   any
		wantOK bool
	}{
		"passed 0":     {projectstate.VerificationPassed, 0, true},
		"passed 1":     {projectstate.VerificationPassed, 1, false},
		"passed nil":   {projectstate.VerificationPassed, nil, false},
		"failed 1":     {projectstate.VerificationFailed, 1, true},
		"failed 0":     {projectstate.VerificationFailed, 0, false},
		"failed nil":   {projectstate.VerificationFailed, nil, false},
		"skipped nil":  {projectstate.VerificationSkipped, nil, true},
		"skipped 0":    {projectstate.VerificationSkipped, 0, false},
		"error nil":    {projectstate.VerificationError, nil, true},
		"error 137":    {projectstate.VerificationError, 137, true},
		"error 0":      {projectstate.VerificationError, 0, false},
	} {
		_, err := store.db.ExecContext(ctx,
			`INSERT INTO verification_runs (id, project_id, kind, status, command, exit_code, duration_ms, summary, recorded_by_actor, recorded_by_id, redaction_policy_version, started_at, finished_at)
			 VALUES (?, 'p', 'test', ?, 'go test', ?, 5, 'summary', 'bot', 'coder', '2', ?, ?)`,
			"vstatus-"+strings.ReplaceAll(name, " ", "-"), string(tc.status), tc.code, memoryTime, memoryTime)
		if (err == nil) != tc.wantOK {
			t.Fatalf("verification %s: err=%v, wantOK=%v", name, err, tc.wantOK)
		}
	}

	for _, kind := range projectstate.TelemetryEventKinds() {
		var errCode any
		if kind == projectstate.TelemetryError {
			errCode = "boom"
		}
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO telemetry_events (id, project_id, harness_id, event_kind, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_micro_usd, duration_ms, hop_count, error_code, redaction_policy_version, observed_at)
			 VALUES (?, 'p', 'codex', ?, 1, 2, 0, 0, 10, 50, 0, ?, '2', ?)`,
			"tel-"+string(kind), string(kind), errCode, memoryTime); err != nil {
			t.Fatalf("telemetry kind %s rejected: %v", kind, err)
		}
	}

	// Cross-link entity kinds (including 'file' and 'artifact') and relations.
	for _, kind := range projectstate.LinkEntityKinds() {
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO project_cross_links (id, project_id, from_kind, from_id, to_kind, to_id, relation, created_by_actor, created_by_id, created_at)
			 VALUES (?, 'p', ?, 'from-1', 'thread', 'to-1', 'references', 'human', 'martin', ?)`,
			"link-kind-"+string(kind), string(kind), memoryTime); err != nil {
			t.Fatalf("cross-link kind %s rejected: %v", kind, err)
		}
	}
	for _, rel := range projectstate.LinkRelations() {
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO project_cross_links (id, project_id, from_kind, from_id, to_kind, to_id, relation, created_by_actor, created_by_id, created_at)
			 VALUES (?, 'p', 'note', 'n-1', 'file', 'a.go', ?, 'bot', 'coder', ?)`,
			"link-rel-"+string(rel), string(rel), memoryTime); err != nil {
			t.Fatalf("cross-link relation %s rejected: %v", rel, err)
		}
	}
}

// Explicitly exercises tursogo v0.8.3 MATCH SIMPLE behavior for partial-NULL
// composite foreign keys (NULL nullable reference column + non-NULL project_id)
// as well as rejecting cross-project non-NULL references.
func TestPartialNullAndCrossProjectCompositeForeignKeys(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)

	// 1. Handover with last_verification_id = NULL and non-NULL project_id must succeed.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO thread_handovers (id, project_id, thread_id, sequence, author_actor, author_id, summary, current_state, next_step, last_verification_id, redaction_policy_version, created_at)
		 VALUES ('h-null-ver', 'proj-a', 't-1', 1, 'bot', 'coder', 'done', 'green', 'pr', NULL, '2', ?)`, memoryTime); err != nil {
		t.Fatalf("handover with NULL last_verification_id failed: %v", err)
	}

	// Cross-project verification reference must fail.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO verification_runs (id, project_id, kind, status, command, exit_code, duration_ms, summary, recorded_by_actor, recorded_by_id, redaction_policy_version, started_at, finished_at)
		 VALUES ('ver-b', 'proj-b', 'test', 'passed', 'go test', 0, 10, 'ok', 'system', 'sys', '2', ?, ?)`, memoryTime, memoryTime); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO thread_handovers (id, project_id, thread_id, sequence, author_actor, author_id, summary, current_state, next_step, last_verification_id, redaction_policy_version, created_at)
		 VALUES ('h-cross', 'proj-a', 't-1', 2, 'bot', 'coder', 'done', 'green', 'pr', 'ver-b', '2', ?)`, memoryTime); err == nil {
		t.Fatal("cross-project last_verification_id accepted")
	}

	// 2. Integration worktree with parent_worktree_id = NULL and non-NULL project_id must succeed.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO worktree_cache (id, project_id, role, canonical_path, branch_name, dirty, availability, version, synced_at)
		 VALUES ('wt-a', 'proj-a', 'integration', '/tmp/a', 'main', 0, 'available', 1, ?)`, memoryTime); err != nil {
		t.Fatalf("worktree with NULL parent_worktree_id failed: %v", err)
	}
	// Cross-project child worktree must fail.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO worktree_cache (id, project_id, parent_worktree_id, role, canonical_path, branch_name, dirty, availability, version, synced_at)
		 VALUES ('wt-b-child', 'proj-b', 'wt-a', 'child', '/tmp/b', 'feat', 0, 'available', 1, ?)`, memoryTime); err == nil {
		t.Fatal("cross-project parent_worktree_id accepted")
	}

	// 3. Pull request with worktree_id = NULL and non-NULL project_id must succeed.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO pull_request_cache (id, project_id, worktree_id, provider, external_id, url, title, head_branch, base_branch, state, ci_status, has_merge_conflicts, unresolved_review_count, redaction_policy_version, version, synced_at)
		 VALUES ('pr-null-wt', 'proj-a', NULL, 'github', '1', 'https://github.com/o/r/pull/1', 'PR', 'feat', 'main', 'open', 'passing', 0, 0, '2', 1, ?)`, memoryTime); err != nil {
		t.Fatalf("pull_request_cache with NULL worktree_id failed: %v", err)
	}
	// Cross-project worktree_id on pull_request_cache must fail.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO pull_request_cache (id, project_id, worktree_id, provider, external_id, url, title, head_branch, base_branch, state, ci_status, has_merge_conflicts, unresolved_review_count, redaction_policy_version, version, synced_at)
		 VALUES ('pr-cross-wt', 'proj-b', 'wt-a', 'github', '2', 'https://github.com/o/r/pull/2', 'PR', 'feat', 'main', 'open', 'passing', 0, 0, '2', 1, ?)`, memoryTime); err == nil {
		t.Fatal("cross-project worktree_id on pull_request_cache accepted")
	}
}

func TestNoteNullContentAndHashAndCyrillicByteBounds(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	emptyHash := projectstate.ContentHash("")

	// NULL content (empty draft) is accepted; empty string "" is rejected.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO project_notes (id, project_id, slug, title, content, content_hash, search_text, search_normalization_version, pinned, author_actor, author_id, updated_by_actor, updated_by_id, redaction_policy_version, version, created_at, updated_at)
		 VALUES ('n-null', 'p', 'draft', 'Draft', NULL, ?, 'draft', 1, 0, 'human', 'martin', 'human', 'martin', '2', 1, ?, ?)`,
		emptyHash, memoryTime, memoryTime); err != nil {
		t.Fatalf("NULL note content rejected: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO project_notes (id, project_id, slug, title, content, content_hash, search_text, search_normalization_version, pinned, author_actor, author_id, updated_by_actor, updated_by_id, redaction_policy_version, version, created_at, updated_at)
		 VALUES ('n-empty', 'p', 'draft-empty', 'Draft', '', ?, 'draft', 1, 0, 'human', 'martin', 'human', 'martin', '2', 1, ?, ?)`,
		emptyHash, memoryTime, memoryTime); err == nil {
		t.Fatal("empty string note content accepted; must be NULL")
	}

	// Uppercase SHA256: prefix or raw 64-byte hash must be rejected.
	for name, badHash := range map[string]string{
		"raw 64 hex":        strings.Repeat("a", 64),
		"uppercase prefix":  "SHA256:" + strings.Repeat("a", 64),
		"short sha256 hash": "sha256:" + strings.Repeat("a", 63),
	} {
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO project_notes (id, project_id, slug, title, content, content_hash, search_text, search_normalization_version, pinned, author_actor, author_id, updated_by_actor, updated_by_id, redaction_policy_version, version, created_at, updated_at)
			 VALUES (?, 'p', ?, 'Draft', NULL, ?, 'draft', 1, 0, 'human', 'martin', 'human', 'martin', '2', 1, ?, ?)`,
			"n-"+name, "slug-"+strings.ReplaceAll(name, " ", "-"), badHash, memoryTime, memoryTime); err == nil {
			t.Fatalf("invalid content_hash %s accepted", name)
		}
	}

	// UTF-8 Cyrillic byte bounds on project_notes.title, content, and search_text.
	for _, size := range []int{schema.MaxTextFieldBytes, schema.MaxTextFieldBytes + 1} {
		title := fill("t", size)
		_, err := store.db.ExecContext(ctx,
			`INSERT INTO project_notes (id, project_id, slug, title, content, content_hash, search_text, search_normalization_version, pinned, author_actor, author_id, updated_by_actor, updated_by_id, redaction_policy_version, version, created_at, updated_at)
			 VALUES (?, 'p', ?, ?, NULL, ?, 'ok', 1, 0, 'human', 'martin', 'human', 'martin', '2', 1, ?, ?)`,
			fill("nt", 8)+strings.Repeat("x", size%7), fill("st", 8)+strings.Repeat("x", size%7), title, emptyHash, memoryTime, memoryTime)
		if (err == nil) != (size == schema.MaxTextFieldBytes) {
			t.Fatalf("note title bytes=%d: err=%v", size, err)
		}
	}
	for _, size := range []int{schema.MaxNoteSearchBytes, schema.MaxNoteSearchBytes + 1} {
		search := fill("s", size)
		_, err := store.db.ExecContext(ctx,
			`INSERT INTO project_notes (id, project_id, slug, title, content, content_hash, search_text, search_normalization_version, pinned, author_actor, author_id, updated_by_actor, updated_by_id, redaction_policy_version, version, created_at, updated_at)
			 VALUES (?, 'p', ?, 'T', NULL, ?, ?, 1, 0, 'human', 'martin', 'human', 'martin', '2', 1, ?, ?)`,
			fill("ns", 8)+strings.Repeat("y", size%7), fill("ss", 8)+strings.Repeat("y", size%7), emptyHash, search, memoryTime, memoryTime)
		if (err == nil) != (size == schema.MaxNoteSearchBytes) {
			t.Fatalf("note search_text bytes=%d: err=%v", size, err)
		}
	}
}
