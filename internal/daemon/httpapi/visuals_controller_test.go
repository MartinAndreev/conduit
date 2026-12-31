package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	domain "github.com/MartinAndreev/conduit/internal/visuals"
)

func TestVisualsControllerGetAndETag(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-visuals-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)

	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	visSvc := appvisuals.NewService(appvisuals.Config{DataDir: paths.DataDir})
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:  testDataDirLocker{paths: paths},
		Visuals: visSvc,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			t.Errorf("daemon shutdown incomplete: %+v", report)
		}
	}()

	created, err := visSvc.Create(ctx, appvisuals.CreateRequest{
		ProjectID: "proj-1",
		BotID:     "architect",
		Title:     "Service Graph",
		Kind:      domain.KindDiagram,
		HTML:      `<section><h1>Graph</h1></section>`,
	})
	if err != nil {
		t.Fatalf("Create visual: %v", err)
	}

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

	// Unauthorized request fails closed.
	respUnauth, err := client.Get(info.HTTPURL + "/api/v1/visuals/" + created.ID)
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, respUnauth.Body)
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", respUnauth.StatusCode)
	}

	// Authorized fetch returns full visual and ETag.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, info.HTTPURL+"/api/v1/visuals/"+created.ID, nil)
	req.Header.Set("Authorization", "Bearer "+info.AuthToken)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("auth GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(body))
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header")
	}
	var got domain.Visual
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.ID != created.ID || got.Title != "Service Graph" || got.Kind != domain.KindDiagram {
		t.Fatalf("unexpected visual payload: %+v", got)
	}

	// Matching If-None-Match returns 304 Not Modified.
	req304, _ := http.NewRequestWithContext(ctx, http.MethodGet, info.HTTPURL+"/api/v1/visuals/"+created.ID, nil)
	req304.Header.Set("Authorization", "Bearer "+info.AuthToken)
	req304.Header.Set("If-None-Match", etag)
	resp304, err := client.Do(req304)
	if err != nil {
		t.Fatalf("304 GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp304.Body)
	_ = resp304.Body.Close()
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", resp304.StatusCode)
	}

	// Missing visual returns 404.
	req404, _ := http.NewRequestWithContext(ctx, http.MethodGet, info.HTTPURL+"/api/v1/visuals/vis_0000000000000000", nil)
	req404.Header.Set("Authorization", "Bearer "+info.AuthToken)
	resp404, err := client.Do(req404)
	if err != nil {
		t.Fatalf("404 GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp404.Body)
	_ = resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp404.StatusCode)
	}
}
