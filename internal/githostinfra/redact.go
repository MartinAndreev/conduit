package githostinfra

import (
	"net/url"
	"strings"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

// redactThenTail redacts secrets across the entire bounded payload FIRST so
// credentials straddling the tail truncation boundary can never lose their
// key/prefix context and leak into excerpts.
func redactThenTail(red redaction.Redactor, raw string, maxBytes int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if red == nil {
		red = redaction.Policy{}
	}
	redacted := red.Redact(trimmed).Text
	if maxBytes > 0 && len(redacted) > maxBytes {
		redacted = "...(truncated)\n" + redacted[len(redacted)-maxBytes:]
	}
	return redacted
}

// redactShortMessage redacts secrets across raw BEFORE capping length.
func redactShortMessage(red redaction.Redactor, raw string, maxBytes int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if red == nil {
		red = redaction.Policy{}
	}
	redacted := red.Redact(trimmed).Text
	if maxBytes > 0 && len(redacted) > maxBytes {
		redacted = redacted[:maxBytes]
	}
	return redacted
}

// sanitizeRemoteURL strips userinfo (embedded credentials), query parameters,
// and fragments from a Git remote URL before it can appear in DTOs or errors.
func sanitizeRemoteURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return "[redacted-remote-url]"
		}
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		return u.String()
	}
	if strings.HasPrefix(trimmed, "git@") {
		return trimmed
	}
	if atIdx := strings.IndexByte(trimmed, '@'); atIdx >= 0 {
		return trimmed[atIdx+1:]
	}
	return trimmed
}
