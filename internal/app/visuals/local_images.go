package visuals

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/visuals"
)

var (
	imgSrcAttrRe = regexp.MustCompile(`(?is)(<img\b[^>]*?\bsrc\s*=\s*)(?:"([^"]*)"|'([^']*)')`)
	cssURLRe     = regexp.MustCompile(`(?is)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)\s"']+))\s*\)`)
)

const unavailableImageSVGDataURI = "data:image/svg+xml;base64," +
	"PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIyNDAiIGhlaWdodD0iMTIwIiB2aWV3Qm94PSIwIDAgMjQwIDEyMCI+PHJlY3Qgd2lkdGg9IjI0MCIgaGVpZ2h0PSIxMjAiIHJ4PSI4IiBmaWxsPSIjMWEyMDJjIiBzdHJva2U9IiMzMzQxNTUiLz48dGV4dCB4PSIxMjAiIHk9IjY0IiB0ZXh0LWFuY2hvcj0ibWlkZGxlIiBmaWxsPSIjOTRhM2I4IiBmb250LWZhbWlseT0ic2Fucy1zZXJpZiIgZm9udC1zaXplPSIxMiI+SW1hZ2UgdW5hdmFpbGFibGU8L3RleHQ+PC9zdmc+"

type localImageState struct {
	workspaceReal string
	hasLocal      bool
	totalBytes    int
	imageCount    int
}

// InlineLocalImages scans html for local image references (<img src> and CSS
// url(...)), safely resolves them strictly inside workspaceDir (with symlink
// containment), and replaces them with base64 data URIs (or a safe placeholder
// SVG if missing/blocked/oversized). When any local image reference is seen,
// hasLocal is returned true so the frontend engages strict CSP isolation.
func InlineLocalImages(html string, workspaceDir string) (rewritten string, hasLocal bool) {
	st := &localImageState{}
	if strings.TrimSpace(workspaceDir) != "" {
		if resolved, err := filepath.EvalSymlinks(workspaceDir); err == nil {
			if abs, absErr := filepath.Abs(resolved); absErr == nil {
				st.workspaceReal = abs
			}
		}
	}

	out := imgSrcAttrRe.ReplaceAllStringFunc(html, func(match string) string {
		parts := imgSrcAttrRe.FindStringSubmatch(match)
		if len(parts) < 4 {
			return match
		}
		prefix := parts[1]
		raw := parts[2]
		quote := `"`
		if raw == "" && parts[3] != "" {
			raw = parts[3]
			quote = `'`
		}
		if !isLocalImageCandidate(raw) {
			return match
		}
		st.hasLocal = true
		dataURI := st.inlineOne(raw)
		return prefix + quote + dataURI + quote
	})

	out = cssURLRe.ReplaceAllStringFunc(out, func(match string) string {
		parts := cssURLRe.FindStringSubmatch(match)
		if len(parts) < 4 {
			return match
		}
		raw := parts[1]
		if raw == "" {
			raw = parts[2]
		}
		if raw == "" {
			raw = parts[3]
		}
		if !isLocalImageCandidate(raw) {
			return match
		}
		st.hasLocal = true
		dataURI := st.inlineOne(raw)
		return fmt.Sprintf(`url("%s")`, dataURI)
	})

	return out, st.hasLocal
}

func isLocalImageCandidate(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "http://"),
		strings.HasPrefix(lower, "https://"),
		strings.HasPrefix(lower, "data:"),
		strings.HasPrefix(lower, "blob:"),
		strings.HasPrefix(lower, "about:"),
		strings.HasPrefix(lower, "javascript:"),
		strings.HasPrefix(lower, "#"),
		strings.HasPrefix(lower, "//"):
		return false
	default:
		return true
	}
}

func (s *localImageState) inlineOne(raw string) string {
	if s.workspaceReal == "" || s.imageCount >= domain.MaxLocalImageCount {
		return unavailableImageSVGDataURI
	}
	targetPath, ok := resolveContainedPath(s.workspaceReal, raw)
	if !ok {
		return unavailableImageSVGDataURI
	}

	info, err := os.Stat(targetPath)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > domain.MaxLocalImageBytes {
		return unavailableImageSVGDataURI
	}
	if s.totalBytes+int(info.Size()) > domain.MaxTotalLocalImageBytes {
		return unavailableImageSVGDataURI
	}

	data, err := os.ReadFile(targetPath)
	if err != nil || len(data) == 0 || len(data) > domain.MaxLocalImageBytes {
		return unavailableImageSVGDataURI
	}
	mimeType, ok := detectAllowedImageMIME(targetPath, data)
	if !ok {
		return unavailableImageSVGDataURI
	}
	s.imageCount++
	s.totalBytes += len(data)
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func resolveContainedPath(workspaceReal, raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	if idx := strings.IndexAny(cleaned, "?#"); idx >= 0 {
		cleaned = cleaned[:idx]
	}
	if strings.HasPrefix(strings.ToLower(cleaned), "file://") {
		parsed, err := url.Parse(cleaned)
		if err != nil || (parsed.Host != "" && parsed.Host != "localhost") {
			return "", false
		}
		cleaned = parsed.Path
	} else {
		if unescaped, err := url.PathUnescape(cleaned); err == nil {
			cleaned = unescaped
		}
	}
	if cleaned == "" {
		return "", false
	}

	candidate := cleaned
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(workspaceReal, candidate)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	absResolved, err := filepath.Abs(resolved)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(workspaceReal, absResolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return absResolved, true
}

func detectAllowedImageMIME(path string, data []byte) (string, bool) {
	sniffed := http.DetectContentType(data)
	switch sniffed {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return sniffed, true
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		prefix := strings.ToLower(strings.TrimSpace(string(data[:min(len(data), 512)])))
		if strings.Contains(prefix, "<svg") {
			return "image/svg+xml", true
		}
	}
	return "", false
}
