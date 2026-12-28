package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/kanban"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	threaddomain "github.com/MartinAndreev/conduit/internal/threads"
)

type stubKanbanCatalog struct {
	entries []projects.CatalogEntry
}

func (s stubKanbanCatalog) ReadCatalog(context.Context) (projects.Catalog, error) {
	return projects.Catalog{Entries: s.entries}, nil
}

func TestKanbanHTTPControllersCRUDMoveAndThreadOpen(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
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
	kanbanSvc := appkanban.NewService(appkanban.Config{
		Store: store.Kanban(),
		Projects: stubKanbanCatalog{entries: []projects.CatalogEntry{
			{Project: projectdomain.Project{ID: "proj-1", Name: "Conduit"}},
			{Project: projectdomain.Project{ID: "proj-2", Name: "Docs"}},
		}},
		Threads:   threadsSvc,
		Todos:     store.Todos(),
		Handovers: store.Handovers(),
		PRs:       store.WorktreeCache(),
	})

	homeDir := shortHomeDir(t, "cnd-k-*")
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker: realLocker{paths: paths},
		Kanban: kanbanSvc,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer svc.Shutdown(context.Background())

	doReq := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, &buf)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("http %s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. Create a card.
	createResp := doReq(http.MethodPost, "/api/v1/projects/proj-1/kanban/cards", map[string]any{
		"title":    "Ship Global Kanban",
		"status":   "backlog",
		"priority": 2,
		"labels":   []string{"frontend", "kanban"},
	})
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", createResp.StatusCode)
	}
	var created kanban.Card
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.ID == "" || created.Key != "LOCAL-1" {
		t.Fatalf("unexpected created card: %+v", created)
	}

	// 2. Move card to in_review.
	moveResp := doReq(http.MethodPost, "/api/v1/projects/proj-1/kanban/cards/"+created.ID+"/move", map[string]any{
		"status":   "in_review",
		"position": 100,
	})
	defer moveResp.Body.Close()
	if moveResp.StatusCode != http.StatusOK {
		t.Fatalf("move status = %d, want 200", moveResp.StatusCode)
	}

	// 3. Open/Create 1:1 Task Thread.
	openResp := doReq(http.MethodPost, "/api/v1/projects/proj-1/kanban/cards/"+created.ID+"/open-thread", map[string]any{})
	defer openResp.Body.Close()
	if openResp.StatusCode != http.StatusOK {
		t.Fatalf("open-thread status = %d, want 200", openResp.StatusCode)
	}
	var openPayload struct {
		Thread  threaddomain.Thread `json:"thread"`
		Created bool                `json:"created"`
	}
	if err := json.NewDecoder(openResp.Body).Decode(&openPayload); err != nil {
		t.Fatalf("decode open-thread: %v", err)
	}
	if !openPayload.Created || openPayload.Thread.ID == "" {
		t.Fatalf("expected newly created task thread, got %+v", openPayload)
	}

	// 4. Query Global Board.
	boardResp := doReq(http.MethodGet, "/api/v1/kanban/board?include_external=false", nil)
	defer boardResp.Body.Close()
	if boardResp.StatusCode != http.StatusOK {
		t.Fatalf("board status = %d, want 200", boardResp.StatusCode)
	}
	var board kanban.BoardView
	if err := json.NewDecoder(boardResp.Body).Decode(&board); err != nil {
		t.Fatalf("decode board: %v", err)
	}
	if board.Scope != "global" || len(board.Cards) != 1 || board.Cards[0].Status != kanban.StatusInReview || board.Cards[0].LinkedThread == nil {
		t.Fatalf("unexpected global board response: %+v", board)
	}

	// 5. Delete card.
	delResp := doReq(http.MethodDelete, "/api/v1/projects/proj-1/kanban/cards/"+created.ID, nil)
	defer delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", delResp.StatusCode)
	}

	// 6. Verify 404 after delete.
	delAgain := doReq(http.MethodDelete, "/api/v1/projects/proj-1/kanban/cards/"+created.ID, nil)
	defer delAgain.Body.Close()
	if delAgain.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want 404", delAgain.StatusCode)
	}
}
