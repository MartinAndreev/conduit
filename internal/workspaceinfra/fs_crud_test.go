package workspaceinfra

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/workspace"
)

func TestFSAdapter_CRUDAndConflictGuard(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	fs := FSAdapter{}

	// Create directory and nested file.
	dirEntry, err := fs.CreateEntry(ctx, root, "src/utils", true, "")
	if err != nil {
		t.Fatalf("CreateEntry dir failed: %v", err)
	}
	if dirEntry.Kind != workspace.EntryDir || dirEntry.Path != "src/utils" {
		t.Fatalf("unexpected dir entry: %+v", dirEntry)
	}

	fileEntry, err := fs.CreateEntry(ctx, root, "src/utils/math.go", false, "package utils\n\nfunc Add(a, b int) int { return a + b }\n")
	if err != nil {
		t.Fatalf("CreateEntry file failed: %v", err)
	}
	if fileEntry.Kind != workspace.EntryFile || fileEntry.Path != "src/utils/math.go" {
		t.Fatalf("unexpected file entry: %+v", fileEntry)
	}

	// Duplicate create returns ErrAlreadyExists.
	if _, err := fs.CreateEntry(ctx, root, "src/utils/math.go", false, "dup"); !errors.Is(err, workspace.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}

	// Path traversal & .git denied.
	if _, err := fs.CreateEntry(ctx, root, "../escape.txt", false, "bad"); !errors.Is(err, workspace.ErrPathDenied) {
		t.Fatalf("expected ErrPathDenied for escape, got %v", err)
	}
	if _, err := fs.CreateEntry(ctx, root, ".git/evil", false, "bad"); !errors.Is(err, workspace.ErrPathDenied) {
		t.Fatalf("expected ErrPathDenied for .git, got %v", err)
	}

	// Read returns non-empty sha256 ContentHash.
	fc, err := fs.ReadFile(ctx, root, "src/utils/math.go")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if fc.ContentHash == "" {
		t.Fatalf("expected ContentHash to be populated")
	}

	// Checked save with matching hash succeeds and updates hash.
	saved, err := fs.WriteFileChecked(ctx, root, "src/utils/math.go", "package utils\n\nfunc Add(a, b int) int { return a + b + 1 }\n", fc.ContentHash)
	if err != nil {
		t.Fatalf("WriteFileChecked with matching hash failed: %v", err)
	}
	if saved.ContentHash == "" || saved.ContentHash == fc.ContentHash {
		t.Fatalf("expected updated ContentHash, got %q", saved.ContentHash)
	}

	// Checked save with stale hash returns *FileConflictError carrying latest disk content.
	_, err = fs.WriteFileChecked(ctx, root, "src/utils/math.go", "stale overwrite", fc.ContentHash)
	var conflictErr *workspace.FileConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected *FileConflictError, got %v", err)
	}
	if conflictErr.Current.ContentHash != saved.ContentHash {
		t.Fatalf("conflict current hash mismatch: got %q want %q", conflictErr.Current.ContentHash, saved.ContentHash)
	}

	// Rename file to new nested location.
	renamed, err := fs.RenameEntry(ctx, root, "src/utils/math.go", "src/core/calc.go")
	if err != nil {
		t.Fatalf("RenameEntry failed: %v", err)
	}
	if renamed.Path != "src/core/calc.go" || renamed.Name != "calc.go" {
		t.Fatalf("unexpected renamed entry: %+v", renamed)
	}
	if _, err := os.Stat(filepath.Join(root, "src/utils/math.go")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old path should be removed after rename")
	}

	// Delete file & directory.
	if err := fs.DeleteEntry(ctx, root, "src/core/calc.go"); err != nil {
		t.Fatalf("DeleteEntry file failed: %v", err)
	}
	if err := fs.DeleteEntry(ctx, root, "src/core/calc.go"); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
	if err := fs.DeleteEntry(ctx, root, "src"); err != nil {
		t.Fatalf("DeleteEntry dir failed: %v", err)
	}
}

func TestFSAdapter_IndexSearchAndReplace(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	fs := FSAdapter{}

	_, _ = fs.CreateEntry(ctx, root, "a.go", false, "package main\nvar Foo = 1\nvar foobar = 2\n")
	_, _ = fs.CreateEntry(ctx, root, "sub/b.ts", false, "export const Foo = 'hello';\nexport const foo = 'world';\n")
	_, _ = fs.CreateEntry(ctx, root, "node_modules/pkg/index.js", false, "const Foo = 99;\n")

	idx, err := fs.ListFileIndex(ctx, root, 100)
	if err != nil {
		t.Fatalf("ListFileIndex failed: %v", err)
	}
	if len(idx.Files) != 2 || idx.Files[0] != "a.go" || idx.Files[1] != "sub/b.ts" {
		t.Fatalf("unexpected file index: %+v", idx.Files)
	}

	// Case-sensitive + whole word search only finds exact "Foo".
	sr, err := fs.SearchFilesWithOptions(ctx, root, "Foo", workspace.SearchOptions{
		CaseSensitive: true,
		WholeWord:     true,
		IncludeGlob:   "*.go,*.ts",
	})
	if err != nil {
		t.Fatalf("SearchFilesWithOptions failed: %v", err)
	}
	if len(sr.Matches) != 2 {
		t.Fatalf("expected 2 matches for case-sensitive whole-word Foo, got %+v", sr.Matches)
	}

	// Exclude glob filters out .ts.
	sr2, err := fs.SearchFilesWithOptions(ctx, root, "Foo", workspace.SearchOptions{
		CaseSensitive: true,
		ExcludeGlob:   "*.ts",
	})
	if err != nil {
		t.Fatalf("SearchFilesWithOptions exclude failed: %v", err)
	}
	if len(sr2.Matches) != 1 || sr2.Matches[0].Path != "a.go" {
		t.Fatalf("expected only a.go match, got %+v", sr2.Matches)
	}

	// Replace across files with whole-word + case-sensitive.
	rep, err := fs.ReplaceInFiles(ctx, root, "Foo", "Bar", workspace.SearchOptions{
		CaseSensitive: true,
		WholeWord:     true,
	}, nil)
	if err != nil {
		t.Fatalf("ReplaceInFiles failed: %v", err)
	}
	if rep.FilesModified != 2 || rep.Replacements != 2 {
		t.Fatalf("unexpected replace result: %+v", rep)
	}
	afterA, _ := fs.ReadFile(ctx, root, "a.go")
	if afterA.Content != "package main\nvar Bar = 1\nvar foobar = 2\n" {
		t.Fatalf("unexpected a.go content after replace: %q", afterA.Content)
	}
}

func TestGitAdapter_DiscardTrackedAndUntracked(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@conduit.local")
	runGit("config", "user.name", "Test")

	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "tracked.txt")
	runGit("commit", "-m", "init")

	// Modify tracked file and create untracked file.
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	git := GitDiffAdapter{}
	if err := git.Discard(ctx, root, []string{"tracked.txt", "untracked.txt"}, false); err != nil {
		t.Fatalf("Discard failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, "tracked.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original\n" {
		t.Fatalf("tracked.txt not reverted: got %q", string(data))
	}
	if _, err := os.Stat(filepath.Join(root, "untracked.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("untracked.txt should have been deleted on discard")
	}
}
