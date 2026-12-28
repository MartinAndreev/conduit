package visuals

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/MartinAndreev/conduit/internal/visuals"
)

// Minimal valid 1x1 PNG.
var tinyPNG = func() []byte {
	b, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		panic(err)
	}
	return b
}()

func TestServiceCreatePersistAndGet(t *testing.T) {
	dataDir := t.TempDir()
	var events []string
	svc := NewService(Config{
		DataDir: dataDir,
		PublishLive: func(kind string, _ any) {
			events = append(events, kind)
		},
	})

	vis, err := svc.Create(context.Background(), CreateRequest{
		ProjectID: "proj-1",
		ThreadID:  "thr-1",
		BotID:     "architect",
		Title:     "Latency Chart",
		Kind:      domain.KindChart,
		HTML:      `<div><a href="https://example.com/docs">Docs</a></div>`,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !domain.IsValidID(vis.ID) {
		t.Fatalf("unexpected visual id: %q", vis.ID)
	}
	if vis.HasLocalImages {
		t.Fatal("expected HasLocalImages=false for external/text-only HTML")
	}
	if len(vis.StaticLinks) != 1 || vis.StaticLinks[0] != "https://example.com/docs" {
		t.Fatalf("unexpected static links: %+v", vis.StaticLinks)
	}
	if len(events) != 1 || events[0] != EventVisualCreated {
		t.Fatalf("expected visual.created event, got %+v", events)
	}

	// Verify fresh service instance loads persisted visual from disk.
	reloadedSvc := NewService(Config{DataDir: dataDir})
	got, err := reloadedSvc.Get(context.Background(), vis.ID)
	if err != nil {
		t.Fatalf("Get after restart failed: %v", err)
	}
	if got.ID != vis.ID || got.HTML != vis.HTML || got.Title != "Latency Chart" {
		t.Fatalf("reloaded visual mismatch: %+v", got)
	}

	if _, err := reloadedSvc.Get(context.Background(), "../escape"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for bad id, got %v", err)
	}
}

func TestLocalImageInliningAndSymlinkContainment(t *testing.T) {
	workspace := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(workspace, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "assets", "ok.png"), tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	outsideSecret := filepath.Join(outsideDir, "secret.png")
	if err := os.WriteFile(outsideSecret, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(workspace, "assets", "escape.png")); err != nil {
		t.Fatal(err)
	}

	svc := NewService(Config{DataDir: t.TempDir()})
	vis, err := svc.Create(context.Background(), CreateRequest{
		WorkspaceDir: workspace,
		Title:        "Gallery",
		Kind:         domain.KindGallery,
		HTML: `<img src="assets/ok.png">` +
			`<img src="assets/escape.png">` +
			`<img src="../../etc/passwd">` +
			`<img src="https://cdn.example.com/keep.png">`,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !vis.HasLocalImages {
		t.Fatal("expected HasLocalImages=true when local images are referenced")
	}
	if !strings.Contains(vis.HTML, "data:image/png;base64,") {
		t.Fatalf("expected valid workspace image to be inlined, got %s", vis.HTML)
	}
	if strings.Count(vis.HTML, unavailableImageSVGDataURI) != 2 {
		t.Fatalf("expected symlink escape and traversal to become placeholders, got %s", vis.HTML)
	}
	if !strings.Contains(vis.HTML, `https://cdn.example.com/keep.png`) {
		t.Fatalf("expected external URL not to be rewritten as local image, got %s", vis.HTML)
	}
}

func TestCreateFromWorkspaceFilePath(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "chart.html"), []byte("<h1>Chart</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewService(Config{DataDir: t.TempDir()})
	vis, err := svc.Create(context.Background(), CreateRequest{
		WorkspaceDir: workspace,
		Title:        "From File",
		FilePath:     "chart.html",
	})
	if err != nil {
		t.Fatalf("Create from file failed: %v", err)
	}
	if vis.HTML != "<h1>Chart</h1>" {
		t.Fatalf("unexpected html %q", vis.HTML)
	}

	// Escape attempt must fail closed.
	if _, err := svc.Create(context.Background(), CreateRequest{
		WorkspaceDir: workspace,
		Title:        "Escape",
		FilePath:     "../../etc/hosts",
	}); !errors.Is(err, ErrInvalidVisual) {
		t.Fatalf("expected ErrInvalidVisual for traversal file_path, got %v", err)
	}
}
