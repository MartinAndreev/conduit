// Package rules owns pure, deterministic policy helpers for Conduit's
// declarative LSP profiles and URI/path containment. Zero I/O, zero locks.
package rules

import (
	"net/url"
	"path"
	"path/filepath"
	"slices"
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
			InstallHint: "go install golang.org/x/tools/gopls@latest",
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
			InstallHint: "npm install -g typescript-language-server typescript",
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
			InstallHint: "npm install -g pyright",
			Source:      "builtin",
		},
		{
			ID:          "rust-analyzer",
			Name:        "Rust (rust-analyzer)",
			LanguageIDs: []string{"rust"},
			Extensions:  []string{".rs"},
			Command:     "rust-analyzer",
			RootMarkers: []string{"Cargo.toml"},
			InstallHint: "rustup component add rust-analyzer",
			Source:      "builtin",
		},
		{
			ID:          "intelephense",
			Name:        "PHP (Intelephense)",
			LanguageIDs: []string{"php"},
			Extensions:  []string{".php", ".phtml"},
			Command:     "intelephense",
			Args:        []string{"--stdio"},
			RootMarkers: []string{"composer.json", ".git"},
			InstallHint: "npm install -g intelephense",
			Source:      "builtin",
		},
	}
}

// MergeProfiles joins groups of profiles, the most important group first. The
// first profile with an ID wins. The result keeps the order, which also decides
// which server gets a file.
func MergeProfiles(groups ...[]lsp.Profile) []lsp.Profile {
	var out []lsp.Profile
	seen := make(map[string]bool)
	for _, group := range groups {
		for _, p := range group {
			p.ID = strings.TrimSpace(p.ID)
			if p.ID == "" || strings.TrimSpace(p.Command) == "" || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	return out
}

// ServerDecision tells whether the server for a file can be started, and why not.
type ServerDecision struct {
	Kind   lsp.ServerStatus
	Reason string
}

// DecideServer checks the profile that matched a file.
func DecideServer(profile lsp.Profile, matched bool) ServerDecision {
	switch {
	case !matched:
		return ServerDecision{Kind: lsp.ServerNoProfile, Reason: "No LSP profile configured for this file"}
	case !profile.Installed:
		return ServerDecision{Kind: lsp.ServerNotInstalled, Reason: profile.Command + " is not installed on PATH"}
	default:
		return ServerDecision{Kind: lsp.ServerReady}
	}
}

// DecideProfileForFile selects the matching LSP profile and canonical LSP
// languageId for a relative file path. The first source with a match wins.
// Within a source it is a whole file name, then the longest extension, then
// the order of the profiles.
func DecideProfileForFile(relPath string, profiles []lsp.Profile) (lsp.Profile, string, bool) {
	name := path.Base(filepath.ToSlash(strings.TrimSpace(relPath)))
	var best lsp.Profile
	bestLength := 0
	for _, p := range profiles {
		if bestLength > 0 && p.Source != best.Source {
			break
		}
		if length := matchedLength(name, p); length > bestLength {
			best, bestLength = p, length
		}
	}
	if bestLength == 0 {
		return lsp.Profile{}, "", false
	}
	return best, languageIDForFile(name, best), true
}

// matchedLength says how much of a file name a profile matches. A whole name
// is never shorter than an extension.
func matchedLength(name string, p lsp.Profile) int {
	if slices.Contains(p.Filenames, name) {
		return len(name)
	}
	longest := 0
	for _, candidate := range p.Extensions {
		extension := strings.ToLower(strings.TrimSpace(candidate))
		if len(extension) > longest && strings.HasPrefix(extension, ".") && strings.HasSuffix(strings.ToLower(name), extension) {
			longest = len(extension)
		}
	}
	return longest
}

// DecideOverlaps lists the files of a profile that another server takes first.
func DecideOverlaps(profile lsp.Profile, profiles []lsp.Profile) []lsp.FileOverlap {
	var out []lsp.FileOverlap
	check := func(files, example string) {
		if winner, _, ok := DecideProfileForFile(example, profiles); ok && winner.ID != profile.ID {
			out = append(out, lsp.FileOverlap{Files: files, ServerName: winner.Name})
		}
	}
	for _, extension := range profile.Extensions {
		check(extension, "file"+extension)
	}
	for _, name := range profile.Filenames {
		check(name, name)
	}
	return out
}

// DecideProfileForFileWithContent matches by file name first and falls back to
// shebang/header inspection for extensionless executable scripts (e.g. PHP `console`).
func DecideProfileForFileWithContent(relPath, content string, profiles []lsp.Profile) (lsp.Profile, string, bool) {
	if p, lang, ok := DecideProfileForFile(relPath, profiles); ok {
		return p, lang, true
	}
	inferred := inferLanguageIDFromContent(content)
	if inferred == "" {
		return lsp.Profile{}, "", false
	}
	for _, p := range profiles {
		for _, lid := range p.LanguageIDs {
			if strings.EqualFold(strings.TrimSpace(lid), inferred) {
				return p, inferred, true
			}
		}
	}
	return lsp.Profile{}, "", false
}

func inferLanguageIDFromContent(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}
	lines := strings.SplitN(trimmed, "\n", 4)
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "#!") {
		lower := strings.ToLower(first)
		switch {
		case strings.Contains(lower, "php"):
			return "php"
		case strings.Contains(lower, "python"):
			return "python"
		case strings.Contains(lower, "node"), strings.Contains(lower, "deno"), strings.Contains(lower, "bun"):
			return "javascript"
		}
	}
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "<?php") || l == "<?" {
			return "php"
		}
	}
	return ""
}

func languageIDForFile(name string, p lsp.Profile) string {
	// A plugin names exactly one language for its files.
	if p.Plugin != nil && len(p.LanguageIDs) > 0 {
		return p.LanguageIDs[0]
	}
	ext := strings.ToLower(filepath.Ext(name))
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
	case ".php", ".phtml":
		return "php"
	default:
		if len(p.LanguageIDs) > 0 {
			return p.LanguageIDs[0]
		}
		if ext == "" {
			return strings.ToLower(name)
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
