package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// withCORS wraps the API router so Wails WKWebView (wails://wails.localhost /
// http://wails.localhost) and loopback dev servers (http://localhost:*,
// http://127.0.0.1:*) can send authenticated Bearer API requests and preflight
// OPTIONS requests without opening non-loopback origins.
func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && s.isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-File-Name, X-Conduit-Actor")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAllowedOrigin(rawOrigin string) bool {
	u, err := url.Parse(rawOrigin)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" && scheme != "wails" {
		return false
	}
	host := strings.ToLower(u.Host)
	for _, pat := range s.originPatterns {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if p == host {
			return true
		}
		if strings.HasSuffix(p, ":*") {
			prefix := strings.TrimSuffix(p, ":*")
			if host == prefix || strings.HasPrefix(host, prefix+":") {
				return true
			}
		}
	}
	return false
}

// isHumanRequest accepts a request that the interface sent for an action of the
// user, from one of our own pages.
func (s *Server) isHumanRequest(r *http.Request) bool {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !s.isAllowedOrigin(origin) {
		return false
	}
	actor := plugins.ActorType(strings.ToLower(strings.TrimSpace(r.Header.Get("X-Conduit-Actor"))))
	return actor == plugins.ActorHuman
}
