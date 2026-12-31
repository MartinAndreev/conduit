package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/fileuri"
)

func TestResolveExistingLocalPath(t *testing.T) {
	dir := t.TempDir()
	spaced := filepath.Join(dir, "my notes.md")
	if err := os.WriteFile(spaced, []byte("# hi\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	got, err := resolveExistingLocalPath("file://" + filepath.ToSlash(dir) + "/my%20notes.md#L10-L20")
	if err != nil {
		t.Fatalf("expected valid file:// URL to resolve, got %v", err)
	}
	if got != spaced {
		t.Fatalf("expected %q, got %q", spaced, got)
	}

	if got, err := resolveExistingLocalPath(fileuri.FromPath(spaced)); err != nil || got != spaced {
		t.Fatalf("own address resolved to %q, %v; want %q", got, err, spaced)
	}

	gotDirect, err := resolveExistingLocalPath(spaced + "#L5")
	if err != nil {
		t.Fatalf("expected direct path with fragment to resolve, got %v", err)
	}
	if gotDirect != spaced {
		t.Fatalf("expected %q, got %q", spaced, gotDirect)
	}

	if _, err := resolveExistingLocalPath(""); err == nil {
		t.Fatal("expected error for empty path")
	}
	if _, err := resolveExistingLocalPath("relative/file.go"); err == nil {
		t.Fatal("expected error for relative path")
	}
	if _, err := resolveExistingLocalPath(filepath.Join(dir, "missing.go")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
