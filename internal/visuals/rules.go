package visuals

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// ValidationKind classifies the outcome of ValidateCreateInput.
type ValidationKind string

const (
	ValidationValid   ValidationKind = "valid"
	ValidationInvalid ValidationKind = "invalid"
)

// ValidationDecision is the typed rule outcome for inline visual creation.
type ValidationDecision struct {
	Kind   ValidationKind
	Code   string
	Reason string
	// NormalizedTitle and NormalizedKind carry canonical values when Valid.
	NormalizedTitle string
	NormalizedKind  Kind
}

var (
	validIDPattern   = regexp.MustCompile(`^vis_[a-f0-9]{16,32}$`)
	hrefAttrPattern  = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	validKinds       = []Kind{KindHTML, KindChart, KindDiagram, KindGallery, KindTable, KindMockup}
)

// ValidKind reports whether k is a recognized visual kind.
func ValidKind(k Kind) bool {
	return slices.Contains(validKinds, k)
}

// IsValidID reports whether id matches the canonical visual identifier format.
func IsValidID(id string) bool {
	return validIDPattern.MatchString(strings.TrimSpace(id))
}

// ValidateCreateInput validates inline visual inputs purely without I/O.
func ValidateCreateInput(in CreateInput) ValidationDecision {
	title := sanitizeSingleLine(in.Title)
	if title == "" {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "missing_title",
			Reason: "visual title is required",
		}
	}
	if utf8.RuneCountInString(title) > MaxTitleLength {
		title = truncateRunes(title, MaxTitleLength)
	}

	kind := Kind(strings.ToLower(strings.TrimSpace(string(in.Kind))))
	if kind == "" {
		kind = KindHTML
	}
	if !ValidKind(kind) {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "invalid_kind",
			Reason: fmt.Sprintf("unsupported visual kind %q (expected html, chart, diagram, gallery, table, or mockup)", in.Kind),
		}
	}

	if strings.TrimSpace(in.HTML) == "" {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "missing_html",
			Reason: "visual html content must not be empty",
		}
	}
	if !utf8.ValidString(in.HTML) {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "invalid_utf8",
			Reason: "visual html must be valid UTF-8",
		}
	}
	if strings.IndexByte(in.HTML, 0) >= 0 {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "invalid_nul_byte",
			Reason: "visual html must not contain NUL bytes",
		}
	}
	if len(in.HTML) > MaxHTMLBytes {
		return ValidationDecision{
			Kind:   ValidationInvalid,
			Code:   "html_too_large",
			Reason: fmt.Sprintf("visual html exceeds %d byte limit (%d bytes)", MaxHTMLBytes, len(in.HTML)),
		}
	}

	return ValidationDecision{
		Kind:            ValidationValid,
		Code:            "valid",
		Reason:          "visual input is valid",
		NormalizedTitle: title,
		NormalizedKind:  kind,
	}
}

// FormatDirective builds the standalone Markdown directive line embedded in chat
// messages to render an inline visual card.
func FormatDirective(id, title string) string {
	cleanID := strings.TrimSpace(id)
	cleanTitle := sanitizeSingleLine(title)
	if utf8.RuneCountInString(cleanTitle) > MaxTitleLength {
		cleanTitle = truncateRunes(cleanTitle, MaxTitleLength)
	}
	escapedTitle := strings.ReplaceAll(cleanTitle, `\`, `\\`)
	escapedTitle = strings.ReplaceAll(escapedTitle, `"`, `\"`)
	return fmt.Sprintf(`::conduit-visual{id="%s" title="%s"}`, cleanID, escapedTitle)
}

// ExtractStaticHTTPURLs returns a deduplicated list of normalized http(s) hrefs
// present in static <a href="..."> elements of html. Used in strict local-image
// isolation mode so the host only opens links that existed in the static markup.
func ExtractStaticHTTPURLs(html string) []string {
	matches := hrefAttrPattern.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		if raw == "" {
			raw = m[3]
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			continue
		}
		scheme := strings.ToLower(parsed.Scheme)
		if (scheme != "http" && scheme != "https") || parsed.Host == "" {
			continue
		}
		normalized := parsed.String()
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	return out
}

func sanitizeSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
