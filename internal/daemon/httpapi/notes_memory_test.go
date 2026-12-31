package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory"
	memaudit "github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
)

func TestNotesMCPAndProjectMemoryInspectorLifecycle(t *testing.T) {
	ctx := context.Background()
	repoRoot := initHTTPGitRepo(t)
	if err := os.WriteFile(filepath.Join(repoRoot, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	stateSvc := projectstatesvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
		Telemetry:     store.Telemetry(),
		WorktreeCache: store.WorktreeCache(),
		CrossLinks:    store.CrossLinks(),
	}
	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)

	wb := appworkspace.NewWorkbench(appworkspace.Config{
		Projects:          staticRepoResolver{"proj_nm": repoRoot},
		FS:                workspaceinfra.FSAdapter{},
		Git:               workspaceinfra.GitDiffAdapter{},
		WorktreeCache:     store.WorktreeCache(),
		Todos:             store.Todos(),
		Handovers:         store.Handovers(),
		Notes:             store.Notes(),
		Verifications:     store.Verifications(),
		Telemetry:         store.Telemetry(),
		CrossLinks:        store.CrossLinks(),
		Memory:            store.MemoryReader(),
		MemoryRecords:     store.MemoryRecords(),
		ProposalQueue:     store.ProposalQueue(),
		AuditSuggestions:  store.AuditSuggestions(),
		SuggestionConfirm: store.SuggestionConfirmations(),
		MemoryDeletion:    store.MemoryDeletion(),
		MemorySnapshot:    snapshots,
		StateService:      stateSvc,
	})

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-nm-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:    testDataDirLocker{paths: paths},
		Workbench: wb,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = svc.Shutdown(context.Background()) }()

	doReq := func(method, path string, body any) (int, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	// --- 1. Markdown Notes round-trip (HTTP Create -> Update -> Cross-link -> MCP Read -> Archive) ---
	code, raw := doReq(http.MethodPost, "/api/v1/projects/proj_nm/notes", map[string]any{
		"title":   "Architecture Notes",
		"content": "# Initial\nUse CQRS handlers.",
		"pinned":  true,
	})
	if code != http.StatusCreated {
		t.Fatalf("POST note status=%d body=%s", code, raw)
	}
	var createdNote projectstate.Note
	if err := json.Unmarshal(raw, &createdNote); err != nil {
		t.Fatal(err)
	}

	code, raw = doReq(http.MethodPut, "/api/v1/projects/proj_nm/notes/"+createdNote.ID, map[string]any{
		"title":            "Architecture Notes",
		"content":          "# Updated\nUse CQRS handlers + Turso memory.",
		"pinned":           true,
		"expected_version": createdNote.Version,
	})
	if code != http.StatusOK {
		t.Fatalf("PUT note status=%d body=%s", code, raw)
	}
	var updatedNote projectstate.Note
	if err := json.Unmarshal(raw, &updatedNote); err != nil {
		t.Fatal(err)
	}

	// Attach cross-link to a workspace file and read back.
	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/notes/"+createdNote.ID+"/links", map[string]any{
		"to_kind":  "file",
		"to_id":    "main.go",
		"relation": "documents",
	})
	if code != http.StatusCreated {
		t.Fatalf("POST note link status=%d body=%s", code, raw)
	}
	code, raw = doReq(http.MethodGet, "/api/v1/projects/proj_nm/notes/"+createdNote.ID+"/links", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "main.go") {
		t.Fatalf("GET note links status=%d body=%s", code, raw)
	}

	// Verify Conduit MCP conduit_notes_read sees the exact updated Markdown content from Turso.
	mcpPorts := mcptools.Ports{
		NoteStore:     store.Notes(),
		ProjectWriter: stateSvc,
	}
	mcpReg := mcptools.NewRegistry(mcpPorts)
	entry, ok := mcpReg.Lookup(domainmcp.ToolNotesRead)
	if !ok {
		t.Fatal("MCP conduit_notes_read not registered")
	}
	var mcpLease domainmcp.SessionLease
	mcpLease.ProjectID = "proj_nm"
	mcpLease.ThreadID = "thr_1"
	mcpLease.BotID = "coder"
	mcpRes, err := entry.Execute(ctx, mcpPorts, mcpLease, json.RawMessage(fmt.Sprintf(`{"action":"get","id":%q}`, createdNote.ID)))
	if err != nil {
		t.Fatalf("MCP conduit_notes_read: %v", err)
	}
	mcpJSON, _ := json.Marshal(mcpRes)
	if !strings.Contains(string(mcpJSON), "Turso memory") {
		t.Fatalf("expected MCP conduit_notes_read to return updated Markdown, got %s", mcpJSON)
	}

	// Archive note via DELETE.
	code, raw = doReq(http.MethodDelete, fmt.Sprintf("/api/v1/projects/proj_nm/notes/%s?expected_version=%d", createdNote.ID, updatedNote.Version), nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE note status=%d body=%s", code, raw)
	}

	// --- 2. Project Memory Inspector (Spec 012: Proposals -> Approve/Reject -> Preview -> Audit Suggest -> Dismiss -> Delete) ---
	now := time.Now().UTC()
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}

	prop1, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerAgentProposal,
		Actor:    memory.ActorSystem,
		Author:   "backend",
		Category: memory.CategoryDecision,
		Content:  "Always keep CQRS controllers thin and validate DTOs with validator tags.",
		Scope: memory.Scope{
			ProjectID:  "proj_nm",
			Visibility: memory.VisibilityAttempt,
			Origin:     memory.OriginAttempt,
			RunID:      "run_1",
			AttemptID:  "att_1",
			BaseCommit: "0123456789abcdef0123456789abcdef01234567",
		},
		Sources: []memory.RecordSource{
			{Kind: memory.SourceSpec, Ref: "specs/014-daemon-and-api/spec.md"},
		},
		Now: now,
	})
	if err != nil || prop1.Kind != memory.CreationAllowed {
		t.Fatalf("seed proposal 1: err=%v res=%+v", err, prop1)
	}

	prop2, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerAgentProposal,
		Actor:    memory.ActorSystem,
		Author:   "backend",
		Category: memory.CategoryGotcha,
		Content:  "Obsolete temporary workaround that should be rejected.",
		Scope: memory.Scope{
			ProjectID:  "proj_nm",
			Visibility: memory.VisibilityAttempt,
			Origin:     memory.OriginAttempt,
			RunID:      "run_1",
			AttemptID:  "att_1",
			BaseCommit: "0123456789abcdef0123456789abcdef01234567",
		},
		Now: now.Add(time.Second),
	})
	if err != nil || prop2.Kind != memory.CreationAllowed {
		t.Fatalf("seed proposal 2: err=%v res=%+v", err, prop2)
	}

	// Read proposal review queue via HTTP.
	code, raw = doReq(http.MethodGet, "/api/v1/projects/proj_nm/memory/proposals", nil)
	if code != http.StatusOK {
		t.Fatalf("GET proposals status=%d body=%s", code, raw)
	}
	var queueResp struct {
		Proposals []struct {
			RecordID    string `json:"record_id"`
			VersionID   string `json:"version_id"`
			ContentHash string `json:"content_hash"`
			Version     int64  `json:"version"`
			NoSource    bool   `json:"no_source"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(raw, &queueResp); err != nil {
		t.Fatal(err)
	}
	if len(queueResp.Proposals) != 2 || queueResp.Proposals[0].NoSource || !queueResp.Proposals[1].NoSource {
		t.Fatalf("expected 2 proposals (first sourced, second no-source), got %+v", queueResp.Proposals)
	}

	// Approve proposal 1 via HTTP.
	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/"+prop1.RecordID+"/approve", map[string]any{
		"expected_version": 1,
		"version_id":       prop1.VersionID,
		"content_hash":     prop1.ContentHash,
	})
	if code != http.StatusOK {
		t.Fatalf("POST approve status=%d body=%s", code, raw)
	}

	// Reject proposal 2 via HTTP.
	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/"+prop2.RecordID+"/reject", map[string]any{
		"expected_version": 1,
		"reason":           "No longer needed",
	})
	if code != http.StatusOK {
		t.Fatalf("POST reject status=%d body=%s", code, raw)
	}

	// Preview "What will the agent receive" -> approved record appears in rendered context!
	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/preview", map[string]any{
		"query": "CQRS controllers validator",
	})
	if code != http.StatusOK {
		t.Fatalf("POST preview status=%d body=%s", code, raw)
	}
	if !strings.Contains(string(raw), "CQRS controllers thin") {
		t.Fatalf("expected preview to include approved memory record, got %s", raw)
	}

	// Seed an agent audit suggestion (suggest_archive) on prop1 and dismiss it via HTTP.
	auditSvc := memaudit.Service{
		Records:       recSvc,
		Deletion:      deletion.Service{Store: store.MemoryDeletion()},
		Suggestions:   store.AuditSuggestions(),
		Confirmations: store.SuggestionConfirmations(),
	}
	auditReport := fmt.Sprintf("```conduit-memory-audit\n{\"suggestions\":[{\"record_id\":%q,\"version_id\":%q,\"content_hash\":%q,\"action\":\"archive\",\"reason\":\"Looks covered by docs\"}]}\n```",
		prop1.RecordID, prop1.VersionID, prop1.ContentHash)
	recAudit, err := auditSvc.RecordSuggestions(ctx, memaudit.RecordRequest{
		Report:    auditReport,
		ProjectID: "proj_nm",
		Reviewer:  "auditor",
		Now:       now.Add(2 * time.Second),
	})
	if err != nil || len(recAudit.Recorded) != 1 {
		t.Fatalf("RecordSuggestions: err=%v res=%+v", err, recAudit)
	}

	code, raw = doReq(http.MethodGet, "/api/v1/projects/proj_nm/memory/suggestions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET suggestions status=%d body=%s", code, raw)
	}
	var sugResp struct {
		Suggestions []struct {
			ReviewID      string `json:"review_id"`
			RecordVersion int64  `json:"record_version"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal(raw, &sugResp); err != nil || len(sugResp.Suggestions) != 1 {
		t.Fatalf("expected 1 audit suggestion, got err=%v body=%s", err, raw)
	}

	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/suggestions/"+sugResp.Suggestions[0].ReviewID+"/dismiss", map[string]any{
		"expected_version": sugResp.Suggestions[0].RecordVersion,
		"reason":           "Still active rule",
	})
	if code != http.StatusOK {
		t.Fatalf("POST dismiss suggestion status=%d body=%s", code, raw)
	}

	// Delete record content (tombstone + receipt) and confirm preview no longer emits it.
	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/"+prop1.RecordID+"/delete", map[string]any{
		"expected_version": sugResp.Suggestions[0].RecordVersion,
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"deleted":true`) {
		t.Fatalf("POST delete memory status=%d body=%s", code, raw)
	}

	code, raw = doReq(http.MethodPost, "/api/v1/projects/proj_nm/memory/preview", map[string]any{
		"query": "CQRS controllers validator",
	})
	if code != http.StatusOK || strings.Contains(string(raw), "CQRS controllers thin") {
		t.Fatalf("expected deleted record absent from preview, got status=%d body=%s", code, raw)
	}
}
