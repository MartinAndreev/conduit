package views

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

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
