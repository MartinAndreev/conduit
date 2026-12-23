// Package views serves the embedded React + shadcn/ui Workbench SPA built by
// Vite into dist/. Business logic stays strictly in the Go daemon.
package views

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

//go:embed all:dist
var distFS embed.FS

// BootstrapConfig supplies the local daemon endpoint and auth token to the SPA.
type BootstrapConfig struct {
	HTTPURL    string      `json:"http_url"`
	AuthToken  string      `json:"auth_token"`
	InstanceID string      `json:"instance_id,omitempty"`
	Locale     i18n.Locale `json:"locale"`
	Mode       string      `json:"mode,omitempty"`
}

// Option configures optional SPA handler behavior.
type Option func(*handlerConfig)

type handlerConfig struct {
	bootstrap *BootstrapConfig
}

// WithBootstrap exposes GET /api/v1/bootstrap for standalone browser/PWA preview.
func WithBootstrap(cfg BootstrapConfig) Option {
	return func(c *handlerConfig) {
		copyCfg := cfg
		c.bootstrap = &copyCfg
	}
}

// Handler returns an http.Handler serving the embedded React SPA and its local
// Vite assets with a strict local Content-Security-Policy.
func Handler(locale i18n.Locale, opts ...Option) http.Handler {
	cfg := handlerConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic("embedded gui dist missing: " + err.Error())
	}
	fileServer := http.FileServer(http.FS(sub))
	indexBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		panic("embedded gui dist/index.html missing: " + err.Error())
	}

	normalizedLocale := i18n.Normalize(string(locale))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(
			"Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' http://127.0.0.1:* ws://127.0.0.1:* http://localhost:* ws://localhost:*",
		)

		if r.URL.Path == "/api/v1/bootstrap" {
			boot := BootstrapConfig{
				Locale: normalizedLocale,
				Mode:   "proxy",
			}
			if cfg.bootstrap != nil {
				boot = *cfg.bootstrap
				if boot.Locale == "" {
					boot.Locale = normalizedLocale
				}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(boot)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "index.html" {
			serveIndex(w, indexBytes)
			return
		}

		if info, statErr := fs.Stat(sub, cleanPath); statErr == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback for client routes (never mask missing static assets).
		if strings.HasPrefix(cleanPath, "assets/") {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, indexBytes)
	})
}

func serveIndex(w http.ResponseWriter, indexBytes []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}
