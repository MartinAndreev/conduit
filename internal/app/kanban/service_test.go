package kanban_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/kanban"
	plugindomain "github.com/MartinAndreev/conduit/internal/plugins"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	threaddomain "github.com/MartinAndreev/conduit/internal/threads"
)

type stubCatalog struct {
	entries []projects.CatalogEntry
}

func (s stubCatalog) ReadCatalog(context.Context) (projects.Catalog, error) {
	return projects.Catalog{Entries: s.entries}, nil
}

type stubPMProvider struct {
	stories       []plugindomain.Story
	transitioned  []string
}

func (p *stubPMProvider) ProviderInfo(context.Context) (plugindomain.ProviderInfo, error) {
	return plugindomain.ProviderInfo{PluginID: "ext.linear", ProviderName: "linear", Healthy: true}, nil
}
func (p *stubPMProvider) ListStories(context.Context, plugindomain.StoryFilter) ([]plugindomain.Story, error) {
	return p.stories, nil
}
func (p *stubPMProvider) GetStory(context.Context, string) (plugindomain.Story, error) {
	return plugindomain.Story{}, nil
}
func (p *stubPMProvider) ListComments(context.Context, string) ([]plugindomain.StoryComment, error) {
	return nil, nil
}
func (p *stubPMProvider) AddComment(context.Context, string, string) (plugindomain.StoryComment, error) {
	return plugindomain.StoryComment{}, nil
}
func (p *stubPMProvider) TransitionStory(_ context.Context, storyID, status string) (plugindomain.Story, error) {
	p.transitioned = append(p.transitioned, storyID+"->"+status)
	return plugindomain.Story{ID: storyID, Status: status}, nil
}

type stubPluginReg struct {
	provider *stubPMProvider
}

func (r stubPluginReg) List() []plugindomain.RuntimeSnapshot {
	return []plugindomain.RuntimeSnapshot{
		{
			Manifest: plugindomain.Manifest{
				ID:   "ext.linear",
				Name: "Linear",
				Backend: &plugindomain.BackendLayerSpec{
					Transport:          plugindomain.TransportStdioJSONRPC,
					Capabilities:       []plugindomain.ProviderCapability{plugindomain.CapabilityPM},
					CredentialProvider: "linear",
				},
			},
			Enabled: true,
			State:   plugindomain.StateRunning,
		},
	}
}

func (r stubPluginReg) PMProvider(string) (plugindomain.PMProvider, error) {
	return r.provider, nil
}

