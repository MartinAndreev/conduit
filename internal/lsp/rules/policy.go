// Package rules owns pure, deterministic policy helpers for Conduit's
// declarative LSP profiles and URI/path containment. Zero I/O, zero locks.
package rules

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lsp"
)

// DefaultProfiles returns the built-in declarative LSP profiles shipped by Conduit.
func DefaultProfiles() []lsp.Profile {
	return []lsp.Profile{
		{
			ID:          "gopls",
			Name:        "Go (gopls)",
			LanguageIDs: []string{"go"},
			Extensions:  []string{".go"},
			Command:     "gopls",
			Args:        []string{"serve"},
			RootMarkers: []string{"go.mod", "go.work"},
			Source:      "builtin",
		},
		{
			ID:          "typescript",
			Name:        "TypeScript / JavaScript",
			LanguageIDs: []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
			Extensions:  []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"},
			Command:     "typescript-language-server",
			Args:        []string{"--stdio"},
			RootMarkers: []string{"tsconfig.json", "package.json"},
			Source:      "builtin",
		},
		{
			ID:          "pyright",
			Name:        "Python (Pyright)",
			LanguageIDs: []string{"python"},
			Extensions:  []string{".py"},
			Command:     "pyright-langserver",
			Args:        []string{"--stdio"},
			RootMarkers: []string{"pyproject.toml", "requirements.txt"},
			Source:      "builtin",
		},
		{
			ID:          "rust-analyzer",
			Name:        "Rust (rust-analyzer)",
			LanguageIDs: []string{"rust"},
			Extensions:  []string{".rs"},
			Command:     "rust-analyzer",
			RootMarkers: []string{"Cargo.toml"},
			Source:      "builtin",
		},
	}
}

// MergeProfiles overlays declarative user/plugin profiles on top of defaults by ID.
func MergeProfiles(base []lsp.Profile, overrides ...[]lsp.Profile) []lsp.Profile {
	order := make([]string, 0, len(base))
	byID := make(map[string]lsp.Profile, len(base))
	add := func(p lsp.Profile) {
		id := strings.TrimSpace(p.ID)
		if id == "" || strings.TrimSpace(p.Command) == "" {
			return
		}
		p.ID = id
		if _, exists := byID[id]; !exists {
			order = append(order, id)
		}
		byID[id] = p
	}
	for _, p := range base {
		add(p)
	}
	for _, group := range overrides {
		for _, p := range group {
			add(p)
		}
	}
	out := make([]lsp.Profile, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

// DecideProfileForFile selects the matching LSP profile and canonical LSP
// languageId for a relative file path.
func DecideProfileForFile(relPath string, profiles []lsp.Profile) (lsp.Profile, string, bool) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(relPath)))
	if ext == "" {
		return lsp.Profile{}, "", false
	}
	for _, p := range profiles {
		for _, cand := range p.Extensions {
			if strings.EqualFold(strings.TrimSpace(cand), ext) {
				return p, languageIDForExt(ext, p), true
			}
		}
	}
	return lsp.Profile{}, "", false
}

func languageIDForExt(ext string, p lsp.Profile) string {
	switch ext {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	default:
		if len(p.LanguageIDs) > 0 {
			return p.LanguageIDs[0]
		}
		return strings.TrimPrefix(ext, ".")
	}
}

// DecideDocumentURI converts a worktree root + relative path into a file:// URI
// strictly contained inside worktreeRoot.
func DecideDocumentURI(worktreeRoot, relPath string) (uri string, absPath string, ok bool) {
	root := filepath.Clean(strings.TrimSpace(worktreeRoot))
	rel := strings.TrimSpace(relPath)
	if root == "" || !filepath.IsAbs(root) || rel == "" {
		return "", "", false
	}
	target := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	r, err := filepath.Rel(root, target)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(target)}
	return u.String(), target, true
}

// DecideRelPathFromURI resolves a file:// URI back to a worktree-relative path
// (returning external=true if the target lies outside worktreeRoot, e.g. stdlib).
func DecideRelPathFromURI(worktreeRoot, rawURI string) (relPath string, external bool) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || u.Scheme != "file" {
		return "", true
	}
	target := filepath.Clean(filepath.FromSlash(u.Path))
	root := filepath.Clean(strings.TrimSpace(worktreeRoot))
	if root == "" {
		return target, true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return target, true
	}
	return filepath.ToSlash(rel), false
}
