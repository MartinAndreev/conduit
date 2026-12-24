package pminfra

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

const (
	// maxPMResponseBytes bounds any single PM API HTTP response body (2 MiB).
	maxPMResponseBytes = 2 * 1024 * 1024
	// maxErrorMessageBytes caps redacted error excerpts returned to callers.
	maxErrorMessageBytes = 320
)

// readBoundedBody reads up to maxPMResponseBytes from r, reporting whether the
// payload exceeded the cap so callers never allocate unbounded memory.
func readBoundedBody(r io.Reader) ([]byte, bool, error) {
	if r == nil {
		return nil, false, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxPMResponseBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(raw) > maxPMResponseBytes {
		return raw[:maxPMResponseBytes], true, nil
	}
	return raw, false, nil
}

// redactShortMessage redacts sensitive secrets BEFORE truncating so truncation
// can never split a secret pattern and leak credentials across the boundary.
func redactShortMessage(raw string, extraSecrets ...string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := redaction.Policy{}.Redact(trimmed).Text
	for _, secret := range extraSecrets {
		if s := strings.TrimSpace(secret); len(s) >= 6 {
			cleaned = strings.ReplaceAll(cleaned, s, "[REDACTED]")
		}
	}
	if len(cleaned) <= maxErrorMessageBytes {
		return cleaned
	}
	return cleaned[:maxErrorMessageBytes] + "..."
}

// validateHTTPSOrLoopback validates an external API base URL, requiring HTTPS
// for remote hosts while allowing plain HTTP strictly on loopback addresses
// (127.0.0.1, ::1, localhost) for local contract tests.
func validateHTTPSOrLoopback(rawURL string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if trimmed == "" {
		return "", fmt.Errorf("provider base URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid provider base URL")
	}
	if u.User != nil {
		return "", fmt.Errorf("provider base URL must not embed credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	switch scheme {
	case "https":
		return trimmed, nil
	case "http":
		if host == "localhost" {
			return trimmed, nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return trimmed, nil
		}
		return "", fmt.Errorf("non-loopback provider base URL must use https")
	default:
		return "", fmt.Errorf("unsupported provider URL scheme %q", scheme)
	}
}
