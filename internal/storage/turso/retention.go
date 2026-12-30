package turso

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// RetentionPolicy defines how long transient operational data is kept in
// conduit.db. Any *Days field set to 0 disables automatic pruning for that
// category ("keep forever"). Durable user data (Project/Bot Memory, chat text,
// threads, notes, handovers, TODOs, kanban cards, automations, schedules) is
// never deleted by retention purge.
type RetentionPolicy struct {
	Enabled            bool `json:"enabled"`
	EventJournalDays   int  `json:"event_journal_days"`
	SessionsDays       int  `json:"sessions_days"`
	NotificationsDays  int  `json:"notifications_days"`
	TelemetryDays      int  `json:"telemetry_days"`
	ActivityTracesDays int  `json:"activity_traces_days"`
	VacuumAfterPurge   bool `json:"vacuum_after_purge"`
}

// DefaultRetentionPolicy returns the recommended out-of-the-box retention
// defaults.
func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{
		Enabled:            true,
		EventJournalDays:   14,
		SessionsDays:       30,
		NotificationsDays:  30,
		TelemetryDays:      60,
		ActivityTracesDays: 30,
		VacuumAfterPurge:   true,
	}
}

// Normalize clamps out-of-range values to safe bounds (0..3650 days).
func (p RetentionPolicy) Normalize() RetentionPolicy {
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 3650 {
			return 3650
		}
		return v
	}
	p.EventJournalDays = clamp(p.EventJournalDays)
	p.SessionsDays = clamp(p.SessionsDays)
	p.NotificationsDays = clamp(p.NotificationsDays)
	p.TelemetryDays = clamp(p.TelemetryDays)
	p.ActivityTracesDays = clamp(p.ActivityTracesDays)
	return p
}

// TableStorageStat describes row count and disk/payload size for one SQLite
// table in conduit.db.
type TableStorageStat struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Category  string `json:"category"`
	RowCount  int64  `json:"row_count"`
	SizeBytes int64  `json:"size_bytes"`
	Purgeable bool   `json:"purgeable"`
}

// StorageStats summarizes conduit.db disk usage and per-table breakdown.
type StorageStats struct {
	DBPath              string             `json:"db_path"`
	DBFileBytes         int64              `json:"db_file_bytes"`
	WALFileBytes        int64              `json:"wal_file_bytes"`
	TotalBytes          int64              `json:"total_bytes"`
	FreelistBytes       int64              `json:"freelist_bytes"`
	ActivityTracesBytes int64              `json:"activity_traces_bytes"`
	ActivityTracesRows  int64              `json:"activity_traces_rows"`
	SizeMethod          string             `json:"size_method"`
	Tables              []TableStorageStat `json:"tables"`
	MeasuredAt          time.Time          `json:"measured_at"`
}

// PurgeResult summarizes one retention purge execution.
type PurgeResult struct {
	RanAt                   time.Time `json:"ran_at"`
	DurationMS              int64     `json:"duration_ms"`
	EventJournalDeleted     int64     `json:"event_journal_deleted"`
	SessionsDeleted         int64     `json:"sessions_deleted"`
	DispatchIntentsDeleted  int64     `json:"dispatch_intents_deleted"`
	ContextManifestsDeleted int64     `json:"context_manifests_deleted"`
	NotificationsDeleted    int64     `json:"notifications_deleted"`
	ApprovalsDeleted        int64     `json:"approvals_deleted"`
	TelemetryDeleted        int64     `json:"telemetry_deleted"`
	VerificationsDeleted    int64     `json:"verifications_deleted"`
	ActivityTracesCleared   int64     `json:"activity_traces_cleared"`
	TotalAffected           int64     `json:"total_affected"`
	VacuumRan               bool      `json:"vacuum_ran"`
	BytesBefore             int64     `json:"bytes_before"`
	BytesAfter              int64     `json:"bytes_after"`
	BytesReclaimed          int64     `json:"bytes_reclaimed"`
}

