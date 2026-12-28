package rules

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/lsp"
)

func TestProfileMatchingAndMerge(t *testing.T) {
	custom := []lsp.Profile{
		{
			ID:          "zig-zls",
			Name:        "Zig (zls)",
			LanguageIDs: []string{"zig"},
			Extensions:  []string{".zig"},
			Command:     "zls",
			Source:      "user",
		},
	}
	merged := MergeProfiles(DefaultProfiles(), custom)

	p, lang, ok := DecideProfileForFile("cmd/conduit/main.go", merged)
	if !ok || p.ID != "gopls" || lang != "go" {
		t.Fatalf("expected gopls/go, got %+v lang=%q ok=%v", p, lang, ok)
	}
	p2, lang2, ok2 := DecideProfileForFile("src/main.zig", merged)
	if !ok2 || p2.ID != "zig-zls" || lang2 != "zig" {
		t.Fatalf("expected custom zig profile, got %+v lang=%q ok=%v", p2, lang2, ok2)
	}
}

func TestDocumentURIContainment(t *testing.T) {
	uri, _, ok := DecideDocumentURI("/repo/wt1", "internal/app/main.go")
	if !ok || uri != "file:///repo/wt1/internal/app/main.go" {
		t.Fatalf("unexpected uri: %q ok=%v", uri, ok)
	}
	if _, _, ok := DecideDocumentURI("/repo/wt1", "../../etc/passwd"); ok {
		t.Fatal("expected traversal path to be rejected")
	}
	rel, ext := DecideRelPathFromURI("/repo/wt1", "file:///repo/wt1/pkg/foo.go")
	if ext || rel != "pkg/foo.go" {
		t.Fatalf("expected internal rel path, got rel=%q ext=%v", rel, ext)
	}
	_, ext2 := DecideRelPathFromURI("/repo/wt1", "file:///usr/local/go/src/fmt/print.go")
	if !ext2 {
		t.Fatal("expected stdlib URI to be marked external")
	}
}
