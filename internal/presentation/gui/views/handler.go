// Package views serves the embedded React + shadcn/ui Workbench SPA built by
// Vite into dist/. Business logic stays strictly in the Go daemon.
package views

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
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
	bootstrapFn    func() BootstrapConfig
	serveGuardAddr string
}

// WithServeGuard restricts /api/v1/* (including /api/v1/bootstrap and proxied
// requests) strictly to same-origin requests targeting the configured loopback
// serve address, blocking DNS rebinding and cross-site browser access in
// `conduit-gui --serve` preview mode.
func WithServeGuard(listenAddr string) Option {
	return func(c *handlerConfig) {
		c.serveGuardAddr = strings.TrimSpace(listenAddr)
	}
}

// WithBootstrap exposes a static BootstrapConfig at GET /api/v1/bootstrap and
// proxies /api/v1/* HTTP requests to the configured local daemon.
func WithBootstrap(cfg BootstrapConfig) Option {
	copyCfg := cfg
	return func(c *handlerConfig) {
		c.bootstrapFn = func() BootstrapConfig { return copyCfg }
	}
}

// WithBootstrapFunc dynamically resolves BootstrapConfig on every request so
// Wails and --serve always pick up daemon restarts or late daemon startup.
func WithBootstrapFunc(fn func() BootstrapConfig) Option {
	return func(c *handlerConfig) {
		c.bootstrapFn = fn
	}
}

// Handler returns an http.Handler serving the embedded React SPA and its local
// Vite assets with a strict local Content-Security-Policy, plus a same-origin
// reverse proxy for /api/v1/* to the local Conduit daemon (avoiding WKWebView
// custom-scheme CORS/Origin:null issues).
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

	resolveBoot := func() BootstrapConfig {
		boot := BootstrapConfig{
			Locale: normalizedLocale,
			Mode:   "proxy",
		}
		if cfg.bootstrapFn != nil {
			boot = cfg.bootstrapFn()
			if boot.Locale == "" {
				boot.Locale = normalizedLocale
			}
		}
		return boot
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(
			"Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; manifest-src 'self'; worker-src 'self'; connect-src 'self' wails://wails.localhost http://127.0.0.1:* ws://127.0.0.1:* http://localhost:* ws://localhost:* http: ws: https: wss:",
		)

		if r.URL.Path == "/api/v1/bootstrap" {
			if cfg.serveGuardAddr != "" && !allowServeAPIRequest(r, cfg.serveGuardAddr) {
				http.Error(w, "forbidden: cross-origin or invalid host in --serve preview mode", http.StatusForbidden)
				return
			}
			boot := resolveBoot()
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(boot)
			return
		}

		// Same-origin HTTP proxy to the local Conduit daemon so WKWebView
		// (wails://wails.localhost) never hits cross-scheme Origin:null CORS errors.
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if cfg.serveGuardAddr != "" && !allowServeAPIRequest(r, cfg.serveGuardAddr) {
				http.Error(w, "forbidden: cross-origin or invalid host in --serve preview mode", http.StatusForbidden)
				return
			}
			proxyToDaemon(w, r, resolveBoot())
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "index.html" {
			serveIndex(w, indexBytes)
			return
		}

		if info, statErr := fs.Stat(sub, cleanPath); statErr == nil && !info.IsDir() {
			applyStaticHeaders(w, cleanPath)
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback for client routes (never mask missing static assets or PWA files).
		if isStaticAssetPath(cleanPath) {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, indexBytes)
	})
}

func proxyToDaemon(w http.ResponseWriter, r *http.Request, boot BootstrapConfig) {
	if strings.TrimSpace(boot.HTTPURL) == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"code":    "daemon_unavailable",
				"message": "Conduit daemon is not running (~/.conduit/daemon.json not found)",
			},
		})
		return
	}
	target, err := url.Parse(boot.HTTPURL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		http.Error(w, "invalid daemon URL", http.StatusBadGateway)
		return
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = target.Host
		req.Header.Del("Origin")
		if boot.AuthToken != "" && req.Header.Get("Authorization") == "" {
			req.Header.Set("Authorization", "Bearer "+boot.AuthToken)
		}
	}
	proxy.ErrorHandler = func(rw http.ResponseWriter, _ *http.Request, proxyErr error) {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(rw).Encode(map[string]any{
			"error": map[string]string{
				"code":    "daemon_unreachable",
				"message": proxyErr.Error(),
			},
		})
	}
	proxy.ServeHTTP(w, r)
}

func serveIndex(w http.ResponseWriter, indexBytes []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func applyStaticHeaders(w http.ResponseWriter, cleanPath string) {
	switch {
	case strings.HasPrefix(cleanPath, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case cleanPath == "manifest.webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
	case cleanPath == "sw.js" || strings.HasSuffix(cleanPath, ".png") || strings.HasSuffix(cleanPath, ".svg") || strings.HasSuffix(cleanPath, ".ico"):
		w.Header().Set("Cache-Control", "no-cache")
	}
}

func isStaticAssetPath(cleanPath string) bool {
	if strings.HasPrefix(cleanPath, "assets/") {
		return true
	}
	ext := strings.ToLower(path.Ext(cleanPath))
	switch ext {
	case ".js", ".mjs", ".css", ".map", ".png", ".jpg", ".jpeg", ".webp", ".svg", ".ico", ".webmanifest", ".json", ".woff", ".woff2":
		return true
	default:
		return false
	}
}

func allowServeAPIRequest(r *http.Request, serveAddr string) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	_, expectedPort, err := net.SplitHostPort(serveAddr)
	if err != nil {
		return false
	}
	isAllowedLoopbackHostPort := func(hostPort string) bool {
		h, p, err := net.SplitHostPort(strings.TrimSpace(hostPort))
		if err != nil {
			return false
		}
		if p != expectedPort {
			return false
		}
		hl := strings.ToLower(h)
		return hl == "127.0.0.1" || hl == "localhost" || hl == "::1"
	}
	if !isAllowedLoopbackHostPort(r.Host) {
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return false
		}
		if !isAllowedLoopbackHostPort(u.Host) {
			return false
		}
	}
	return true
}