type tableMeta struct {
	label     string
	category  string
	purgeable bool
}

var knownTableMeta = map[string]tableMeta{
	"event_journal":               {label: "Agent Event Journal", category: "event_journal", purgeable: true},
	"sessions":                    {label: "Harness Sessions", category: "sessions", purgeable: true},
	"dispatch_intents":            {label: "Dispatch Intents", category: "sessions", purgeable: true},
	"dispatch_outcomes":           {label: "Dispatch Outcomes", category: "sessions", purgeable: true},
	"context_manifests":           {label: "Context Manifests", category: "sessions", purgeable: true},
	"context_manifest_items":      {label: "Context Manifest Items", category: "sessions", purgeable: true},
	"context_manifest_payloads":   {label: "Context Manifest Payloads", category: "sessions", purgeable: true},
	"context_manifest_exclusions": {label: "Context Manifest Exclusions", category: "sessions", purgeable: true},
	"notifications":               {label: "Notifications Inbox", category: "notifications", purgeable: true},
	"approval_requests":           {label: "Approval Cards", category: "notifications", purgeable: true},
	"telemetry_events":            {label: "Telemetry Events", category: "telemetry", purgeable: true},
	"verification_runs":           {label: "Verification Runs", category: "telemetry", purgeable: true},
	"chat_messages":               {label: "Chat Messages & Traces", category: "activity_traces", purgeable: true},
	"chat_conversations":          {label: "Chat Conversations", category: "protected", purgeable: false},
	"chat_attachments":            {label: "Chat Attachments", category: "protected", purgeable: false},
	"chat_compactions":            {label: "Context Compactions", category: "protected", purgeable: false},
	"chat_thread_settings":        {label: "Thread Settings", category: "protected", purgeable: false},
	"threads":                     {label: "Threads", category: "protected", purgeable: false},
	"memory_records":              {label: "Project Memory Records", category: "protected", purgeable: false},
	"memory_record_versions":      {label: "Project Memory Versions", category: "protected", purgeable: false},
	"memory_sources":              {label: "Project Memory Sources", category: "protected", purgeable: false},
	"memory_reviews":              {label: "Project Memory Reviews", category: "protected", purgeable: false},
	"memory_relations":            {label: "Project Memory Relations", category: "protected", purgeable: false},
	"bot_memory_revisions":        {label: "Bot Memory History", category: "protected", purgeable: false},
	"project_notes":               {label: "Project Notes", category: "protected", purgeable: false},
	"thread_handovers":            {label: "Thread Handovers", category: "protected", purgeable: false},
	"thread_todos":                {label: "Thread TODOs", category: "protected", purgeable: false},
	"kanban_cards":                {label: "Kanban Cards", category: "protected", purgeable: false},
	"automation_rules":            {label: "Automation Rules", category: "protected", purgeable: false},
	"automation_executions":       {label: "Automation History", category: "other", purgeable: false},
	"scheduled_tasks":             {label: "Scheduled Tasks", category: "protected", purgeable: false},
	"schedule_runs":               {label: "Schedule Runs", category: "other", purgeable: false},
	"worktree_cache":              {label: "Worktree Cache", category: "other", purgeable: false},
	"worktree_metadata":           {label: "Worktree Metadata", category: "other", purgeable: false},
	"pull_request_cache":          {label: "Pull Request Cache", category: "other", purgeable: false},
	"project_cross_links":         {label: "Cross Links", category: "protected", purgeable: false},
	"repo_trust_approvals":        {label: "Repo Trust Approvals", category: "protected", purgeable: false},
	"deferred_chat_tasks":         {label: "Deferred Chat Tasks", category: "other", purgeable: false},
	"context_deletion_receipts":   {label: "Deletion Receipts", category: "protected", purgeable: false},
	"conduit_metadata":            {label: "Database Metadata", category: "protected", purgeable: false},
}

