package views

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

var assetRefRE = regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)

func TestEmbeddedReactSPAAndLocalAssets(t *testing.T) {
	for _, locale := range []i18n.Locale{i18n.English, i18n.Bulgarian} {
		h := Handler(locale, WithBootstrap(BootstrapConfig{
			HTTPURL:    "http://127.0.0.1:4242",
			AuthToken:  "test-token",
			InstanceID: "daemon_test",
			Locale:     locale,
			Mode:       "wails",
		}))

		// 1. Root serves React SPA index.html with zero remote CDN links.
		page := httptest.NewRecorder()
		h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
		if page.Code != http.StatusOK {
			t.Fatalf("GET / status %d", page.Code)
		}
		body := page.Body.String()
		if !strings.Contains(body, `<div id="root">`) {
			t.Fatal("expected React #root mount element in index.html")
		}
		if strings.Contains(body, "https://") || strings.Contains(body, "http://") {
			t.Fatal("unexpected remote CDN reference in embedded index.html")
		}

		// 2. Every Vite-emitted /assets/* file referenced by index.html must be embedded and non-empty.
		matches := assetRefRE.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			t.Fatal("expected Vite JS/CSS asset references in index.html")
		}
		for _, m := range matches {
			assetPath := m[1]
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetPath, nil))
			if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
				t.Fatalf("embedded asset %s missing or empty (status %d)", assetPath, rec.Code)
			}
		}

		// 3. Unknown client routes fall back to SPA index.html; missing /assets/* returns 404.
		spa := httptest.NewRecorder()
		h.ServeHTTP(spa, httptest.NewRequest(http.MethodGet, "/workspace/threads/thr_1", nil))
		if spa.Code != http.StatusOK || !strings.Contains(spa.Body.String(), `<div id="root">`) {
			t.Fatalf("SPA fallback failed: status=%d", spa.Code)
		}
		missingAsset := httptest.NewRecorder()
		h.ServeHTTP(missingAsset, httptest.NewRequest(http.MethodGet, "/assets/does-not-exist.js", nil))
		if missingAsset.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for missing asset, got %d", missingAsset.Code)
		}

		// 4. Bootstrap endpoint returns local daemon config and locale.
		bootRec := httptest.NewRecorder()
		h.ServeHTTP(bootRec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
		if bootRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/bootstrap status %d", bootRec.Code)
		}
		var boot BootstrapConfig
		if err := json.NewDecoder(bootRec.Body).Decode(&boot); err != nil {
			t.Fatalf("decode bootstrap: %v", err)
		}
		if boot.HTTPURL != "http://127.0.0.1:4242" || boot.Locale != locale {
			t.Fatalf("unexpected bootstrap payload: %+v", boot)
		}
	}
}

func TestSameOriginDaemonProxyInjectsBearerAndStripsOrigin(t *testing.T) {
	var gotAuth, gotOrigin string
	daemonStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotOrigin = r.Header.Get("Origin")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":"running"}`))
	}))
	defer daemonStub.Close()

	h := Handler(i18n.English, WithBootstrapFunc(func() BootstrapConfig {
		return BootstrapConfig{
			HTTPURL:   daemonStub.URL,
			AuthToken: "secret-loopback-token",
			Locale:    i18n.English,
			Mode:      "wails",
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set("Origin", "null")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected proxied 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer secret-loopback-token" {
		t.Fatalf("expected injected Bearer header, got %q", gotAuth)
	}
	if gotOrigin != "" {
		t.Fatalf("expected Origin header stripped by local proxy, got %q", gotOrigin)
	}
}
