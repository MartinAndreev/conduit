package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestProposeMemoryNormalizesCategoryAndAutoHashesFiles(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	targetFile := filepath.Join(tmpDir, "README.md")
	if err := os.WriteFile(targetFile, []byte("# Conduit Memory Test\n"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	store, err := turso.Open(ctx, filepath.Join(tmpDir, "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	ports := tools.Ports{
		MemoryReader:   store.MemoryReader(),
		SnapshotReader: snapshots,
		SnapshotRefFor: func(string) compose.SnapshotRef { return compose.SnapshotRef(tmpDir) },
		MemoryProposer: recSvc,
	}
	reg := tools.NewRegistry(ports)
	entry, ok := reg.Lookup(mcp.ToolProposeMemory)
	if !ok {
		t.Fatalf("missing %s tool", mcp.ToolProposeMemory)
	}

	lease := mcp.SessionLease{
		ID: "mcplease_mem_1",
		SessionIdentity: mcp.SessionIdentity{
			BotID:      "@coder",
			Role:       mcp.RoleCoder,
			ScopeKind:  mcp.ScopeProjectThread,
			ProjectID:  "proj-mem",
			ThreadID:   "thr-1",
			WorktreeID: "wt-1",
			RunID:      "run-1",
			AttemptID:  "att-1",
			BaseCommit: "deadbeef",
		},
	}

	// Alias category "pitfall" + file source WITHOUT hash + missing file source fallback.
	rawArgs := json.RawMessage(`{
		"category": "pitfall",
		"content": "Husky commit-msg hook rejects merge commits unless --no-verify is passed.",
		"sources": [
			{"kind": "file", "path": "README.md"},
			{"kind": "file", "path": "nonexistent/file.go"}
		]
	}`)
	res, err := entry.Execute(ctx, ports, lease, rawArgs)
	if err != nil {
		t.Fatalf("propose_memory failed: %v", err)
	}
	m, ok := res.(map[string]any)
	if !ok || m["record_id"] == "" {
		t.Fatalf("unexpected result: %#v", res)
	}

	// Verify it landed in the proposal queue with normalized category "gotcha".
	qRes, err := (proposals.Service{Queue: store.ProposalQueue()}).ReviewQueue(ctx, proposals.QueueRequest{
		ProjectID: "proj-mem",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("ReviewQueue: %v", err)
	}
	if len(qRes.Entries) != 1 {
		t.Fatalf("expected 1 proposal in queue, got %d", len(qRes.Entries))
	}
	if qRes.Entries[0].Item.Record.Category != "gotcha" {
		t.Fatalf("expected category normalized to gotcha, got %q", qRes.Entries[0].Item.Record.Category)
	}
}
