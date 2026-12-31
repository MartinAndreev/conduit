//go:build unix

package lsp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lspinfra"
)

type staticRootResolver struct{ path string }

func (r staticRootResolver) ProjectCanonicalPath(_ context.Context, _ string) (string, bool, error) {
	return r.path, true, nil
}

func TestRealGoplsDiagnosticsCompletionDefinitionAndZeroLeakShutdown(t *testing.T) {
	home, _ := os.UserHomeDir()
	if _, ok := lspinfra.FindServerExecutable("gopls", home); !ok {
		t.Skip("gopls not installed on host")
	}

	wtDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wtDir, "go.mod"), []byte("module example.com/conduitlsp\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	brokenSrc := `package main

import "fmt"

func helper() string {
	return "ok"
}

func main() {
	fmt.Println(helper())
	_ = undefinedSymbolHere
}
`
	if err := os.WriteFile(filepath.Join(wtDir, "main.go"), []byte(brokenSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(Config{
		Roots: queries.WorktreeRootResolver{
			Projects: staticRootResolver{path: wtDir},
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Sync broken Go file -> expect real gopls compile diagnostic on undefinedSymbolHere.
	var foundDiag bool
	for attempt := 0; attempt < 5; attempt++ {
		res, err := svc.SyncDocument(ctx, SyncRequest{
			ProjectID:  "proj_1",
			RelPath:    "main.go",
			Content:    brokenSrc,
			WaitBudget: 2500 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("SyncDocument: %v", err)
		}
		if !res.Available || res.ProfileID != "gopls" {
			t.Fatalf("expected gopls available, got %+v", res)
		}
		for _, d := range res.Diagnostics {
			if strings.Contains(d.Message, "undefined") {
				foundDiag = true
				break
			}
		}
		if foundDiag {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if !foundDiag {
		t.Fatal("expected gopls compile diagnostic for undefinedSymbolHere")
	}

	// 2. Autocomplete on "fmt." -> expect Println.
	compSrc := `package main

import "fmt"

func helper() string { return "ok" }

func main() {
	fmt.
}
`
	items, err := svc.Complete(ctx, PositionRequest{
		ProjectID: "proj_1",
		RelPath:   "main.go",
		Content:   compSrc,
		Line:      7,
		Character: 5,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	foundPrintln := false
	for _, it := range items {
		if it.Label == "Println" {
			foundPrintln = true
			break
		}
	}
	if !foundPrintln {
		t.Fatalf("expected Println in gopls completion items, got %d items", len(items))
	}

	// 3. Go-to-definition on helper() call (line 9, char 14 in brokenSrc) -> resolves to main.go line 4.
	locs, err := svc.Definition(ctx, PositionRequest{
		ProjectID: "proj_1",
		RelPath:   "main.go",
		Content:   brokenSrc,
		Line:      9,
		Character: 14,
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) == 0 || locs[0].Path != "main.go" || locs[0].Range.Start.Line != 4 {
		t.Fatalf("expected definition at main.go:4, got %+v", locs)
	}

	// 4. Hover on fmt.Println -> returns real Go stdlib signature & docs (with pkg.go.dev link).
	hover, err := svc.Hover(ctx, PositionRequest{
		ProjectID: "proj_1",
		RelPath:   "main.go",
		Content:   brokenSrc,
		Line:      9,
		Character: 7,
	})
	if err != nil {
		t.Fatalf("Hover: %v", err)
	}
	if hover == nil || !strings.Contains(hover.Contents, "Println") {
		t.Fatalf("expected hover docs mentioning Println, got %+v", hover)
	}
	if hover.Definition != nil && !hover.Definition.External {
		t.Fatalf("expected stdlib fmt.Println not to resolve as local definition, got %+v", hover.Definition)
	}

	// 4b. Hover on local helper() -> attaches worktree-local definition & strips dead pkg.go.dev link.
	localHover, err := svc.Hover(ctx, PositionRequest{
		ProjectID: "proj_1",
		RelPath:   "main.go",
		Content:   brokenSrc,
		Line:      9,
		Character: 14,
	})
	if err != nil {
		t.Fatalf("Hover(local): %v", err)
	}
	if localHover == nil || localHover.Definition == nil || localHover.Definition.Path != "main.go" || localHover.Definition.Range.Start.Line != 4 {
		t.Fatalf("expected local hover definition at main.go:4, got %+v", localHover)
	}
	if strings.Contains(localHover.Contents, "pkg.go.dev/example.com/conduitlsp") {
		t.Fatalf("expected local pkg.go.dev link to be stripped, got %q", localHover.Contents)
	}

	// 5. SignatureHelp inside fmt.Println( -> returns Println(a ...any) + docs & parameter info.
	sigSrc := `package main

import "fmt"

func main() {
	fmt.Println(
}
`
	sig, err := svc.SignatureHelp(ctx, PositionRequest{
		ProjectID: "proj_1",
		RelPath:   "main.go",
		Content:   sigSrc,
		Line:      5,
		Character: 13,
	})
	if err != nil {
		t.Fatalf("SignatureHelp: %v", err)
	}
	if sig == nil || !strings.Contains(sig.Label, "Println") || len(sig.Parameters) == 0 {
		t.Fatalf("expected Println signature help with parameters, got %+v", sig)
	}

	// 6. Bounded Shutdown -> verify gopls PID is cleanly reaped with ESRCH (zero leaks).
	pids := svc.ActivePIDs()
	if len(pids) == 0 {
		t.Fatal("expected active gopls PID before shutdown")
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer shutCancel()
	if err := svc.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, pid := range pids {
		if err := syscall.Kill(-pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("expected gopls process group -%d reaped (ESRCH), got %v", pid, err)
		}
	}
}

func TestSyncDocumentSaysHowToInstallAMissingServer(t *testing.T) {
	home, wtDir := t.TempDir(), t.TempDir()
	profiles := `{"profiles":[{"id":"zls","name":"Zig (zls)","language_ids":["zig"],"extensions":[".zig"],` +
		`"command":"conduit-test-missing-zls","install_hint":"brew install zls"}]}`
	if err := os.MkdirAll(filepath.Join(home, ".conduit"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".conduit", "lsp-profiles.json"), []byte(profiles), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewService(Config{
		Roots:   queries.WorktreeRootResolver{Projects: staticRootResolver{path: wtDir}},
		HomeDir: func() (string, error) { return home, nil },
	})

	missing, err := svc.SyncDocument(t.Context(), SyncRequest{ProjectID: "p", RelPath: "main.zig"})
	if err != nil {
		t.Fatal(err)
	}
	if missing.Status != domain.ServerNotInstalled || missing.ProfileID != "zls" || missing.InstallHint != "brew install zls" {
		t.Fatalf("unexpected result for a missing server: %+v", missing)
	}

	unknown, err := svc.SyncDocument(t.Context(), SyncRequest{ProjectID: "p", RelPath: "notes.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Status != domain.ServerNoProfile || unknown.InstallHint != "" {
		t.Fatalf("unexpected result for a file without a server: %+v", unknown)
	}
}

func TestRealGoplsForgetsOldTextOfFilesThatChangedOnDisk(t *testing.T) {
	home, _ := os.UserHomeDir()
	if _, ok := lspinfra.FindServerExecutable("gopls", home); !ok {
		t.Skip("gopls not installed on host")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	user := "package shop\n\nvar a = total(1)\n"
	for name, content := range map[string]string{
		"go.mod": "module example.com/shop\n\ngo 1.22\n", "user.go": user, "price.go": "package shop\n\nfunc total(a int) int { return a }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(Config{Roots: queries.WorktreeRootResolver{Projects: staticRootResolver{path: root}}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	defer func() { _ = svc.Shutdown(context.Background()) }()
	sync := func(name, content string) int {
		t.Helper()
		res, err := svc.SyncDocument(ctx, SyncRequest{ProjectID: "p", RelPath: name, Content: content, WaitBudget: 3 * time.Second})
		if err != nil || !res.Available {
			t.Fatalf("sync %s: %+v, %v", name, res, err)
		}
		return len(res.Diagnostics)
	}

	// The user looks at price.go, where total has another name only in the editor, and closes it.
	sync("price.go", "package shop\n\nfunc sum(a int) int { return a }\n")
	if sync("user.go", user) == 0 {
		t.Fatal("want an error while the editor has another name")
	}
	if err := os.WriteFile(filepath.Join(root, "price.go"), []byte("package shop\n\nfunc total(a int) int { return a + 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); sync("user.go", user+"// typed\n") > 0; time.Sleep(300 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the error stays after price.go has changed on disk")
		}
	}
}

// An agent changes files while the server runs. A rename must not use the places of the old text.
func TestRealGoplsRenamesInFilesThatChangedOnDisk(t *testing.T) {
	home, _ := os.UserHomeDir()
	if _, ok := lspinfra.FindServerExecutable("gopls", home); !ok {
		t.Skip("gopls not installed on host")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	price := "package shop\n\nfunc total(a int) int { return a }\n"
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("price.go", price)
	write("opened.go", "package shop\n\nvar a = total(1)\n")
	write("draft.go", "package shop\n\nvar b = total(1)\n")
	write("never.go", "package shop\n\nvar c = total(1)\n")

	svc := NewService(Config{Roots: queries.WorktreeRootResolver{Projects: staticRootResolver{path: root}}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	defer func() { _ = svc.Shutdown(context.Background()) }()
	for name, text := range map[string]string{
		"opened.go": "package shop\n\nvar a = total(1)\n",
		"draft.go":  "package shop\n\n// A draft that the user has thrown away.\n\nvar b = total(1)\n",
		"price.go":  price,
	} {
		if res, err := svc.SyncDocument(ctx, SyncRequest{ProjectID: "p", RelPath: name, Content: text}); err != nil || !res.Available {
			t.Fatalf("sync %s: %+v, %v", name, res, err)
		}
	}

	write("opened.go", "package shop\n\n// An agent wrote this.\nvar other = 12345\nvar a = total(1)\n")
	write("never.go", "package shop\n\n// An agent wrote this.\nvar more = 12345\nvar c = total(1)\n")
	write("new.go", "package shop\n\nvar d = total(1)\n")

	res, err := svc.Rename(ctx, RenameRequest{ProjectID: "p", RelPath: "price.go", Content: price, Line: 2, Character: 6, NewName: "sum", Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesModified != 5 {
		t.Errorf("changed %d files, want 5", res.FilesModified)
	}
	for name, want := range map[string]string{
		"price.go":  "package shop\n\nfunc sum(a int) int { return a }\n",
		"opened.go": "package shop\n\n// An agent wrote this.\nvar other = 12345\nvar a = sum(1)\n",
		"draft.go":  "package shop\n\nvar b = sum(1)\n",
		"never.go":  "package shop\n\n// An agent wrote this.\nvar more = 12345\nvar c = sum(1)\n",
		"new.go":    "package shop\n\nvar d = sum(1)\n",
	} {
		if got, _ := os.ReadFile(filepath.Join(root, name)); string(got) != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
