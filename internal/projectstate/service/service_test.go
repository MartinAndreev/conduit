package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func newTestService(t *testing.T) (*turso.Store, service.Service) {
	t.Helper()
	store, err := turso.Open(context.Background(), filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, service.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
		Telemetry:     store.Telemetry(),
		WorktreeCache: store.WorktreeCache(),
		CrossLinks:    store.CrossLinks(),
	}
}

func TestServiceRedactsAllFreeTextAndSanitizesPRURL(t *testing.T) {
	ctx := context.Background()
	store, svc := newTestService(t)
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)

	glpat := "glpat-" + "Ex4mple_Fake-Token0123"
	linKey := "lin_api_" + "Ex4mpleFakeLinearKey123456"
	ghTok := "ghp_" + strings.Repeat("Ex4mple", 6)

	// 1. Telemetry error_summary scrubs glpat- and lin_api_ under Policy v2.
	telRes, err := svc.RecordTelemetry(ctx, service.RecordTelemetryRequest{
		ProjectID:    "proj-1",
		ThreadID:     "th-1",
		HarnessID:    "codex",
		EventKind:    projectstate.TelemetryError,
		ErrorCode:    "git_push_failed",
		ErrorSummary: "git push failed with " + glpat + " and linear " + linKey,
		ObservedAt:   now,
	})
	if err != nil || telRes.Decision.Kind != projectstate.TelemetryWriteAllowed {
		t.Fatalf("record telemetry = %+v, %v", telRes, err)
	}
	if telRes.PolicyVersion != redaction.PolicyVersion || len(telRes.Findings) != 2 {
		t.Fatalf("telemetry redaction metadata = version:%q findings:%v", telRes.PolicyVersion, telRes.Findings)
	}
	if strings.Contains(telRes.Event.ErrorSummary, glpat) || strings.Contains(telRes.Event.ErrorSummary, linKey) {
		t.Fatalf("raw secret survived in telemetry error_summary: %q", telRes.Event.ErrorSummary)
	}

	// 2. Verification command, summary, and evidence_ref are all scrubbed.
	zero := int64(0)
	verRes, err := svc.RecordVerification(ctx, service.RecordVerificationRequest{
		ProjectID:       "proj-1",
		ThreadID:        "th-1",
		Kind:            projectstate.VerificationTest,
		Status:          projectstate.VerificationPassed,
		Command:         "GITHUB_TOKEN=" + ghTok + " go test ./...",
		ExitCode:        &zero,
		DurationMS:      120,
		Summary:         "ok; leaked " + glpat,
		EvidenceRef:     "https://bot:superSecretPass@artifacts.example.test/log.txt",
		RecordedByActor: projectstate.ActorSystem,
		RecordedByID:    "runner",
		StartedAt:       now,
		FinishedAt:      now.Add(time.Second),
	})
	if err != nil || verRes.Decision.Kind != projectstate.VerificationWriteAllowed {
		t.Fatalf("record verification = %+v, %v", verRes, err)
	}
	for _, field := range []string{verRes.Run.Command, verRes.Run.Summary, verRes.Run.EvidenceRef} {
		if strings.Contains(field, ghTok) || strings.Contains(field, glpat) || strings.Contains(field, "superSecretPass") {
			t.Fatalf("raw secret survived in verification field: %q", field)
		}
	}

	// 3. Note content & search_text never contain raw secrets; searching by raw secret returns 0 hits.
	noteRes, err := svc.CreateNote(ctx, service.CreateNoteRequest{
		ProjectID: "proj-1",
		Slug:      "ci-notes",
		Title:     "CI setup with " + linKey,
		Content:   "Use token " + glpat + " in Keychain only.",
		Actor:     projectstate.ActorHuman,
		ActorID:   "martin",
		Now:       now,
	})
	if err != nil || noteRes.Decision.Kind != projectstate.NoteWriteAllowed {
		t.Fatalf("create note = %+v, %v", noteRes, err)
	}
	if strings.Contains(noteRes.Note.Title, linKey) || strings.Contains(noteRes.Note.Content, glpat) {
		t.Fatalf("raw secret survived in note: %+v", noteRes.Note)
	}
	rawSearch, err := store.Notes().Search(ctx, projectstate.NoteSearchQuery{
		ProjectID: "proj-1", Text: glpat, ScanLimit: 10,
	})
	if err != nil || len(rawSearch.Hits) != 0 {
		t.Fatalf("raw secret was indexed in note search_text: %+v, %v", rawSearch, err)
	}

	// 4. PR URL strips userinfo/query/fragment cleanly (openable link!), while title is redacted.
	prRes, err := svc.UpsertPullRequest(ctx, service.UpsertPullRequestRequest{
		ProjectID:  "proj-1",
		ThreadID:   "th-1",
		Provider:   projectstate.PRProviderGitLab,
		ExternalID: "99",
		URL:        "https://oauth2:" + glpat + "@gitlab.example.com/conduit/app/-/merge_requests/99?private_token=" + glpat + "#diff",
		Title:      "Fix auth with " + linKey,
		HeadBranch: "feature/con-3",
		BaseBranch: "main",
		State:      projectstate.PRStateOpen,
		CIStatus:   projectstate.CIPassing,
		SyncedAt:   now,
	})
	if err != nil || prRes.Decision.Kind != projectstate.PRCacheInsert {
		t.Fatalf("upsert pr = %+v, %v", prRes, err)
	}
	wantURL := "https://gitlab.example.com/conduit/app/-/merge_requests/99"
	if prRes.PullRequest.URL != wantURL {
		t.Fatalf("sanitized PR URL = %q, want %q", prRes.PullRequest.URL, wantURL)
	}
	if strings.Contains(prRes.PullRequest.Title, linKey) {
		t.Fatalf("raw secret survived in PR title: %q", prRes.PullRequest.Title)
	}

	// PR URL with a vendor token embedded directly in the path is rejected rather than stored corrupted.
	badPR, err := svc.UpsertPullRequest(ctx, service.UpsertPullRequestRequest{
		ProjectID:  "proj-1",
		Provider:   projectstate.PRProviderGitHub,
		ExternalID: "100",
		URL:        "https://github.com/org/" + ghTok + "/pull/100",
		Title:      "Clean title",
		HeadBranch: "feat",
		BaseBranch: "main",
		State:      projectstate.PRStateOpen,
		CIStatus:   projectstate.CIUnknown,
		SyncedAt:   now,
	})
	if err != nil || badPR.Decision.Kind != projectstate.PRCacheRejected {
		t.Fatalf("secret-in-path PR = %+v, %v; want rejected", badPR, err)
	}

	// 5. Post-normalization Unicode expansion ('Ⱥ' U+023A 2B -> 'ⱥ' U+2C65 3B) refuses cleanly at domain layer without SQLite error.
	expanding := strings.Repeat("\u023A", projectstate.MaxStoredContentBytes/2)
	overflowRes, err := svc.CreateNote(ctx, service.CreateNoteRequest{
		ProjectID: "proj-1",
		Slug:      "unicode-overflow",
		Title:     "Title",
		Content:   expanding,
		Actor:     projectstate.ActorHuman,
		ActorID:   "martin",
		Now:       now,
	})
	if err != nil {
		t.Fatalf("expected clean domain refusal, got raw error: %v", err)
	}
	if overflowRes.Decision.Kind != projectstate.NoteWriteRejected {
		t.Fatalf("overflow note decision = %+v, want rejected", overflowRes.Decision)
	}

	// 6. TODO & Handover redaction round-trip.
	todoRes, err := svc.CreateTodo(ctx, service.CreateTodoRequest{
		ProjectID:     "proj-1",
		ThreadID:      "th-1",
		Ordinal:       0,
		Title:         "Rotate " + ghTok,
		Details:       "Also rotate " + glpat,
		Status:        projectstate.TodoBlocked,
		BlockerReason: "Blocked on " + linKey,
		Now:           now,
	})
	if err != nil || todoRes.Decision.Kind != projectstate.TodoWriteAllowed {
		t.Fatalf("create todo = %+v, %v", todoRes, err)
	}
	if strings.Contains(todoRes.Todo.Title+todoRes.Todo.Details+todoRes.Todo.BlockerReason, ghTok) ||
		strings.Contains(todoRes.Todo.Title+todoRes.Todo.Details+todoRes.Todo.BlockerReason, glpat) ||
		strings.Contains(todoRes.Todo.Title+todoRes.Todo.Details+todoRes.Todo.BlockerReason, linKey) {
		t.Fatalf("raw secret survived in todo: %+v", todoRes.Todo)
	}

	hoRes, err := svc.AppendHandover(ctx, service.AppendHandoverRequest{
		ProjectID:          "proj-1",
		ThreadID:           "th-1",
		AuthorActor:        projectstate.ActorBot,
		AuthorID:           "coder",
		Summary:            "Cleaned " + glpat,
		CurrentState:       "Verified " + linKey,
		NextStep:           "Push without " + ghTok,
		OpenRisks:          "None",
		LastVerificationID: verRes.Run.ID,
		Now:                now,
	})
	if err != nil || hoRes.Decision.Kind != projectstate.HandoverWriteAllowed || hoRes.Handover.Sequence != 1 {
		t.Fatalf("append handover = %+v, %v", hoRes, err)
	}
	if strings.Contains(hoRes.Handover.Summary+hoRes.Handover.CurrentState+hoRes.Handover.NextStep, glpat) ||
		strings.Contains(hoRes.Handover.Summary+hoRes.Handover.CurrentState+hoRes.Handover.NextStep, linKey) ||
		strings.Contains(hoRes.Handover.Summary+hoRes.Handover.CurrentState+hoRes.Handover.NextStep, ghTok) {
		t.Fatalf("raw secret survived in handover: %+v", hoRes.Handover)
	}

	// 7. Cross-link & Quota summary through service.
	linkRes, err := svc.AddCrossLink(ctx, service.AddCrossLinkRequest{
		ProjectID:      "proj-1",
		FromKind:       projectstate.LinkNote,
		FromID:         noteRes.Note.ID,
		ToKind:         projectstate.LinkFile,
		ToID:           "internal/memory/redaction/policy.go",
		Relation:       projectstate.LinkDocuments,
		CreatedByActor: projectstate.ActorHuman,
		CreatedByID:    "martin",
		CreatedAt:      now,
	})
	if err != nil || linkRes.Decision.Kind != projectstate.CrossLinkAllowed || !linkRes.Created {
		t.Fatalf("add cross link = %+v, %v", linkRes, err)
	}

	quotaRes, err := svc.SummarizeQuota(ctx, service.SummarizeQuotaRequest{
		ProjectID: "proj-1",
		Window:    projectstate.QuotaWindowFacts{Kind: projectstate.QuotaWindowDay, Now: now},
	})
	if err != nil || quotaRes.Window.Kind != projectstate.QuotaWindowValid || len(quotaRes.Summaries) != 1 || quotaRes.Summaries[0].ErrorCount != 1 {
		t.Fatalf("summarize quota = %+v, %v", quotaRes, err)
	}
}