func TestKanbanGlobalBoardOverlaysExternalMergeAndThreadCreation(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	threadsSvc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		DataDir:       t.TempDir(),
	})

	pm := &stubPMProvider{
		stories: []plugindomain.Story{
			{
				ID:         "lin-16",
				Key:        "CON-16",
				Title:      "Global Kanban Board (Linear)",
				Status:     "In Review",
				StatusKind: "started",
				Priority:   2,
				URL:        "https://linear.app/conduit/issue/CON-16",
			},
		},
	}

	var events []string
	svc := appkanban.NewService(appkanban.Config{
		Store: store.Kanban(),
		Projects: stubCatalog{entries: []projects.CatalogEntry{
			{Project: projectdomain.Project{ID: "proj-a", Name: "Conduit"}},
			{Project: projectdomain.Project{ID: "proj-b", Name: "Docs"}},
		}},
		Threads:   threadsSvc,
		Todos:     store.Todos(),
		Handovers: store.Handovers(),
		PRs:       store.WorktreeCache(),
		Plugins:   stubPluginReg{provider: pm},
		PublishLive: func(kind string, _ any) {
			events = append(events, kind)
		},
	})

	// 1. Create two local cards across two projects.
	cardA, err := svc.CreateCard(ctx, appkanban.CreateCardRequest{
		ProjectID: "proj-a",
		Title:     "Wire Turso Kanban",
		Status:    kanban.StatusBacklog,
		Priority:  2,
		Labels:    []string{"backend"},
	})
	if err != nil {
		t.Fatalf("CreateCard A: %v", err)
	}
	if cardA.Key != "LOCAL-1" {
		t.Fatalf("expected LOCAL-1, got %q", cardA.Key)
	}
	if _, err := svc.CreateCard(ctx, appkanban.CreateCardRequest{
		ProjectID: "proj-b",
		Title:     "Write Kanban guide",
		Status:    kanban.StatusInProgress,
		Priority:  3,
	}); err != nil {
		t.Fatalf("CreateCard B: %v", err)
	}

	// 2. Open or create a 1:1 Task Thread for cardA, then add TODOs + Handover + cached PR.
	th, created, err := svc.OpenOrCreateThread(ctx, appkanban.OpenCardThreadRequest{
		ProjectID: "proj-a",
		CardID:    cardA.ID,
	})
	if err != nil || !created || th.LinkedTaskKind != threaddomain.LinkedTaskKanbanCard {
		t.Fatalf("OpenOrCreateThread: th=%+v created=%v err=%v", th, created, err)
	}
	// Second call is idempotent and returns the same thread.
	th2, created2, err := svc.OpenOrCreateThread(ctx, appkanban.OpenCardThreadRequest{
		ProjectID: "proj-a",
		CardID:    cardA.ID,
	})
	if err != nil || created2 || th2.ID != th.ID {
		t.Fatalf("expected idempotent thread open, got th2=%+v created=%v err=%v", th2, created2, err)
	}

	now := time.Now().UTC()
	if _, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-1", ProjectID: "proj-a", ThreadID: th.ID, Ordinal: 1, Title: "Schema",
		Status: projectstate.TodoDone, RedactionPolicyVersion: "v1", CreatedAt: now, UpdatedAt: now, CompletedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-2", ProjectID: "proj-a", ThreadID: th.ID, Ordinal: 2, Title: "UI",
		Status: projectstate.TodoInProgress, RedactionPolicyVersion: "v1", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Handovers().Append(ctx, projectstate.Handover{
		ID: "ho-1", ProjectID: "proj-a", ThreadID: th.ID, AuthorActor: projectstate.ActorBot, AuthorID: "coder",
		Summary: "Schema v8 ready for frontend", CurrentState: "Schema v8 migrated", NextStep: "Build Kanban board UI",
		RedactionPolicyVersion: "v1", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.WorktreeCache().UpsertPullRequest(ctx, projectstate.PullRequestCache{
		ID: "pr-1", ProjectID: "proj-a", ThreadID: th.ID, Provider: projectstate.PRProviderGitHub,
		ExternalID: "38", Title: "feat(kanban): CON-16", HeadBranch: "feature/kanban-board", BaseBranch: "main",
		State: projectstate.PRStateOpen, CIStatus: projectstate.CIPassing,
		URL: "https://github.com/MartinAndreev/conduit/pull/38", RedactionPolicyVersion: "v1", SyncedAt: now,
	}, 0); err != nil {
		t.Fatal(err)
	}

	// 3. Move cardA to In Progress.
	moved, err := svc.MoveCard(ctx, appkanban.MoveCardRequest{
		ProjectID:      "proj-a",
		CardID:         cardA.ID,
		TargetStatus:   kanban.StatusInProgress,
		TargetPosition: 50,
	})
	if err != nil || moved.Status != kanban.StatusInProgress {
		t.Fatalf("MoveCard: %+v err=%v", moved, err)
	}

	// 4. Query Global Board (both projects + external Linear story merged).
	board, err := svc.GetBoard(ctx, appkanban.BoardQuery{IncludeExternal: true})
	if err != nil {
		t.Fatalf("GetBoard global: %v", err)
	}
	if board.Scope != "global" || len(board.Projects) != 2 || len(board.Cards) != 3 {
		t.Fatalf("unexpected global board: scope=%s projects=%d cards=%d", board.Scope, len(board.Projects), len(board.Cards))
	}

	// Find cardA and verify all operational overlays (thread, PR, TODO 1/2, handover).
	var foundA *kanban.BoardCard
	for i := range board.Cards {
		if board.Cards[i].ID == cardA.ID {
			foundA = &board.Cards[i]
			break
		}
	}
	if foundA == nil {
		t.Fatalf("cardA missing from global board")
	}
	if foundA.LinkedThread == nil || foundA.LinkedThread.ID != th.ID {
		t.Fatalf("missing linked thread overlay: %+v", foundA)
	}
	if foundA.PR == nil || foundA.PR.Number != 38 || foundA.PR.CIStatus != "passing" {
		t.Fatalf("missing PR overlay: %+v", foundA.PR)
	}
	if foundA.TodoProgress == nil || foundA.TodoProgress.Total != 2 || foundA.TodoProgress.Done != 1 {
		t.Fatalf("missing TODO overlay: %+v", foundA.TodoProgress)
	}
	if foundA.HandoverCount != 1 || foundA.LatestHandoverSummary != "Schema v8 ready for frontend" {
		t.Fatalf("missing handover overlay: count=%d summary=%q", foundA.HandoverCount, foundA.LatestHandoverSummary)
	}

	// 5. Query Per-Project Board (only proj-b).
	projBBoard, err := svc.GetBoard(ctx, appkanban.BoardQuery{ProjectID: "proj-b"})
	if err != nil {
		t.Fatalf("GetBoard proj-b: %v", err)
	}
	if projBBoard.Scope != "project" || len(projBBoard.Cards) != 1 || projBBoard.Cards[0].ProjectID != "proj-b" {
		t.Fatalf("unexpected per-project board: %+v", projBBoard)
	}
}
