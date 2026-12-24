// Package rules owns pure, deterministic validation, viewport bounding, and
// redaction rules for Conduit's embedded CDP browser. It performs no I/O and
// acquires no locks.
package rules

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

const (
	DefaultViewportWidth  = 1280
	DefaultViewportHeight = 800
	MinViewportWidth      = 320
	MaxViewportWidth      = 3840
	MinViewportHeight     = 240
	MaxViewportHeight     = 2160
	MaxTabsPerProject     = 16
	MaxLogEntries         = 250
	MaxLogTextBytes       = 4096
)

// SensitiveHeaders lists HTTP header names (lower-case) whose values are always
// masked before telemetry leaves the browser adapter.
var sensitiveHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"set-cookie":          {},
	"x-api-key":           {},
	"x-auth-token":        {},
	"x-csrf-token":        {},
	"x-xsrf-token":        {},
	"x-session-token":     {},
	"api-key":             {},
	"apikey":              {},
}

// SensitiveQueryParams lists URL query parameter names whose values are masked.
var sensitiveQueryParams = map[string]struct{}{
	"token":         {},
	"access_token":  {},
	"refresh_token": {},
	"id_token":      {},
	"api_key":       {},
	"apikey":        {},
	"key":           {},
	"secret":        {},
	"password":      {},
	"passwd":        {},
	"auth":          {},
	"session":       {},
	"session_id":    {},
	"code":          {},
	"sig":           {},
	"signature":     {},
}

// NormalizeURL validates and normalizes a user or bot supplied URL.
// Empty input defaults to "about:blank". Bare hostnames/localhost get http://
// (for localhost/127.0.0.1/::1) or https://. Disallowed schemes (file://,
// javascript://, chrome://, data://) are rejected.
func NormalizeURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "about:blank") {
		return "about:blank", true
	}

	if !strings.Contains(trimmed, "://") {
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "javascript:") ||
			strings.HasPrefix(lower, "file:") ||
			strings.HasPrefix(lower, "chrome:") ||
			strings.HasPrefix(lower, "chrome-extension:") ||
			strings.HasPrefix(lower, "data:") ||
			strings.HasPrefix(lower, "view-source:") {
			return "", false
		}
		if strings.HasPrefix(lower, "localhost") ||
			strings.HasPrefix(lower, "127.0.0.1") ||
			strings.HasPrefix(lower, "[::1]") ||
			strings.HasPrefix(lower, "0.0.0.0") {
			trimmed = "http://" + trimmed
		} else {
			trimmed = "https://" + trimmed
		}
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", false
	}
	return u.String(), true
}

// ClampViewport enforces safe min/max viewport bounds, applying defaults when <= 0.
func ClampViewport(width, height int) (int, int) {
	if width <= 0 {
		width = DefaultViewportWidth
	}
	if height <= 0 {
		height = DefaultViewportHeight
	}
	if width < MinViewportWidth {
		width = MinViewportWidth
	}
	if width > MaxViewportWidth {
		width = MaxViewportWidth
	}
	if height < MinViewportHeight {
		height = MinViewportHeight
	}
	if height > MaxViewportHeight {
		height = MaxViewportHeight
	}
	return width, height
}

// RedactText runs Conduit's memory redaction policy plus caps text length.
func RedactText(text string, redactor redaction.Redactor) (string, int) {
	if len(text) > MaxLogTextBytes {
		text = text[:MaxLogTextBytes] + "...[truncated]"
	}
	if redactor == nil {
		redactor = redaction.Policy{}
	}
	res := redactor.Redact(text)
	count := 0
	for _, f := range res.Findings {
		count += f.Count
	}
	return res.Text, count
}

// RedactURL masks sensitive query parameter values and userinfo credentials.
// SummarizeDataURL compacts inline data: URIs (e.g. embedded PNG/SVG/WOFF2
// base64 payloads) to "<header>,[<N> bytes]" so they never flood browser logs
// or element snapshots.
func SummarizeDataURL(raw string) (string, bool) {
	if len(raw) < 5 || !strings.EqualFold(raw[:5], "data:") {
		return raw, false
	}
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return raw, false
	}
	header := raw[:comma]
	payloadLen := len(raw) - comma - 1
	if len(header) > 80 {
		header = header[:80]
	}
	return fmt.Sprintf("%s,[%d bytes]", header, payloadLen), true
}

func RedactURL(raw string, redactor redaction.Redactor) (string, int) {
	if raw == "" || raw == "about:blank" {
		return raw, 0
	}
	if compact, ok := SummarizeDataURL(raw); ok {
		return compact, 0
	}
	u, err := url.Parse(raw)
	if err != nil {
		return RedactText(raw, redactor)
	}
	redacted := 0
	if u.User != nil {
		u.User = url.User("[REDACTED]")
		redacted++
	}
	if u.RawQuery != "" {
		q := u.Query()
		changed := false
		for key, vals := range q {
			lower := strings.ToLower(key)
			if _, sensitive := sensitiveQueryParams[lower]; sensitive ||
				strings.Contains(lower, "token") ||
				strings.Contains(lower, "secret") ||
				strings.Contains(lower, "password") ||
				strings.Contains(lower, "apikey") ||
				strings.Contains(lower, "api_key") {
				for i := range vals {
					vals[i] = "[REDACTED]"
					redacted++
				}
				q[key] = vals
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	out, textCount := RedactText(u.String(), redactor)
	return out, redacted + textCount
}

// RedactHeaders returns a redacted copy of HTTP headers, masking Authorization,
// Cookie, Set-Cookie, API key, and token headers plus running secret detection.
func RedactHeaders(headers map[string]string, redactor redaction.Redactor) (map[string]string, int) {
	if len(headers) == 0 {
		return nil, 0
	}
	out := make(map[string]string, len(headers))
	total := 0
	for k, v := range headers {
		lower := strings.ToLower(strings.TrimSpace(k))
		if _, sensitive := sensitiveHeaders[lower]; sensitive ||
			strings.Contains(lower, "token") ||
			strings.Contains(lower, "secret") ||
			strings.Contains(lower, "cookie") ||
			strings.Contains(lower, "auth") ||
			strings.Contains(lower, "api-key") ||
			strings.Contains(lower, "apikey") {
			out[k] = "[REDACTED]"
			total++
			continue
		}
		clean, n := RedactText(v, redactor)
		out[k] = clean
		total += n
	}
	return out, total
}

// ProfileKey deterministically derives a filesystem-safe isolated profile key
// scoped to project (or project + thread when thread isolation is requested).
func ProfileKey(projectID, threadID string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		var b strings.Builder
		for _, r := range s {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	p := clean(projectID)
	if p == "" {
		p = "default"
	}
	t := clean(threadID)
	if t == "" {
		return p
	}
	return p + "_" + t
}
