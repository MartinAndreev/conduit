//go:generate sh -c "cd ../internal/generate && go run . -output ../generated"

// Package schema owns the session database format. Version1Statements are the
// frozen v1 format; Version2Statements are the frozen additive 1 -> 2
// migration; Version3Statements are the frozen additive 2 -> 3 migration (CON-3);
// Version4Statements are the frozen additive 3 -> 4 migration (CON-5);
// Version5Statements are the frozen additive 4 -> 5 migration (CON-6);
// Version6Statements are the frozen additive 5 -> 6 migration (CON-7);
// Version7Statements are the frozen additive 6 -> 7 migration (CON-8);
// Version8Statements are the frozen additive 7 -> 8 migration (CON-16);
// Version9Statements are the frozen additive 8 -> 9 migration (CON-19);
// Version10Statements are the additive 9 -> 10 migration (CON-20).
package schema

import "slices"

const Version = "10"

// Byte bounds of the memory_*, context_* and v3 project-state tables'
// free-text columns, as their CHECKs state. MaxIdentityBytes and
// MaxTextFieldBytes equal memory.MaxIdentityBytes and memory.MaxTextFieldBytes
// (and projectstate's matching bounds), which the write path's rules refuse
// above; tests keep them equal.
const (
	MaxIdentityBytes  = 256
	MaxTimestampBytes = 64
	MaxTextFieldBytes = 4096
	// MaxStoredContentBytes bounds a version's content and its search text
	// each. It equals memory.MaxStoredContentBytes, which the write path's
	// rule refuses above rather than truncating; a test keeps the two equal.
	MaxStoredContentBytes = 128 * 1024
	// MaxNoteSearchBytes bounds project_notes.search_text (normalized title +
	// "\n" + content). Post-normalization Unicode expansion (e.g. İ -> i̇) is
	// checked by projectstate.DecideNoteWrite against this bound.
	MaxNoteSearchBytes = MaxTextFieldBytes + 1 + MaxStoredContentBytes
	// ContentHashBytes is the exact UTF-8 byte length of "sha256:" + 64
	// lowercase hexadecimal digits, matching memory.ContentHash.
	ContentHashBytes = 71
	// MaxManifestPayloadBytes bounds context_manifest_payloads.content. It
	// equals execution.MaxManifestPayloadBytes; a test keeps the two equal.
	MaxManifestPayloadBytes = 1024 * 1024
)

// BindingLockedMessage is the text sessions_binding_locked raises. The
// session repository recognizes the refusal by it.
const BindingLockedMessage = "conduit: session binding locked by an open dispatch intent"
const ApplicationID = "github.com/MartinAndreev/conduit"

