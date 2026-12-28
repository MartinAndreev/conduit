package views

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

func TestPWAManifestIconsAndCacheHeaders(t *testing.T) {
	// Vite copies frontend/public into dist unchanged, so no build is needed here.
	h := newHandler(os.DirFS("../frontend/public"), i18n.Locale("en"))

	// Manifest returns application/manifest+json with Cache-Control: no-cache.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/manifest.webmanifest", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifest status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/manifest+json") {
		t.Fatalf("manifest Content-Type = %q, want application/manifest+json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("manifest Cache-Control = %q, want no-cache", cc)
	}

	var manifest struct {
		Icons []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(manifest.Icons) == 0 {
		t.Fatal("manifest has no icons")
	}

	hasMaskable := false
	for _, icon := range manifest.Icons {
		u, err := url.Parse(icon.Src)
		if err != nil {
			t.Fatalf("parse icon src %q: %v", icon.Src, err)
		}
		ireq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+u.Path, nil)
		irec := httptest.NewRecorder()
		h.ServeHTTP(irec, ireq)
		if irec.Code != http.StatusOK {
			t.Fatalf("icon %q status = %d, want 200", icon.Src, irec.Code)
		}
		if ct := irec.Header().Get("Content-Type"); !strings.Contains(ct, "image/png") {
			t.Fatalf("icon %q Content-Type = %q, want image/png", icon.Src, ct)
		}
		if icon.Purpose == "maskable" {
			hasMaskable = true
			img, err := png.Decode(bytes.NewReader(irec.Body.Bytes()))
			if err != nil {
				t.Fatalf("decode maskable icon %q: %v", icon.Src, err)
			}
			b := img.Bounds()
			// Corner and edge midpoint pixels must be fully opaque (no white slivers on Android squircle masks).
			corners := [][2]int{
				{b.Min.X, b.Min.Y},
				{b.Max.X - 1, b.Min.Y},
				{b.Min.X, b.Max.Y - 1},
				{b.Max.X - 1, b.Max.Y - 1},
				{b.Min.X + b.Dx()/2, b.Min.Y},
				{b.Min.X, b.Min.Y + b.Dy()/2},
			}
			for _, pt := range corners {
				_, _, _, a := img.At(pt[0], pt[1]).RGBA()
				if a != 0xffff {
					t.Fatalf("maskable icon %q pixel (%d,%d) alpha = %#x, want fully opaque 0xffff", icon.Src, pt[0], pt[1], a)
				}
			}
		}
	}
	if !hasMaskable {
		t.Fatal("manifest must include at least one dedicated maskable icon")
	}

	// Missing static icon must return 404 (never SPA index.html 200).
	missingReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/does-not-exist.png", nil)
	missingRec := httptest.NewRecorder()
	h.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing png status = %d, want 404", missingRec.Code)
	}
}

func TestBuiltInterfaceServesIndexForClientRoutes(t *testing.T) {
	h := newHandler(fstest.MapFS{
		"index.html":    {Data: []byte("<div id=root></div>")},
		"assets/app.js": {Data: []byte("app()")},
	}, i18n.English)

	for target, want := range map[string]string{
		"/":              "<div id=root></div>",
		"/threads/42":    "<div id=root></div>",
		"/assets/app.js": "app()",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want 200 %q", target, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestMissingInterfaceExplainsHowToBuildIt(t *testing.T) {
	h := newHandler(fstest.MapFS{".gitkeep": {}}, i18n.Bulgarian)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("index status = %d, want 503", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "pnpm build") || !strings.Contains(body, i18n.T(i18n.Bulgarian, "interface.not_built.title")) {
		t.Fatalf("page does not explain the build: %s", body)
	}

	// The API keeps working without the interface.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap status = %d, want 200", rec.Code)
	}
}

func TestServeGuardBlocksForeignHostOriginAndCrossSite(t *testing.T) {
	h := Handler(
		i18n.Locale("en"),
		WithBootstrap(BootstrapConfig{
			HTTPURL:   "http://127.0.0.1:59999",
			AuthToken: "secret-daemon-token",
			Mode:      "proxy",
		}),
		WithServeGuard("127.0.0.1:4310"),
	)

	// 1. Same-origin loopback request is allowed.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4310/api/v1/bootstrap", nil)
	req.Host = "127.0.0.1:4310"
	req.Header.Set("Origin", "http://127.0.0.1:4310")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-origin loopback bootstrap, got %d", rec.Code)
	}

	// 2. DNS rebinding host is blocked.
	rebinding := httptest.NewRequest(http.MethodGet, "http://evil.example:4310/api/v1/bootstrap", nil)
	rebinding.Host = "evil.example:4310"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, rebinding)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Host header, got %d", rec2.Code)
	}

	// 3. Cross-origin browser request is blocked.
	xorigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4310/api/v1/bootstrap", nil)
	xorigin.Host = "127.0.0.1:4310"
	xorigin.Header.Set("Origin", "https://attacker.example")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, xorigin)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin header, got %d", rec3.Code)
	}

	// 4. Cross-site Sec-Fetch-Site is blocked.
	xsite := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4310/api/v1/bootstrap", nil)
	xsite.Host = "127.0.0.1:4310"
	xsite.Header.Set("Sec-Fetch-Site", "cross-site")
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, xsite)
	if rec4.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %d", rec4.Code)
	}
}
