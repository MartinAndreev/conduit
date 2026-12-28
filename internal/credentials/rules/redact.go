package rules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const RedactedPlaceholder = "[REDACTED]"

var (
	providerIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,47}$`)

	// Common secret token patterns across supported Git hosts, PM providers, and LLM APIs.
	tokenPatterns = []*regexp.Regexp{
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{12,}`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{12,}\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\blin_api_[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\blin_oauth_[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\bATATT3x[A-Za-z0-9_=+-]{12,}\b`),
		regexp.MustCompile(`\bpk_[0-9]+_[A-Za-z0-9]{12,}\b`),
		regexp.MustCompile(`\bsk-(?:proj-|ant-)?[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`(?i)(authorization\s*[:=]\s*(?:bearer|basic|token)\s+)([^\s"';,]+)`),
		regexp.MustCompile(`(?i)((?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|client[_-]?secret|password|secret|token)\s*[:=]\s*["']?)([^\s"'&;,]{6,})`),
	}
)

// NormalizeProviderID validates and normalizes a credential provider identifier.
func NormalizeProviderID(raw string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !providerIDRe.MatchString(id) {
		return "", fmt.Errorf("invalid credential provider %q: must match %s", raw, providerIDRe.String())
	}
	return id, nil
}

// ValidateSecret checks that a secret is non-empty and free of control characters
// that could break OS Keychain CLI arguments or HTTP headers.
func ValidateSecret(secret string) error {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return errors.New("secret token is required")
	}
	if len(trimmed) < 6 {
		return errors.New("secret token is too short")
	}
	if len(trimmed) > 8192 {
		return errors.New("secret token exceeds maximum length")
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return errors.New("secret token must not contain control characters")
		}
	}
	return nil
}

// MaskSecret returns a non-reversible masked hint suitable for UI display.
// It never reveals the full token, even for short inputs.
func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= 8 {
		return "••••••••"
	}
	prefixLen := 4
	if strings.HasPrefix(s, "github_pat_") {
		prefixLen = 11
	} else if strings.HasPrefix(s, "lin_api_") {
		prefixLen = 8
	} else if strings.HasPrefix(s, "glpat-") {
		prefixLen = 6
	}
	if prefixLen >= len(runes)-4 {
		prefixLen = 2
	}
	return string(runes[:prefixLen]) + "••••" + string(runes[len(runes)-4:])
}

// RedactSecrets scrubs both known secret values and well-known token patterns
// from arbitrary log lines, stderr excerpts, or error strings.
func RedactSecrets(text string, knownSecrets ...string) string {
	if text == "" {
		return ""
	}
	out := text
	for _, secret := range knownSecrets {
		s := strings.TrimSpace(secret)
		if len(s) >= 4 {
			out = strings.ReplaceAll(out, s, RedactedPlaceholder)
		}
	}
	for _, re := range tokenPatterns {
		if re.NumSubexp() >= 2 {
			out = re.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
		} else {
			out = re.ReplaceAllString(out, RedactedPlaceholder)
		}
	}
	return out
}

// SanitizeError ensures an error message never exposes known secrets or token formats.
func SanitizeError(err error, knownSecrets ...string) error {
	if err == nil {
		return nil
	}
	msg := RedactSecrets(err.Error(), knownSecrets...)
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}