// Version1Statements created schema v1. They must never change: the 1 -> 2
// migration and running v1 processes depend on them.
var Version1Statements = []string{
	`CREATE TABLE conduit_metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	`CREATE TABLE sessions (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, run_id TEXT NOT NULL,
		attempt_id TEXT NOT NULL, assignment_id TEXT NOT NULL, revision INTEGER NOT NULL,
		adapter_session_id TEXT NOT NULL, native_binding BLOB, state TEXT NOT NULL,
		version INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE event_journal (
		event_id TEXT PRIMARY KEY, run_id TEXT NOT NULL, sequence INTEGER NOT NULL,
		kind TEXT NOT NULL, payload_version INTEGER NOT NULL, payload BLOB NOT NULL,
		provenance TEXT NOT NULL, causation_id TEXT NOT NULL, observed_at TEXT NOT NULL,
		UNIQUE(run_id, sequence)
	)`,
	`CREATE INDEX event_journal_replay ON event_journal(run_id, sequence)`,
}

// Version2Statements add the project memory and dispatch tables; they do not
// alter any v1 table, so an already running v1 process keeps working on
// sessions and events. The one v2 object on a v1 table is the trigger
// sessions_binding_locked: while a session has an open dispatch intent
// (recorded, dispatching, unknown, diverged) no writer, a v1 process included,
// may change the session's binding (project, run, attempt, assignment,
// revision, adapter session). It refuses such an UPDATE with BindingLockedMessage
// and does not judge any other column. The partial unique index
// dispatch_intents_one_open keeps at most one open intent per session. The
// guarantee holds for processes that open the database in the same access
// mode; the mixed multi-process WAL mode is outside it (spec 012).
//
// Enumerated CHECK lists mirror internal/memory and spec 012; a test keeps them
// in step with the domain owner. Absent optional values are NULL, never ”.
// The memory_records -> current version reference is deferred so a record and
// its first version can be inserted in one transaction. A memory_reviews row
// names who recorded it (actor) and the person or agent (reviewer); only a
// human approves, rejects or dismisses, system and agent reviews are
// opinions. Only an agent opinion carries a suggestion (memory.Suggestions,
// task 5.5), and a human dismissal always carries the dismissed one (Martin,
// 7а, 2026-11-15).
//
// Every free-text memory_* and context_* column has a UTF-8 byte bound, so no
// read loads an unbounded value: identities, hashes and other metadata
// MaxIdentityBytes, timestamps MaxTimestampBytes, source refs and paths,
// review reasons and manifest item reasons MaxTextFieldBytes, content and
// search text MaxStoredContentBytes each. Columns bound by a foreign key to
// such a column need no bound of their own. context_manifest_payloads.content,
// the whole composed context of one dispatch request, is bounded by
// MaxManifestPayloadBytes, the product limit execution.MaxManifestPayloadBytes
// refuses above (spec 012, task 2.1, Martin 2026-11-16). A deletion receipt's
// subject_kind is memory.DeletionSubjectKinds.
//
// v2 is unreleased and was changed in place again for task 2.1 (dispatch
// intent, Martin 2026-11-16): databases created by an earlier v2 draft fail
// validation as incompatible and are not migrated; such a file is deleted by
// hand and created again.
var Version2Statements = []string{
	`CREATE TABLE memory_records (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		category TEXT NOT NULL CHECK (category IN ('decision', 'convention', 'constraint', 'fact', 'gotcha')),
		status TEXT NOT NULL CHECK (status IN ('proposed', 'active', 'needs_verification', 'rejected', 'superseded', 'archived')),
		current_version_id TEXT NOT NULL,
		version INTEGER NOT NULL CHECK (version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (id, project_id),
		FOREIGN KEY (id, current_version_id) REFERENCES memory_record_versions (record_id, id) DEFERRABLE INITIALLY DEFERRED
	)`,
	`CREATE INDEX memory_records_project_status ON memory_records (project_id, status)`,
	`CREATE TABLE memory_record_versions (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		record_id TEXT NOT NULL,
		project_id TEXT NOT NULL,
		content TEXT CHECK (length(CAST(content AS BLOB)) <= 131072),
		content_hash TEXT NOT NULL CHECK (length(CAST(content_hash AS BLOB)) BETWEEN 1 AND 256),
		search_text TEXT CHECK (length(CAST(search_text AS BLOB)) <= 131072),
		search_normalization_version INTEGER NOT NULL CHECK (search_normalization_version >= 1),
		content_deleted_at TEXT CHECK (length(CAST(content_deleted_at AS BLOB)) BETWEEN 1 AND 64),
		author TEXT NOT NULL CHECK (length(CAST(author AS BLOB)) BETWEEN 1 AND 256),
		trust TEXT NOT NULL CHECK (trust IN ('human_approved', 'conduit_observed', 'code_derived', 'agent_claim', 'external_import')),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		visibility TEXT NOT NULL CHECK (visibility IN ('attempt', 'project')),
		origin TEXT NOT NULL CHECK (origin IN ('attempt', 'human')),
		run_id TEXT CHECK (length(CAST(run_id AS BLOB)) BETWEEN 1 AND 256),
		attempt_id TEXT CHECK (length(CAST(attempt_id AS BLOB)) BETWEEN 1 AND 256),
		base_commit TEXT CHECK (length(CAST(base_commit AS BLOB)) BETWEEN 1 AND 256),
		accepted_result_ref TEXT CHECK (length(CAST(accepted_result_ref AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (record_id, id),
		UNIQUE (id, content_hash),
		FOREIGN KEY (record_id, project_id) REFERENCES memory_records (id, project_id),
		CHECK ((content_deleted_at IS NULL AND content IS NOT NULL AND search_text IS NOT NULL)
			OR (content_deleted_at IS NOT NULL AND content IS NULL AND search_text IS NULL)),
		CHECK ((origin = 'human' AND run_id IS NULL AND attempt_id IS NULL)
			OR (origin = 'attempt' AND run_id IS NOT NULL AND attempt_id IS NOT NULL AND base_commit IS NOT NULL)),
		CHECK (origin <> 'attempt' OR visibility <> 'project' OR accepted_result_ref IS NOT NULL)
	)`,
	`CREATE INDEX memory_record_versions_project_scan ON memory_record_versions (project_id, visibility)`,
	`CREATE TABLE memory_sources (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		version_id TEXT NOT NULL REFERENCES memory_record_versions (id),
		kind TEXT NOT NULL CHECK (kind IN ('spec', 'file', 'event', 'assignment')),
		ref TEXT CHECK (length(CAST(ref AS BLOB)) BETWEEN 1 AND 4096),
		path TEXT CHECK (length(CAST(path AS BLOB)) BETWEEN 1 AND 4096),
		blob_hash TEXT CHECK (length(CAST(blob_hash AS BLOB)) BETWEEN 1 AND 256),
		UNIQUE (version_id, path),
		CHECK ((kind = 'file' AND path IS NOT NULL AND blob_hash IS NOT NULL)
			OR (kind <> 'file' AND path IS NULL AND blob_hash IS NULL AND ref IS NOT NULL))
	)`,
	`CREATE TABLE memory_reviews (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		version_id TEXT NOT NULL,
		content_hash TEXT NOT NULL,
		decision TEXT NOT NULL CHECK (decision IN ('approve', 'reject', 'opinion', 'dismiss')),
		actor TEXT NOT NULL CHECK (actor IN ('human', 'system', 'agent')),
		reviewer TEXT NOT NULL CHECK (length(CAST(reviewer AS BLOB)) BETWEEN 1 AND 256),
		reason TEXT CHECK (length(CAST(reason AS BLOB)) BETWEEN 1 AND 4096),
		reviewed_at TEXT NOT NULL CHECK (length(CAST(reviewed_at AS BLOB)) BETWEEN 1 AND 64),
		suggestion TEXT CHECK (suggestion IN ('archive', 'delete')),
		FOREIGN KEY (version_id, content_hash) REFERENCES memory_record_versions (id, content_hash),
		CHECK (actor = 'human' OR decision = 'opinion'),
		CHECK (suggestion IS NULL OR (decision = 'opinion' AND actor = 'agent') OR decision = 'dismiss'),
		CHECK (decision <> 'dismiss' OR (actor = 'human' AND suggestion IS NOT NULL))
	)`,
	`CREATE INDEX memory_reviews_version ON memory_reviews (version_id)`,
	`CREATE TABLE memory_relations (
		project_id TEXT NOT NULL,
		from_record_id TEXT NOT NULL,
		to_record_id TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('supersedes', 'contradicts')),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		PRIMARY KEY (from_record_id, to_record_id, kind),
		CHECK (from_record_id <> to_record_id),
		FOREIGN KEY (from_record_id, project_id) REFERENCES memory_records (id, project_id),
		FOREIGN KEY (to_record_id, project_id) REFERENCES memory_records (id, project_id)
	)`,
	`CREATE INDEX memory_relations_target ON memory_relations (to_record_id, kind)`,
	`CREATE TABLE dispatch_intents (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		kind TEXT NOT NULL CHECK (kind IN ('start_turn', 'steer')),
		session_id TEXT NOT NULL REFERENCES sessions (id),
		session_sequence INTEGER NOT NULL CHECK (typeof(session_sequence) = 'integer' AND session_sequence >= 1),
		adapter_session_id TEXT NOT NULL CHECK (length(CAST(adapter_session_id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		run_id TEXT NOT NULL CHECK (length(CAST(run_id AS BLOB)) BETWEEN 1 AND 256),
		attempt_id TEXT NOT NULL CHECK (length(CAST(attempt_id AS BLOB)) BETWEEN 1 AND 256),
		assignment_id TEXT NOT NULL CHECK (length(CAST(assignment_id AS BLOB)) BETWEEN 1 AND 256),
		expected_revision INTEGER NOT NULL CHECK (typeof(expected_revision) = 'integer' AND expected_revision >= 1),
		target_revision INTEGER NOT NULL CHECK (typeof(target_revision) = 'integer' AND target_revision >= 1),
		expected_turn_id TEXT CHECK (length(CAST(expected_turn_id AS BLOB)) BETWEEN 1 AND 256),
		delivery_mode TEXT CHECK (delivery_mode IN ('active_turn', 'next_boundary')),
		request_hash TEXT NOT NULL CHECK (length(CAST(request_hash AS BLOB)) = 64),
		memory TEXT NOT NULL CHECK (memory IN ('none', 'with_manifest')),
		state TEXT NOT NULL CHECK (state IN ('recorded', 'dispatching', 'accepted', 'rejected', 'unknown', 'diverged', 'invalidated')),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		claimed_at TEXT CHECK (length(CAST(claimed_at AS BLOB)) BETWEEN 1 AND 64),
		settled_at TEXT CHECK (length(CAST(settled_at AS BLOB)) BETWEEN 1 AND 64),
		invalidated_at TEXT CHECK (length(CAST(invalidated_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (session_id, session_sequence),
		CHECK ((kind = 'start_turn' AND target_revision = expected_revision
				AND expected_turn_id IS NULL AND delivery_mode IS NULL)
			OR (kind = 'steer' AND expected_revision <= 9223372036854775806
				AND target_revision = expected_revision + 1
				AND expected_turn_id IS NOT NULL AND delivery_mode IS NOT NULL)),
		CHECK ((state = 'recorded' AND claimed_at IS NULL AND settled_at IS NULL AND invalidated_at IS NULL)
			OR (state = 'dispatching' AND claimed_at IS NOT NULL AND settled_at IS NULL AND invalidated_at IS NULL)
			OR (state IN ('accepted', 'rejected', 'unknown', 'diverged') AND claimed_at IS NOT NULL AND settled_at IS NOT NULL AND invalidated_at IS NULL)
			OR (state = 'invalidated' AND claimed_at IS NULL AND settled_at IS NULL AND invalidated_at IS NOT NULL))
	)`,
	`CREATE INDEX dispatch_intents_session_state ON dispatch_intents (session_id, state)`,
	`CREATE UNIQUE INDEX dispatch_intents_one_open ON dispatch_intents (session_id)
		WHERE state IN ('recorded', 'dispatching', 'unknown', 'diverged')`,
	`CREATE TRIGGER sessions_binding_locked BEFORE UPDATE OF project_id, run_id, attempt_id, assignment_id, revision, adapter_session_id ON sessions
		WHEN (NEW.project_id IS NOT OLD.project_id OR NEW.run_id IS NOT OLD.run_id
				OR NEW.attempt_id IS NOT OLD.attempt_id OR NEW.assignment_id IS NOT OLD.assignment_id
				OR NEW.revision IS NOT OLD.revision OR NEW.adapter_session_id IS NOT OLD.adapter_session_id)
			AND EXISTS (SELECT 1 FROM dispatch_intents
				WHERE session_id = OLD.id AND state IN ('recorded', 'dispatching', 'unknown', 'diverged'))
		BEGIN SELECT RAISE(ABORT, 'conduit: session binding locked by an open dispatch intent'); END`,
	`CREATE TABLE dispatch_outcomes (
		intent_id TEXT NOT NULL PRIMARY KEY REFERENCES dispatch_intents (id),
		outcome TEXT NOT NULL CHECK (outcome IN ('accepted', 'rejected', 'unknown')),
		classification TEXT NOT NULL CHECK (classification IN ('turn_started', 'advanced', 'insufficient_evidence',
			'transport_only', 'rejected_receipt', 'delivery_unknown', 'not_sent', 'possibly_sent',
			'accepted_without_result', 'unclassified_error', 'correlation_mismatch', 'invalid_observation')),
		observation TEXT NOT NULL CHECK (observation IN ('start_result', 'receipt', 'provider_error', 'other_error', 'invalid')),
		invalid_field TEXT CHECK (invalid_field IN ('contradictory', 'turn', 'targeting', 'result_enforcement',
			'disposition', 'receipt_knowledge', 'native_receipt_id', 'operation', 'error_code', 'remote_effect')),
		result_enforcement TEXT CHECK (result_enforcement IN ('native_schema', 'prompt_only', 'none')),
		disposition TEXT CHECK (disposition IN ('transport_accepted', 'queued_by_harness', 'rejected', 'delivery_unknown')),
		receipt_knowledge TEXT CHECK (receipt_knowledge IN ('native_receipt_known', 'no_native_receipt', 'unknown')),
		targeting TEXT CHECK (targeting IN ('native_turn_compare_and_swap', 'native_turn_id', 'session_scope_with_adapter_lease', 'unknown')),
		error_code TEXT CHECK (error_code IN ('capability_unsupported', 'capability_unknown', 'stale_binding',
			'native_target_rejected', 'delivery_rejected', 'delivery_unknown', 'session_lost', 'turn_lost',
			'protocol_violation', 'event_gap', 'backpressure_exceeded', 'auth_failed', 'executable_missing',
			'deadline', 'caller_cancelled')),
		remote_effect TEXT CHECK (remote_effect IN ('not_sent', 'possibly_sent', 'accepted', 'unknown')),
		dispatched_for TEXT CHECK (dispatched_for IN ('absent', 'matches', 'differs')),
		native_receipt_id TEXT CHECK (length(CAST(native_receipt_id AS BLOB)) BETWEEN 1 AND 256),
		adapter_turn_id TEXT CHECK (length(CAST(adapter_turn_id AS BLOB)) BETWEEN 1 AND 256),
		advanced INTEGER NOT NULL CHECK (advanced IN (0, 1)),
		divergence TEXT CHECK (divergence IN ('binding_changed', 'revision_changed', 'session_missing')),
		observed_at TEXT NOT NULL CHECK (length(CAST(observed_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((observation = 'invalid') = (invalid_field IS NOT NULL)),
		CHECK (observation = 'receipt' OR (disposition IS NULL AND receipt_knowledge IS NULL
			AND dispatched_for IS NULL AND native_receipt_id IS NULL)),
		CHECK (observation <> 'receipt' OR (disposition IS NOT NULL AND receipt_knowledge IS NOT NULL
			AND targeting IS NOT NULL AND dispatched_for IS NOT NULL)),
		CHECK (observation IN ('start_result', 'invalid') OR adapter_turn_id IS NULL),
		CHECK (observation IN ('start_result', 'invalid') OR result_enforcement IS NULL),
		CHECK (observation <> 'start_result' OR result_enforcement IS NOT NULL),
		CHECK (observation NOT IN ('receipt', 'start_result') OR targeting IS NOT NULL),
		CHECK (observation IN ('receipt', 'start_result', 'invalid') OR targeting IS NULL),
		CHECK ((observation = 'provider_error') = (error_code IS NOT NULL AND remote_effect IS NOT NULL)),
		CHECK (observation = 'provider_error' OR (error_code IS NULL AND remote_effect IS NULL)),
		CHECK (classification <> 'turn_started' OR (observation = 'start_result' AND adapter_turn_id IS NOT NULL)),
		CHECK (classification <> 'advanced' OR (observation = 'receipt' AND dispatched_for = 'matches')),
		CHECK (advanced = 0 OR (classification = 'advanced' AND divergence IS NULL)),
		CHECK (divergence IS NULL OR (classification = 'advanced' AND advanced = 0)),
		CHECK ((observation = 'invalid') = (classification = 'invalid_observation')),
		CHECK ((outcome = 'accepted' AND classification IN ('turn_started', 'advanced'))
			OR (outcome = 'rejected' AND classification IN ('rejected_receipt', 'not_sent'))
			OR (outcome = 'unknown' AND classification IN ('insufficient_evidence', 'transport_only', 'delivery_unknown',
				'possibly_sent', 'accepted_without_result', 'unclassified_error', 'correlation_mismatch', 'invalid_observation')))
	)`,
	`CREATE TABLE context_manifests (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		run_id TEXT NOT NULL CHECK (length(CAST(run_id AS BLOB)) BETWEEN 1 AND 256),
		attempt_id TEXT NOT NULL CHECK (length(CAST(attempt_id AS BLOB)) BETWEEN 1 AND 256),
		assignment_id TEXT NOT NULL CHECK (length(CAST(assignment_id AS BLOB)) BETWEEN 1 AND 256),
		revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 1),
		intent_id TEXT NOT NULL UNIQUE REFERENCES dispatch_intents (id),
		composition TEXT NOT NULL CHECK (composition IN ('composed', 'empty')),
		payload_hash TEXT NOT NULL CHECK (length(CAST(payload_hash AS BLOB)) = 64),
		manifest_hash TEXT NOT NULL CHECK (length(CAST(manifest_hash AS BLOB)) = 64),
		redaction_policy_version TEXT CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		search_status TEXT NOT NULL CHECK (search_status IN ('ok', 'degraded', 'disabled')),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((composition = 'composed' AND redaction_policy_version IS NOT NULL)
			OR (composition = 'empty' AND redaction_policy_version IS NULL
				AND payload_hash = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'))
	)`,
	`CREATE TABLE context_manifest_items (
		manifest_id TEXT NOT NULL REFERENCES context_manifests (id),
		ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
		source_identity TEXT NOT NULL CHECK (length(CAST(source_identity AS BLOB)) BETWEEN 1 AND 256),
		source_version TEXT NOT NULL CHECK (length(CAST(source_version AS BLOB)) BETWEEN 1 AND 256),
		mode TEXT NOT NULL CHECK (mode IN ('included_text', 'referenced')),
		reason TEXT NOT NULL CHECK (length(CAST(reason AS BLOB)) BETWEEN 1 AND 4096),
		trust TEXT CHECK (trust IN ('human_approved', 'conduit_observed', 'code_derived', 'agent_claim', 'external_import')),
		PRIMARY KEY (manifest_id, ordinal)
	)`,
	`CREATE TABLE context_manifest_payloads (
		manifest_id TEXT NOT NULL PRIMARY KEY REFERENCES context_manifests (id),
		content TEXT CHECK (length(CAST(content AS BLOB)) BETWEEN 1 AND 1048576),
		status TEXT NOT NULL CHECK (status IN ('present', 'removed_before_dispatch', 'removed_delivery_unknown', 'removed_after_delivery')),
		removed_at TEXT CHECK (length(CAST(removed_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((status = 'present' AND content IS NOT NULL AND removed_at IS NULL)
			OR (status <> 'present' AND content IS NULL AND removed_at IS NOT NULL))
	)`,
	`CREATE TABLE context_manifest_exclusions (
		manifest_id TEXT NOT NULL REFERENCES context_manifests (id),
		ordinal INTEGER NOT NULL CHECK (typeof(ordinal) = 'integer' AND ordinal >= 0),
		record_id TEXT CHECK (length(CAST(record_id AS BLOB)) BETWEEN 1 AND 256),
		version_id TEXT CHECK (length(CAST(version_id AS BLOB)) BETWEEN 1 AND 256),
		identity_withheld INTEGER NOT NULL CHECK (identity_withheld IN (0, 1)),
		mandatory INTEGER NOT NULL CHECK (mandatory IN (0, 1)),
		stage TEXT NOT NULL CHECK (stage IN ('gather', 'eligibility', 'conflict', 'content', 'size', 'redaction', 'render', 'admission')),
		kind TEXT NOT NULL CHECK (length(CAST(kind AS BLOB)) BETWEEN 1 AND 256),
		reason TEXT NOT NULL CHECK (length(CAST(reason AS BLOB)) BETWEEN 1 AND 4096),
		PRIMARY KEY (manifest_id, ordinal),
		CHECK ((identity_withheld = 1 AND record_id IS NULL AND version_id IS NULL)
			OR (identity_withheld = 0 AND record_id IS NOT NULL))
	)`,
	`CREATE TABLE context_deletion_receipts (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		subject_kind TEXT NOT NULL CHECK (subject_kind IN ('memory_version', 'manifest_payload')),
		subject_id TEXT NOT NULL CHECK (length(CAST(subject_id AS BLOB)) BETWEEN 1 AND 256),
		content_hash TEXT NOT NULL CHECK (length(CAST(content_hash AS BLOB)) BETWEEN 1 AND 256),
		deleted_at TEXT NOT NULL CHECK (length(CAST(deleted_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX context_deletion_receipts_project ON context_deletion_receipts (project_id, deleted_at)`,
}

// Version3Statements add the extended project state tables (CON-3 / spec 014):
// verification_runs, thread_todos, thread_handovers, project_notes,
// telemetry_events, worktree_cache, pull_request_cache, and
// project_cross_links. They are strictly additive and do not alter any v1 or
// v2 table.
//
// Shared multi-project store & project deletion cascade note:
// This database is a shared multi-project local Turso store keyed by
// project_id across v1, v2, and v3 tables (not one file per project). Future
// project deletion (deferred per spec 006) must execute a transactional
// DELETE WHERE project_id = ? in reverse foreign-key order:
//   1. project_cross_links
//   2. pull_request_cache
//   3. worktree_cache (child rows before parent rows)
//   4. thread_handovers
//   5. thread_todos
//   6. verification_runs
//   7. project_notes
//   8. telemetry_events
//   (plus v2/v1 tables in their reverse foreign-key order).
//
// Absent optional text columns are always NULL, never '' (including an empty
// draft note's content). Enumerated CHECK lists and byte bounds mirror
// internal/projectstate; a test keeps them equal.
var Version3Statements = []string{
	`CREATE TABLE verification_runs (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		worktree_id TEXT CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		commit_sha TEXT CHECK (length(CAST(commit_sha AS BLOB)) BETWEEN 1 AND 256),
		kind TEXT NOT NULL CHECK (kind IN ('build', 'test', 'lint', 'playwright', 'custom')),
		status TEXT NOT NULL CHECK (status IN ('passed', 'failed', 'error', 'skipped')),
		command TEXT NOT NULL CHECK (length(CAST(command AS BLOB)) BETWEEN 1 AND 4096),
		exit_code INTEGER CHECK (exit_code IS NULL OR typeof(exit_code) = 'integer'),
		duration_ms INTEGER NOT NULL CHECK (typeof(duration_ms) = 'integer' AND duration_ms >= 0),
		summary TEXT NOT NULL CHECK (length(CAST(summary AS BLOB)) BETWEEN 1 AND 131072),
		evidence_ref TEXT CHECK (length(CAST(evidence_ref AS BLOB)) BETWEEN 1 AND 4096),
		recorded_by_actor TEXT NOT NULL CHECK (recorded_by_actor IN ('human', 'bot', 'system')),
		recorded_by_id TEXT NOT NULL CHECK (length(CAST(recorded_by_id AS BLOB)) BETWEEN 1 AND 256),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		started_at TEXT NOT NULL CHECK (length(CAST(started_at AS BLOB)) BETWEEN 1 AND 64),
		finished_at TEXT NOT NULL CHECK (length(CAST(finished_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (id, project_id),
		CHECK ((status = 'passed' AND exit_code IS NOT NULL AND exit_code = 0)
			OR (status = 'failed' AND exit_code IS NOT NULL AND exit_code <> 0)
			OR (status = 'skipped' AND exit_code IS NULL)
			OR (status = 'error' AND (exit_code IS NULL OR exit_code <> 0)))
	)`,
	`CREATE INDEX verification_runs_project_thread ON verification_runs (project_id, thread_id, finished_at)`,
	`CREATE INDEX verification_runs_project_worktree ON verification_runs (project_id, worktree_id, commit_sha, finished_at)`,
	`CREATE TABLE thread_todos (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT NOT NULL CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		ordinal INTEGER NOT NULL CHECK (typeof(ordinal) = 'integer' AND ordinal >= 0),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 4096),
		details TEXT CHECK (length(CAST(details AS BLOB)) BETWEEN 1 AND 131072),
		status TEXT NOT NULL CHECK (status IN ('pending', 'in_progress', 'blocked', 'done', 'cancelled')),
		owner_bot_id TEXT CHECK (length(CAST(owner_bot_id AS BLOB)) BETWEEN 1 AND 256),
		blocker_reason TEXT CHECK (length(CAST(blocker_reason AS BLOB)) BETWEEN 1 AND 4096),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		completed_at TEXT CHECK (length(CAST(completed_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((status = 'blocked' AND blocker_reason IS NOT NULL)
			OR (status <> 'blocked' AND blocker_reason IS NULL)),
		CHECK ((status IN ('done', 'cancelled') AND completed_at IS NOT NULL)
			OR (status NOT IN ('done', 'cancelled') AND completed_at IS NULL))
	)`,
	`CREATE INDEX thread_todos_project_thread_ordinal ON thread_todos (project_id, thread_id, ordinal)`,
	`CREATE INDEX thread_todos_project_thread_status ON thread_todos (project_id, thread_id, status)`,
	`CREATE TABLE thread_handovers (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT NOT NULL CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		sequence INTEGER NOT NULL CHECK (typeof(sequence) = 'integer' AND sequence >= 1),
		author_actor TEXT NOT NULL CHECK (author_actor IN ('human', 'bot', 'system')),
		author_id TEXT NOT NULL CHECK (length(CAST(author_id AS BLOB)) BETWEEN 1 AND 256),
		worktree_id TEXT CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		branch_name TEXT CHECK (length(CAST(branch_name AS BLOB)) BETWEEN 1 AND 256),
		commit_sha TEXT CHECK (length(CAST(commit_sha AS BLOB)) BETWEEN 1 AND 256),
		summary TEXT NOT NULL CHECK (length(CAST(summary AS BLOB)) BETWEEN 1 AND 131072),
		current_state TEXT NOT NULL CHECK (length(CAST(current_state AS BLOB)) BETWEEN 1 AND 131072),
		next_step TEXT NOT NULL CHECK (length(CAST(next_step AS BLOB)) BETWEEN 1 AND 4096),
		open_risks TEXT CHECK (length(CAST(open_risks AS BLOB)) BETWEEN 1 AND 131072),
		last_verification_id TEXT CHECK (length(CAST(last_verification_id AS BLOB)) BETWEEN 1 AND 256),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (project_id, thread_id, sequence),
		FOREIGN KEY (last_verification_id, project_id) REFERENCES verification_runs (id, project_id)
	)`,
	`CREATE INDEX thread_handovers_project_thread_created ON thread_handovers (project_id, thread_id, created_at)`,
	`CREATE TABLE project_notes (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		slug TEXT NOT NULL CHECK (length(CAST(slug AS BLOB)) BETWEEN 1 AND 256),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 4096),
		content TEXT CHECK (length(CAST(content AS BLOB)) BETWEEN 1 AND 131072),
		content_hash TEXT NOT NULL CHECK (length(CAST(content_hash AS BLOB)) = 71 AND substr(content_hash, 1, 7) = 'sha256:'),
		search_text TEXT NOT NULL CHECK (length(CAST(search_text AS BLOB)) BETWEEN 1 AND 135169),
		search_normalization_version INTEGER NOT NULL CHECK (typeof(search_normalization_version) = 'integer' AND search_normalization_version >= 1),
		pinned INTEGER NOT NULL CHECK (pinned IN (0, 1)),
		archived_at TEXT CHECK (length(CAST(archived_at AS BLOB)) BETWEEN 1 AND 64),
		author_actor TEXT NOT NULL CHECK (author_actor IN ('human', 'bot', 'system')),
		author_id TEXT NOT NULL CHECK (length(CAST(author_id AS BLOB)) BETWEEN 1 AND 256),
		updated_by_actor TEXT NOT NULL CHECK (updated_by_actor IN ('human', 'bot', 'system')),
		updated_by_id TEXT NOT NULL CHECK (length(CAST(updated_by_id AS BLOB)) BETWEEN 1 AND 256),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (project_id, slug)
	)`,
	`CREATE INDEX project_notes_project_archived_updated ON project_notes (project_id, archived_at, updated_at)`,
	`CREATE INDEX project_notes_project_thread ON project_notes (project_id, thread_id)`,
	`CREATE TABLE telemetry_events (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		run_id TEXT CHECK (length(CAST(run_id AS BLOB)) BETWEEN 1 AND 256),
		session_id TEXT CHECK (length(CAST(session_id AS BLOB)) BETWEEN 1 AND 256),
		bot_id TEXT CHECK (length(CAST(bot_id AS BLOB)) BETWEEN 1 AND 256),
		harness_id TEXT NOT NULL CHECK (length(CAST(harness_id AS BLOB)) BETWEEN 1 AND 256),
		model_id TEXT CHECK (length(CAST(model_id AS BLOB)) BETWEEN 1 AND 256),
		event_kind TEXT NOT NULL CHECK (event_kind IN ('turn', 'tool_call', 'bot_hop', 'schedule_run', 'error')),
		input_tokens INTEGER NOT NULL CHECK (typeof(input_tokens) = 'integer' AND input_tokens >= 0),
		output_tokens INTEGER NOT NULL CHECK (typeof(output_tokens) = 'integer' AND output_tokens >= 0),
		cache_read_tokens INTEGER NOT NULL CHECK (typeof(cache_read_tokens) = 'integer' AND cache_read_tokens >= 0),
		cache_write_tokens INTEGER NOT NULL CHECK (typeof(cache_write_tokens) = 'integer' AND cache_write_tokens >= 0),
		cost_micro_usd INTEGER NOT NULL CHECK (typeof(cost_micro_usd) = 'integer' AND cost_micro_usd >= 0),
		duration_ms INTEGER NOT NULL CHECK (typeof(duration_ms) = 'integer' AND duration_ms >= 0),
		hop_count INTEGER NOT NULL CHECK (typeof(hop_count) = 'integer' AND hop_count >= 0),
		error_code TEXT CHECK (length(CAST(error_code AS BLOB)) BETWEEN 1 AND 256),
		error_summary TEXT CHECK (length(CAST(error_summary AS BLOB)) BETWEEN 1 AND 4096),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		observed_at TEXT NOT NULL CHECK (length(CAST(observed_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK (event_kind <> 'error' OR error_code IS NOT NULL),
		CHECK (error_summary IS NULL OR error_code IS NOT NULL)
	)`,
	`CREATE INDEX telemetry_events_project_observed ON telemetry_events (project_id, observed_at)`,
	`CREATE INDEX telemetry_events_harness_observed ON telemetry_events (harness_id, observed_at)`,
	`CREATE INDEX telemetry_events_project_thread_observed ON telemetry_events (project_id, thread_id, observed_at)`,
	`CREATE TABLE worktree_cache (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		parent_worktree_id TEXT CHECK (length(CAST(parent_worktree_id AS BLOB)) BETWEEN 1 AND 256),
		role TEXT NOT NULL CHECK (role IN ('integration', 'child', 'automation')),
		canonical_path TEXT NOT NULL CHECK (length(CAST(canonical_path AS BLOB)) BETWEEN 1 AND 4096),
		branch_name TEXT NOT NULL CHECK (length(CAST(branch_name AS BLOB)) BETWEEN 1 AND 256),
		base_branch TEXT CHECK (length(CAST(base_branch AS BLOB)) BETWEEN 1 AND 256),
		head_commit_sha TEXT CHECK (length(CAST(head_commit_sha AS BLOB)) BETWEEN 1 AND 256),
		dirty INTEGER NOT NULL CHECK (dirty IN (0, 1)),
		availability TEXT NOT NULL CHECK (availability IN ('available', 'missing', 'conflict', 'removed')),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		synced_at TEXT NOT NULL CHECK (length(CAST(synced_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (id, project_id),
		UNIQUE (project_id, canonical_path),
		CHECK (parent_worktree_id IS NULL OR parent_worktree_id <> id),
		CHECK (role <> 'child' OR parent_worktree_id IS NOT NULL),
		FOREIGN KEY (parent_worktree_id, project_id) REFERENCES worktree_cache (id, project_id)
	)`,
	`CREATE INDEX worktree_cache_project_thread ON worktree_cache (project_id, thread_id)`,
	`CREATE TABLE pull_request_cache (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		worktree_id TEXT CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		provider TEXT NOT NULL CHECK (provider IN ('github', 'gitlab')),
		external_id TEXT NOT NULL CHECK (length(CAST(external_id AS BLOB)) BETWEEN 1 AND 256),
		url TEXT NOT NULL CHECK (length(CAST(url AS BLOB)) BETWEEN 1 AND 4096),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 4096),
		head_branch TEXT NOT NULL CHECK (length(CAST(head_branch AS BLOB)) BETWEEN 1 AND 256),
		base_branch TEXT NOT NULL CHECK (length(CAST(base_branch AS BLOB)) BETWEEN 1 AND 256),
		state TEXT NOT NULL CHECK (state IN ('draft', 'open', 'merged', 'closed')),
		ci_status TEXT NOT NULL CHECK (ci_status IN ('unknown', 'pending', 'passing', 'failing')),
		has_merge_conflicts INTEGER NOT NULL CHECK (has_merge_conflicts IN (0, 1)),
		unresolved_review_count INTEGER NOT NULL CHECK (typeof(unresolved_review_count) = 'integer' AND unresolved_review_count >= 0),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		synced_at TEXT NOT NULL CHECK (length(CAST(synced_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (project_id, provider, external_id),
		FOREIGN KEY (worktree_id, project_id) REFERENCES worktree_cache (id, project_id)
	)`,
	`CREATE INDEX pull_request_cache_project_thread ON pull_request_cache (project_id, thread_id)`,
	`CREATE INDEX pull_request_cache_project_state ON pull_request_cache (project_id, state)`,
	`CREATE TABLE project_cross_links (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		from_kind TEXT NOT NULL CHECK (from_kind IN ('kanban_card', 'thread', 'worktree', 'note', 'pr', 'external_story', 'memory_record', 'verification_run', 'file', 'artifact')),
		from_id TEXT NOT NULL CHECK (length(CAST(from_id AS BLOB)) BETWEEN 1 AND 256),
		to_kind TEXT NOT NULL CHECK (to_kind IN ('kanban_card', 'thread', 'worktree', 'note', 'pr', 'external_story', 'memory_record', 'verification_run', 'file', 'artifact')),
		to_id TEXT NOT NULL CHECK (length(CAST(to_id AS BLOB)) BETWEEN 1 AND 256),
		relation TEXT NOT NULL CHECK (relation IN ('tracks', 'implements', 'documents', 'verifies', 'references', 'derived_from')),
		created_by_actor TEXT NOT NULL CHECK (created_by_actor IN ('human', 'bot', 'system')),
		created_by_id TEXT NOT NULL CHECK (length(CAST(created_by_id AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK (NOT (from_kind = to_kind AND from_id = to_id)),
		UNIQUE (project_id, from_kind, from_id, to_kind, to_id, relation)
	)`,
	`CREATE INDEX project_cross_links_from ON project_cross_links (project_id, from_kind, from_id)`,
	`CREATE INDEX project_cross_links_to ON project_cross_links (project_id, to_kind, to_id)`,
}

// Version4Statements add the local Bot Memory revision history and repository
// .conduit/ trust approval tables (CON-5 / spec 016). They are strictly
// additive and do not alter any v1, v2, or v3 table.
var Version4Statements = []string{
	`CREATE TABLE repo_trust_approvals (
		project_id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		canonical_path TEXT NOT NULL CHECK (length(CAST(canonical_path AS BLOB)) BETWEEN 1 AND 4096),
		manifest_hash TEXT NOT NULL CHECK (length(CAST(manifest_hash AS BLOB)) = 71 AND substr(manifest_hash, 1, 7) = 'sha256:'),
		status TEXT NOT NULL CHECK (status IN ('untrusted', 'trusted', 'revoked')),
		allow_write INTEGER NOT NULL CHECK (allow_write IN (0, 1)),
		allow_shell INTEGER NOT NULL CHECK (allow_shell IN (0, 1)),
		allow_auto_triggers INTEGER NOT NULL CHECK (allow_auto_triggers IN (0, 1)),
		approved_at TEXT CHECK (length(CAST(approved_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((status = 'trusted' AND approved_at IS NOT NULL) OR status <> 'trusted')
	)`,
	`CREATE TABLE bot_memory_revisions (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		bot_id TEXT NOT NULL CHECK (length(CAST(bot_id AS BLOB)) BETWEEN 1 AND 64),
		scope TEXT NOT NULL CHECK (scope IN ('global', 'project')),
		scope_project_key TEXT NOT NULL CHECK (length(CAST(scope_project_key AS BLOB)) <= 256),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		content TEXT NOT NULL CHECK (length(CAST(content AS BLOB)) <= 65536),
		content_hash TEXT NOT NULL CHECK (length(CAST(content_hash AS BLOB)) = 71 AND substr(content_hash, 1, 7) = 'sha256:'),
		actor TEXT NOT NULL CHECK (actor IN ('human', 'bot', 'human_external')),
		summary TEXT CHECK (length(CAST(summary AS BLOB)) BETWEEN 1 AND 4096),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (bot_id, scope, scope_project_key, version),
		CHECK ((scope = 'global' AND project_id IS NULL AND scope_project_key = '')
			OR (scope = 'project' AND project_id IS NOT NULL AND scope_project_key = project_id))
	)`,
	`CREATE INDEX bot_memory_revisions_lookup ON bot_memory_revisions (bot_id, scope, scope_project_key, version)`,
}

// Version5Statements add the multi-agent group chat, 2-mode Private DM
// (Thread Private DM + Global Bot Home Chat), attachment metadata, durable
// compaction checkpoints, and per-thread chat/loop-guard settings tables
// (CON-6 / spec 016). They are strictly additive and do not alter v1-v4 tables.
var Version5Statements = []string{
	`CREATE TABLE chat_conversations (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		mode TEXT NOT NULL CHECK (mode IN ('group', 'thread_dm', 'global_home')),
		scope_project_key TEXT NOT NULL CHECK (length(CAST(scope_project_key AS BLOB)) <= 256),
		scope_thread_key TEXT NOT NULL CHECK (length(CAST(scope_thread_key AS BLOB)) <= 256),
		scope_bot_key TEXT NOT NULL CHECK (length(CAST(scope_bot_key AS BLOB)) <= 64),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		dm_bot_id TEXT CHECK (length(CAST(dm_bot_id AS BLOB)) BETWEEN 1 AND 64),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (mode, scope_project_key, scope_thread_key, scope_bot_key),
		CHECK ((mode = 'group' AND project_id IS NOT NULL AND thread_id IS NOT NULL AND dm_bot_id IS NULL
				AND scope_project_key = project_id AND scope_thread_key = thread_id AND scope_bot_key = '')
			OR (mode = 'thread_dm' AND project_id IS NOT NULL AND thread_id IS NOT NULL AND dm_bot_id IS NOT NULL
				AND scope_project_key = project_id AND scope_thread_key = thread_id AND scope_bot_key = dm_bot_id)
			OR (mode = 'global_home' AND project_id IS NULL AND thread_id IS NULL AND dm_bot_id IS NOT NULL
				AND scope_project_key = '' AND scope_thread_key = '' AND scope_bot_key = dm_bot_id))
	)`,
	`CREATE INDEX chat_conversations_project_thread ON chat_conversations (project_id, thread_id, mode)`,
	`CREATE TABLE chat_messages (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT NOT NULL REFERENCES chat_conversations (id),
		sequence INTEGER NOT NULL CHECK (typeof(sequence) = 'integer' AND sequence >= 1),
		author_kind TEXT NOT NULL CHECK (author_kind IN ('human', 'bot', 'system')),
		author_id TEXT NOT NULL CHECK (length(CAST(author_id AS BLOB)) BETWEEN 1 AND 256),
		content TEXT NOT NULL CHECK (length(CAST(content AS BLOB)) <= 131072),
		mentions_json TEXT CHECK (length(CAST(mentions_json AS BLOB)) <= 16384),
		target_bots_json TEXT CHECK (length(CAST(target_bots_json AS BLOB)) <= 16384),
		slash_command TEXT CHECK (length(CAST(slash_command AS BLOB)) BETWEEN 1 AND 64),
		hop_depth INTEGER NOT NULL CHECK (typeof(hop_depth) = 'integer' AND hop_depth >= 0),
		session_id TEXT CHECK (length(CAST(session_id AS BLOB)) BETWEEN 1 AND 256),
		run_id TEXT CHECK (length(CAST(run_id AS BLOB)) BETWEEN 1 AND 256),
		collapsible_json TEXT CHECK (length(CAST(collapsible_json AS BLOB)) <= 131072),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (conversation_id, sequence)
	)`,
	`CREATE INDEX chat_messages_conv_seq ON chat_messages (conversation_id, sequence)`,
	`CREATE TABLE chat_attachments (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT NOT NULL REFERENCES chat_conversations (id),
		message_id TEXT REFERENCES chat_messages (id),
		file_name TEXT NOT NULL CHECK (length(CAST(file_name AS BLOB)) BETWEEN 1 AND 256),
		media_type TEXT NOT NULL CHECK (length(CAST(media_type AS BLOB)) BETWEEN 1 AND 256),
		kind TEXT NOT NULL CHECK (kind IN ('image', 'text', 'file')),
		size_bytes INTEGER NOT NULL CHECK (typeof(size_bytes) = 'integer' AND size_bytes >= 0),
		content_hash TEXT NOT NULL CHECK (length(CAST(content_hash AS BLOB)) = 71 AND substr(content_hash, 1, 7) = 'sha256:'),
		storage_uri TEXT NOT NULL CHECK (length(CAST(storage_uri AS BLOB)) BETWEEN 1 AND 4096),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX chat_attachments_message ON chat_attachments (message_id)`,
	`CREATE INDEX chat_attachments_conversation ON chat_attachments (conversation_id, created_at)`,
	`CREATE TABLE chat_compactions (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT NOT NULL REFERENCES chat_conversations (id),
		from_sequence INTEGER NOT NULL CHECK (typeof(from_sequence) = 'integer' AND from_sequence >= 1),
		through_sequence INTEGER NOT NULL CHECK (typeof(through_sequence) = 'integer' AND through_sequence >= from_sequence),
		summary TEXT NOT NULL CHECK (length(CAST(summary AS BLOB)) BETWEEN 1 AND 65536),
		strategy TEXT NOT NULL CHECK (strategy IN ('bot_summary', 'extractive')),
		summary_bot_id TEXT CHECK (length(CAST(summary_bot_id AS BLOB)) BETWEEN 1 AND 64),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX chat_compactions_conv_through ON chat_compactions (conversation_id, through_sequence)`,
	`CREATE TABLE chat_thread_settings (
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT NOT NULL CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		default_addressing TEXT NOT NULL CHECK (default_addressing IN ('all', 'explicit_only', 'default_bot')),
		default_bot_id TEXT CHECK (length(CAST(default_bot_id AS BLOB)) BETWEEN 1 AND 64),
		active_bots_json TEXT CHECK (length(CAST(active_bots_json AS BLOB)) <= 16384),
		max_bot_hops INTEGER NOT NULL CHECK (typeof(max_bot_hops) = 'integer' AND max_bot_hops BETWEEN 1 AND 50),
		max_concurrent_bots INTEGER NOT NULL CHECK (typeof(max_concurrent_bots) = 'integer' AND max_concurrent_bots BETWEEN 1 AND 16),
		consecutive_bot_hops INTEGER NOT NULL CHECK (typeof(consecutive_bot_hops) = 'integer' AND consecutive_bot_hops >= 0),
		paused INTEGER NOT NULL CHECK (paused IN (0, 1)),
		pause_reason TEXT CHECK (length(CAST(pause_reason AS BLOB)) BETWEEN 1 AND 4096),
		paused_at TEXT CHECK (length(CAST(paused_at AS BLOB)) BETWEEN 1 AND 64),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		PRIMARY KEY (project_id, thread_id)
	)`,
}

// Version6Statements add the durable 1-click approval cards, notifications
// feed, and @assistant deferred chat tasks tables (CON-7 / spec 015 & 016).
// They are strictly additive and do not alter v1-v5 tables.
var Version6Statements = []string{
	`CREATE TABLE approval_requests (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		lease_id TEXT CHECK (length(CAST(lease_id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT CHECK (length(CAST(conversation_id AS BLOB)) BETWEEN 1 AND 256),
		chat_message_id TEXT CHECK (length(CAST(chat_message_id AS BLOB)) BETWEEN 1 AND 256),
		bot_id TEXT NOT NULL CHECK (length(CAST(bot_id AS BLOB)) BETWEEN 1 AND 256),
		tool_name TEXT NOT NULL CHECK (length(CAST(tool_name AS BLOB)) BETWEEN 1 AND 256 AND tool_name <> 'conduit_pr_merge'),
		canonical_args_json TEXT NOT NULL CHECK (length(CAST(canonical_args_json AS BLOB)) BETWEEN 1 AND 65536),
		binding_hash TEXT NOT NULL CHECK (length(CAST(binding_hash AS BLOB)) = 71 AND substr(binding_hash, 1, 7) = 'sha256:'),
		summary TEXT NOT NULL CHECK (length(CAST(summary AS BLOB)) BETWEEN 1 AND 4096),
		agent_rationale TEXT CHECK (length(CAST(agent_rationale AS BLOB)) BETWEEN 1 AND 4096),
		status TEXT NOT NULL CHECK (status IN ('pending', 'executing', 'executed', 'failed', 'connector_unavailable', 'dismissed', 'expired')),
		decided_by TEXT CHECK (length(CAST(decided_by AS BLOB)) BETWEEN 1 AND 256),
		decided_at TEXT CHECK (length(CAST(decided_at AS BLOB)) BETWEEN 1 AND 64),
		dismiss_reason TEXT CHECK (length(CAST(dismiss_reason AS BLOB)) BETWEEN 1 AND 4096),
		execution_result_json TEXT CHECK (length(CAST(execution_result_json AS BLOB)) BETWEEN 1 AND 65536),
		error_code TEXT CHECK (length(CAST(error_code AS BLOB)) BETWEEN 1 AND 256),
		error_message TEXT CHECK (length(CAST(error_message AS BLOB)) BETWEEN 1 AND 4096),
		idempotency_key TEXT CHECK (length(CAST(idempotency_key AS BLOB)) BETWEEN 1 AND 256),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		expires_at TEXT NOT NULL CHECK (length(CAST(expires_at AS BLOB)) BETWEEN 1 AND 64),
		executed_at TEXT CHECK (length(CAST(executed_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX approval_requests_status_created ON approval_requests (status, created_at)`,
	`CREATE INDEX approval_requests_project_thread ON approval_requests (project_id, thread_id, created_at)`,
	`CREATE TABLE notifications (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT CHECK (length(CAST(conversation_id AS BLOB)) BETWEEN 1 AND 256),
		kind TEXT NOT NULL CHECK (kind IN ('approval_pending', 'approval_resolved', 'deferred_task_triggered', 'deferred_task_failed', 'thread_paused')),
		severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'action_required')),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 512),
		body TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 8192),
		approval_id TEXT REFERENCES approval_requests (id),
		deferred_task_id TEXT CHECK (length(CAST(deferred_task_id AS BLOB)) BETWEEN 1 AND 256),
		read_at TEXT CHECK (length(CAST(read_at AS BLOB)) BETWEEN 1 AND 64),
		dismissed_at TEXT CHECK (length(CAST(dismissed_at AS BLOB)) BETWEEN 1 AND 64),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX notifications_created ON notifications (created_at)`,
	`CREATE INDEX notifications_approval ON notifications (approval_id)`,
	`CREATE TABLE deferred_chat_tasks (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT NOT NULL CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		conversation_id TEXT CHECK (length(CAST(conversation_id AS BLOB)) BETWEEN 1 AND 256),
		requested_by_actor TEXT NOT NULL CHECK (requested_by_actor IN ('human', 'bot')),
		requested_by_id TEXT NOT NULL CHECK (length(CAST(requested_by_id AS BLOB)) BETWEEN 1 AND 256),
		trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('after_bot_turn', 'at_time')),
		trigger_bot_id TEXT CHECK (length(CAST(trigger_bot_id AS BLOB)) BETWEEN 1 AND 64),
		run_at TEXT CHECK (length(CAST(run_at AS BLOB)) BETWEEN 1 AND 64),
		target_bot_id TEXT NOT NULL CHECK (length(CAST(target_bot_id AS BLOB)) BETWEEN 1 AND 64),
		prompt TEXT NOT NULL CHECK (length(CAST(prompt AS BLOB)) BETWEEN 1 AND 16384),
		status TEXT NOT NULL CHECK (status IN ('pending', 'waiting_resume', 'running', 'completed', 'failed', 'cancelled')),
		status_reason TEXT CHECK (length(CAST(status_reason AS BLOB)) BETWEEN 1 AND 4096),
		triggered_at TEXT CHECK (length(CAST(triggered_at AS BLOB)) BETWEEN 1 AND 64),
		completed_at TEXT CHECK (length(CAST(completed_at AS BLOB)) BETWEEN 1 AND 64),
		result_message_id TEXT CHECK (length(CAST(result_message_id AS BLOB)) BETWEEN 1 AND 256),
		redaction_policy_version TEXT NOT NULL CHECK (length(CAST(redaction_policy_version AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((trigger_kind = 'after_bot_turn' AND trigger_bot_id IS NOT NULL AND run_at IS NULL AND trigger_bot_id <> target_bot_id)
			OR (trigger_kind = 'at_time' AND trigger_bot_id IS NULL AND run_at IS NOT NULL))
	)`,
	`CREATE INDEX deferred_chat_tasks_project_thread_status ON deferred_chat_tasks (project_id, thread_id, status)`,
	`CREATE INDEX deferred_chat_tasks_trigger_bot ON deferred_chat_tasks (project_id, thread_id, trigger_bot_id, status)`,
	`CREATE INDEX deferred_chat_tasks_due ON deferred_chat_tasks (trigger_kind, status, run_at)`,
}

// Version7Statements add first-class threads (free and 1:1 task-linked) and
// worktree_metadata (bot ownership and merge-back conflict tracking) for CON-8
// / spec 017. They are strictly additive and do not alter v1-v6 tables.
var Version7Statements = []string{
	`CREATE TABLE threads (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		kind TEXT NOT NULL CHECK (kind IN ('free', 'task')),
		status TEXT NOT NULL CHECK (status IN ('active', 'archived')),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 512),
		slug TEXT NOT NULL CHECK (length(CAST(slug AS BLOB)) BETWEEN 1 AND 128),
		integration_worktree_id TEXT CHECK (length(CAST(integration_worktree_id AS BLOB)) BETWEEN 1 AND 256),
		base_branch TEXT CHECK (length(CAST(base_branch AS BLOB)) BETWEEN 1 AND 256),
		linked_task_kind TEXT CHECK (linked_task_kind IN ('kanban_card', 'external_story')),
		linked_task_id TEXT CHECK (length(CAST(linked_task_id AS BLOB)) BETWEEN 1 AND 256),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		promoted_at TEXT CHECK (length(CAST(promoted_at AS BLOB)) BETWEEN 1 AND 64),
		archived_at TEXT CHECK (length(CAST(archived_at AS BLOB)) BETWEEN 1 AND 64),
		UNIQUE (project_id, slug),
		CHECK ((linked_task_kind IS NULL AND linked_task_id IS NULL) OR (linked_task_kind IS NOT NULL AND linked_task_id IS NOT NULL)),
		CHECK ((status = 'archived' AND archived_at IS NOT NULL) OR (status <> 'archived' AND archived_at IS NULL))
	)`,
	`CREATE INDEX threads_project_status_updated ON threads (project_id, status, updated_at)`,
	`CREATE UNIQUE INDEX threads_one_per_task ON threads (project_id, linked_task_kind, linked_task_id) WHERE linked_task_kind IS NOT NULL AND linked_task_id IS NOT NULL`,
	`CREATE TABLE worktree_metadata (
		worktree_id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		owner_bot_id TEXT CHECK (length(CAST(owner_bot_id AS BLOB)) BETWEEN 1 AND 256),
		conflict_files_json TEXT CHECK (length(CAST(conflict_files_json AS BLOB)) <= 16384),
		conflict_message TEXT CHECK (length(CAST(conflict_message AS BLOB)) BETWEEN 1 AND 4096),
		merged_into_sha TEXT CHECK (length(CAST(merged_into_sha AS BLOB)) BETWEEN 1 AND 256),
		merged_at TEXT CHECK (length(CAST(merged_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX worktree_metadata_project ON worktree_metadata (project_id, updated_at)`,
}

// Version8Statements add durable built-in local Kanban cards for CON-16 / spec
// 020. They are strictly additive and do not alter v1-v7 tables.
var Version8Statements = []string{
	`CREATE TABLE kanban_cards (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT NOT NULL CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		card_key TEXT NOT NULL CHECK (length(CAST(card_key AS BLOB)) BETWEEN 1 AND 64),
		title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 512),
		description TEXT CHECK (length(CAST(description AS BLOB)) <= 16384),
		status TEXT NOT NULL CHECK (status IN ('backlog', 'in_progress', 'in_review', 'done')),
		priority INTEGER NOT NULL CHECK (typeof(priority) = 'integer' AND priority BETWEEN 1 AND 4),
		position INTEGER NOT NULL CHECK (typeof(position) = 'integer' AND position >= 0),
		labels_json TEXT CHECK (length(CAST(labels_json AS BLOB)) <= 4096),
		assignee TEXT CHECK (length(CAST(assignee AS BLOB)) BETWEEN 1 AND 256),
		linked_thread_id TEXT CHECK (length(CAST(linked_thread_id AS BLOB)) BETWEEN 1 AND 256),
		external_provider TEXT CHECK (length(CAST(external_provider AS BLOB)) BETWEEN 1 AND 64),
		external_id TEXT CHECK (length(CAST(external_id AS BLOB)) BETWEEN 1 AND 256),
		external_url TEXT CHECK (length(CAST(external_url AS BLOB)) BETWEEN 1 AND 2048),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((external_provider IS NULL AND external_id IS NULL) OR (external_provider IS NOT NULL AND external_id IS NOT NULL))
	)`,
	`CREATE INDEX kanban_cards_project_status_pos ON kanban_cards (project_id, status, position, updated_at)`,
	`CREATE UNIQUE INDEX kanban_cards_project_external ON kanban_cards (project_id, external_provider, external_id) WHERE external_provider IS NOT NULL AND external_id IS NOT NULL`,
}

// Version9Statements add durable global & project scheduled tasks and run
// history with token/cost accounting for CON-19 / spec 021. They are strictly
// additive and do not alter v1-v8 tables.
var Version9Statements = []string{
	`CREATE TABLE scheduled_tasks (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		scope TEXT NOT NULL CHECK (scope IN ('global', 'project')),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		name TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 256),
		prompt TEXT NOT NULL CHECK (length(CAST(prompt AS BLOB)) BETWEEN 1 AND 16384),
		target_bot_id TEXT NOT NULL CHECK (length(CAST(target_bot_id AS BLOB)) BETWEEN 1 AND 64),
		target_thread_id TEXT CHECK (length(CAST(target_thread_id AS BLOB)) BETWEEN 1 AND 256),
		harness_id TEXT CHECK (length(CAST(harness_id AS BLOB)) BETWEEN 1 AND 64),
		execution_mode TEXT NOT NULL CHECK (execution_mode IN ('read_only', 'action_worktree')),
		schedule_spec_json TEXT NOT NULL CHECK (length(CAST(schedule_spec_json AS BLOB)) BETWEEN 2 AND 4096),
		wake_policy TEXT NOT NULL CHECK (wake_policy IN ('skip', 'run_on_wake')),
		wake_grace_seconds INTEGER NOT NULL CHECK (typeof(wake_grace_seconds) = 'integer' AND wake_grace_seconds >= 0),
		enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
		next_run_at TEXT CHECK (length(CAST(next_run_at AS BLOB)) BETWEEN 1 AND 64),
		last_run_at TEXT CHECK (length(CAST(last_run_at AS BLOB)) BETWEEN 1 AND 64),
		last_run_status TEXT CHECK (last_run_status IN ('running', 'completed', 'failed', 'skipped')),
		version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 1),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK ((scope = 'global' AND project_id IS NULL) OR (scope = 'project' AND project_id IS NOT NULL)),
		CHECK (NOT (execution_mode = 'action_worktree' AND scope <> 'project'))
	)`,
	`CREATE INDEX scheduled_tasks_scope_project ON scheduled_tasks (scope, project_id, updated_at)`,
	`CREATE INDEX scheduled_tasks_enabled_next ON scheduled_tasks (enabled, next_run_at)`,
	`CREATE TABLE schedule_runs (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		schedule_id TEXT NOT NULL CHECK (length(CAST(schedule_id AS BLOB)) BETWEEN 1 AND 256),
		schedule_name TEXT NOT NULL CHECK (length(CAST(schedule_name AS BLOB)) BETWEEN 1 AND 256),
		scope TEXT NOT NULL CHECK (scope IN ('global', 'project')),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		target_bot_id TEXT NOT NULL CHECK (length(CAST(target_bot_id AS BLOB)) BETWEEN 1 AND 64),
		trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('scheduled', 'wake_catchup', 'manual')),
		execution_mode TEXT NOT NULL CHECK (execution_mode IN ('read_only', 'action_worktree')),
		status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'skipped')),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		worktree_id TEXT CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		draft_pr_url TEXT CHECK (length(CAST(draft_pr_url AS BLOB)) BETWEEN 1 AND 2048),
		summary TEXT CHECK (length(CAST(summary AS BLOB)) <= 8192),
		error_reason TEXT CHECK (length(CAST(error_reason AS BLOB)) <= 4096),
		input_tokens INTEGER NOT NULL CHECK (typeof(input_tokens) = 'integer' AND input_tokens >= 0),
		output_tokens INTEGER NOT NULL CHECK (typeof(output_tokens) = 'integer' AND output_tokens >= 0),
		cost_micro_usd INTEGER NOT NULL CHECK (typeof(cost_micro_usd) = 'integer' AND cost_micro_usd >= 0),
		scheduled_for TEXT CHECK (length(CAST(scheduled_for AS BLOB)) BETWEEN 1 AND 64),
		started_at TEXT NOT NULL CHECK (length(CAST(started_at AS BLOB)) BETWEEN 1 AND 64),
		finished_at TEXT CHECK (length(CAST(finished_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX schedule_runs_schedule_started ON schedule_runs (schedule_id, started_at)`,
	`CREATE INDEX schedule_runs_project_started ON schedule_runs (project_id, started_at)`,
}

// Version10Statements add durable event-driven automation rules and execution
// audit logs with loop-guard telemetry for CON-20 / spec 021. They are strictly
// additive and do not alter v1-v9 tables.
var Version10Statements = []string{
	`CREATE TABLE automation_rules (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		name TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 256),
		description TEXT CHECK (length(CAST(description AS BLOB)) <= 4096),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('on_task_completed', 'on_ci_failed', 'on_pr_comment', 'on_board_column_changed')),
		filter_json TEXT NOT NULL CHECK (length(CAST(filter_json AS BLOB)) BETWEEN 2 AND 4096),
		target_bot_id TEXT CHECK (length(CAST(target_bot_id AS BLOB)) BETWEEN 1 AND 64),
		action_kind TEXT NOT NULL CHECK (action_kind IN ('run_bot_turn', 'notify_thread')),
		prompt_template TEXT CHECK (length(CAST(prompt_template AS BLOB)) <= 16384),
		execution_mode TEXT NOT NULL CHECK (execution_mode IN ('read_only', 'action_worktree')),
		enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
		trusted INTEGER NOT NULL CHECK (trusted IN (0, 1)),
		source TEXT NOT NULL CHECK (source IN ('user', 'repo')),
		cooldown_seconds INTEGER NOT NULL CHECK (typeof(cooldown_seconds) = 'integer' AND cooldown_seconds >= 0),
		max_triggers_per_hour INTEGER NOT NULL CHECK (typeof(max_triggers_per_hour) = 'integer' AND max_triggers_per_hour >= 1),
		max_chain_depth INTEGER NOT NULL CHECK (typeof(max_chain_depth) = 'integer' AND max_chain_depth >= 1),
		last_triggered_at TEXT CHECK (length(CAST(last_triggered_at AS BLOB)) BETWEEN 1 AND 64),
		created_at TEXT NOT NULL CHECK (length(CAST(created_at AS BLOB)) BETWEEN 1 AND 64),
		updated_at TEXT NOT NULL CHECK (length(CAST(updated_at AS BLOB)) BETWEEN 1 AND 64),
		CHECK (NOT (source = 'repo' AND trusted = 0 AND enabled = 1))
	)`,
	`CREATE INDEX automation_rules_project_trigger ON automation_rules (project_id, trigger_kind, enabled)`,
	`CREATE TABLE automation_executions (
		id TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(id AS BLOB)) BETWEEN 1 AND 256),
		rule_id TEXT NOT NULL CHECK (length(CAST(rule_id AS BLOB)) BETWEEN 1 AND 256),
		project_id TEXT CHECK (length(CAST(project_id AS BLOB)) BETWEEN 1 AND 256),
		trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('on_task_completed', 'on_ci_failed', 'on_pr_comment', 'on_board_column_changed')),
		entity_key TEXT NOT NULL CHECK (length(CAST(entity_key AS BLOB)) BETWEEN 1 AND 512),
		chain_depth INTEGER NOT NULL CHECK (typeof(chain_depth) = 'integer' AND chain_depth >= 0),
		status TEXT NOT NULL CHECK (status IN ('executed', 'skipped_paused', 'skipped_untrusted', 'skipped_cooldown', 'skipped_loop_guard', 'failed')),
		reason TEXT CHECK (length(CAST(reason AS BLOB)) <= 4096),
		summary TEXT CHECK (length(CAST(summary AS BLOB)) <= 8192),
		worktree_id TEXT CHECK (length(CAST(worktree_id AS BLOB)) BETWEEN 1 AND 256),
		thread_id TEXT CHECK (length(CAST(thread_id AS BLOB)) BETWEEN 1 AND 256),
		started_at TEXT NOT NULL CHECK (length(CAST(started_at AS BLOB)) BETWEEN 1 AND 64),
		finished_at TEXT CHECK (length(CAST(finished_at AS BLOB)) BETWEEN 1 AND 64)
	)`,
	`CREATE INDEX automation_executions_rule_entity_started ON automation_executions (rule_id, entity_key, started_at)`,
	`CREATE INDEX automation_executions_started ON automation_executions (started_at)`,
}

// Statements is the complete current schema, used for fresh databases and code
// generation. Migrated v1-v9 databases execute the corresponding additive
// slices in order.
var Statements = slices.Concat(Version1Statements, Version2Statements, Version3Statements, Version4Statements, Version5Statements, Version6Statements, Version7Statements, Version8Statements, Version9Statements, Version10Statements)