// InspectStorageStats measures on-disk DB/WAL size, reclaimable freelist bytes,
// activity trace footprint, and per-table row counts and byte sizes.
func (s *Store) InspectStorageStats(ctx context.Context) (StorageStats, error) {
	stats := StorageStats{
		DBPath:     s.path,
		MeasuredAt: time.Now().UTC(),
	}
	stats.DBFileBytes, stats.WALFileBytes = s.measureDiskBytes()
	stats.TotalBytes = stats.DBFileBytes + stats.WALFileBytes

	// Measure page size & freelist if supported by the engine.
	var pageSize, freelistCount int64
	_ = s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize)
	_ = s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelistCount)
	if pageSize > 0 && freelistCount > 0 {
		stats.FreelistBytes = pageSize * freelistCount
	}

	// Measure chat_messages.collapsible_json (activity traces) separately.
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(LENGTH(CAST(collapsible_json AS BLOB))), 0) FROM chat_messages WHERE collapsible_json IS NOT NULL AND collapsible_json <> ''`,
	).Scan(&stats.ActivityTracesRows, &stats.ActivityTracesBytes)

	// Enumerate all user tables.
	tableNames, err := s.listUserTables(ctx)
	if err != nil {
		return stats, err
	}

	// Try exact page-level sizes via SQLite's dbstat virtual table first.
	dbstatSizes, dbstatOK := s.queryDBStatTableSizes(ctx)
	if dbstatOK {
		stats.SizeMethod = "dbstat"
	} else {
		stats.SizeMethod = "estimated"
	}

	tables := make([]TableStorageStat, 0, len(tableNames))
	for _, name := range tableNames {
		var rowCount int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+quoteIdent(name)).Scan(&rowCount); err != nil {
			continue
		}
		var sizeBytes int64
		if dbstatOK {
			sizeBytes = dbstatSizes[name]
		} else if rowCount > 0 {
			sizeBytes = s.estimateTablePayloadBytes(ctx, name)
		}
		meta, ok := knownTableMeta[name]
		if !ok {
			meta = tableMeta{label: name, category: "other", purgeable: false}
		}
		tables = append(tables, TableStorageStat{
			Name:      name,
			Label:     meta.label,
			Category:  meta.category,
			RowCount:  rowCount,
			SizeBytes: sizeBytes,
			Purgeable: meta.purgeable,
		})
	}

	slices.SortFunc(tables, func(a, b TableStorageStat) int {
		if a.SizeBytes != b.SizeBytes {
			if a.SizeBytes > b.SizeBytes {
				return -1
			}
			return 1
		}
		if a.RowCount != b.RowCount {
			if a.RowCount > b.RowCount {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	stats.Tables = tables
	return stats, nil
}

// RunRetentionPurge deletes expired transient records according to policy while
// respecting all foreign-key constraints and never touching durable user data
// (Project/Bot Memory, chat message text, threads, notes, handovers, TODOs,
// kanban cards, automations, or schedules).
func (s *Store) RunRetentionPurge(ctx context.Context, policy RetentionPolicy, now time.Time) (PurgeResult, error) {
	policy = policy.Normalize()
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	started := time.Now()
	dbBefore, walBefore := s.measureDiskBytes()
	res := PurgeResult{
		RanAt:       now,
		BytesBefore: dbBefore + walBefore,
	}

	// 1. event_journal (largest table: agent stream / tool / command journal)
	if policy.EventJournalDays > 0 {
		cutoff := now.AddDate(0, 0, -policy.EventJournalDays).Format(time.RFC3339Nano)
		n, err := s.execDeleteCount(ctx, "purge event_journal", `DELETE FROM event_journal WHERE observed_at < ?`, cutoff)
		if err != nil {
			return res, err
		}
		res.EventJournalDeleted = n
	}

	// 2. notifications (read/dismissed) & resolved/expired approval_requests
	if policy.NotificationsDays > 0 {
		cutoff := now.AddDate(0, 0, -policy.NotificationsDays).Format(time.RFC3339Nano)
		nNotif, err := s.execDeleteCount(ctx, "purge notifications",
			`DELETE FROM notifications WHERE (read_at IS NOT NULL OR dismissed_at IS NOT NULL) AND created_at < ?`, cutoff)
		if err != nil {
			return res, err
		}
		res.NotificationsDeleted = nNotif

		nAppr, err := s.execDeleteCount(ctx, "purge approval_requests",
			`DELETE FROM approval_requests WHERE status NOT IN ('pending', 'executing') AND created_at < ? AND NOT EXISTS (SELECT 1 FROM notifications WHERE notifications.approval_id = approval_requests.id)`,
			cutoff)
		if err != nil {
			return res, err
		}
		res.ApprovalsDeleted = nAppr
	}

	// 3. telemetry_events & verification_runs
	if policy.TelemetryDays > 0 {
		cutoffTime := now.AddDate(0, 0, -policy.TelemetryDays)
		nTel, err := s.Telemetry().PruneBefore(ctx, "", cutoffTime)
		if err != nil {
			return res, err
		}
		res.TelemetryDeleted = nTel

		nVer, err := s.Verifications().PruneBefore(ctx, "", cutoffTime)
		if err != nil {
			return res, err
		}
		res.VerificationsDeleted = nVer
	}

	// 4. chat_messages.collapsible_json (bulky activity traces only; content stays 100% intact)
	if policy.ActivityTracesDays > 0 {
		cutoff := now.AddDate(0, 0, -policy.ActivityTracesDays).Format(time.RFC3339Nano)
		nTrace, err := s.execDeleteCount(ctx, "clear old activity traces",
			`UPDATE chat_messages SET collapsible_json = NULL WHERE collapsible_json IS NOT NULL AND created_at < ?`, cutoff)
		if err != nil {
			return res, err
		}
		res.ActivityTracesCleared = nTrace
	}

	// 5. Closed sessions + their settled dispatch_intents / dispatch_outcomes / context_manifests
	if policy.SessionsDays > 0 {
		cutoff := now.AddDate(0, 0, -policy.SessionsDays).Format(time.RFC3339Nano)
		err := withImmediateWrite(ctx, s.db, "purge closed sessions", func(conn *sql.Conn) error {
			// Identify closed sessions older than cutoff with NO open dispatch intents.
			eligibleSessionSubquery := `SELECT id FROM sessions WHERE state = 'closed' AND updated_at < ? AND NOT EXISTS (SELECT 1 FROM dispatch_intents di WHERE di.session_id = sessions.id AND di.state IN ('recorded', 'dispatching', 'unknown', 'diverged'))`
			eligibleIntentSubquery := `SELECT id FROM dispatch_intents WHERE session_id IN (` + eligibleSessionSubquery + `)`
			eligibleManifestSubquery := `SELECT id FROM context_manifests WHERE intent_id IN (` + eligibleIntentSubquery + `)`

			if _, err := conn.ExecContext(ctx, `DELETE FROM context_manifest_items WHERE manifest_id IN (`+eligibleManifestSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete context_manifest_items: %w", err)
			}
			if _, err := conn.ExecContext(ctx, `DELETE FROM context_manifest_payloads WHERE manifest_id IN (`+eligibleManifestSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete context_manifest_payloads: %w", err)
			}
			if _, err := conn.ExecContext(ctx, `DELETE FROM context_manifest_exclusions WHERE manifest_id IN (`+eligibleManifestSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete context_manifest_exclusions: %w", err)
			}
			if r, err := conn.ExecContext(ctx, `DELETE FROM context_manifests WHERE intent_id IN (`+eligibleIntentSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete context_manifests: %w", err)
			} else if n, _ := r.RowsAffected(); n > 0 {
				res.ContextManifestsDeleted = n
			}
			if _, err := conn.ExecContext(ctx, `DELETE FROM dispatch_outcomes WHERE intent_id IN (`+eligibleIntentSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete dispatch_outcomes: %w", err)
			}
			if r, err := conn.ExecContext(ctx, `DELETE FROM dispatch_intents WHERE session_id IN (`+eligibleSessionSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete dispatch_intents: %w", err)
			} else if n, _ := r.RowsAffected(); n > 0 {
				res.DispatchIntentsDeleted = n
			}
			if r, err := conn.ExecContext(ctx, `DELETE FROM sessions WHERE id IN (`+eligibleSessionSubquery+`)`, cutoff); err != nil {
				return fmt.Errorf("delete sessions: %w", err)
			} else if n, _ := r.RowsAffected(); n > 0 {
				res.SessionsDeleted = n
			}
			return nil
		})
		if err != nil {
			return res, err
		}
	}

	res.TotalAffected = res.EventJournalDeleted +
		res.SessionsDeleted +
		res.DispatchIntentsDeleted +
		res.ContextManifestsDeleted +
		res.NotificationsDeleted +
		res.ApprovalsDeleted +
		res.TelemetryDeleted +
		res.VerificationsDeleted +
		res.ActivityTracesCleared

	// Checkpoint WAL and compact free pages when requested so OS disk usage drops.
	if policy.VacuumAfterPurge && (res.TotalAffected > 0 || walBefore > 2*1024*1024) {
		_, _ = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		if _, err := s.db.ExecContext(ctx, `VACUUM`); err == nil {
			res.VacuumRan = true
			_, _ = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		}
	}

	dbAfter, walAfter := s.measureDiskBytes()
	res.BytesAfter = dbAfter + walAfter
	if res.BytesBefore > res.BytesAfter {
		res.BytesReclaimed = res.BytesBefore - res.BytesAfter
	}
	res.DurationMS = time.Since(started).Milliseconds()
	return res, nil
}

func (s *Store) execDeleteCount(ctx context.Context, purpose, query string, args ...any) (int64, error) {
	var affected int64
	err := withImmediateWrite(ctx, s.db, purpose, func(conn *sql.Conn) error {
		r, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("%s: %w", purpose, err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return fmt.Errorf("%s rows affected: %w", purpose, err)
		}
		affected = n
		return nil
	})
	return affected, err
}

func (s *Store) measureDiskBytes() (dbBytes, walBytes int64) {
	if s.path == "" {
		return 0, 0
	}
	if info, err := os.Stat(s.path); err == nil {
		dbBytes = info.Size()
	}
	if info, err := os.Stat(s.path + "-wal"); err == nil {
		walBytes = info.Size()
	}
	return dbBytes, walBytes
}

func (s *Store) listUserTables(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list sqlite tables: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (s *Store) queryDBStatTableSizes(ctx context.Context) (map[string]int64, bool) {
	// Include each table's own B-tree pages plus its associated index pages.
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(m.tbl_name, d.name) AS tbl, SUM(d.pgsize) AS bytes
		FROM dbstat d
		LEFT JOIN sqlite_master m ON m.name = d.name
		GROUP BY tbl
	`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	sizes := make(map[string]int64)
	for rows.Next() {
		var tbl string
		var b int64
		if err := rows.Scan(&tbl, &b); err == nil && tbl != "" {
			sizes[tbl] += b
		}
	}
	if err := rows.Err(); err != nil || len(sizes) == 0 {
		return nil, false
	}
	return sizes, true
}

func (s *Store) estimateTablePayloadBytes(ctx context.Context, tableName string) int64 {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+quoteIdent(tableName)+`)`)
	if err != nil {
		return 0
	}
	var cols []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err == nil && name != "" {
			cols = append(cols, `COALESCE(LENGTH(CAST(`+quoteIdent(name)+` AS BLOB)), 0)`)
		}
	}
	_ = rows.Close()
	if len(cols) == 0 {
		return 0
	}
	// Add ~24 bytes per row for SQLite record header / B-tree cell overhead.
	expr := strings.Join(cols, " + ") + " + 24"
	var total int64
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(`+expr+`), 0) FROM `+quoteIdent(tableName)).Scan(&total)
	return total
}

func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}
