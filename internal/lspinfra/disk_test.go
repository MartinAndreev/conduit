package lspinfra

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/lsp"
)

func TestDiskChanges(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	profile := lsp.Profile{Extensions: []string{".go"}, RootMarkers: []string{"go.mod"}}
	for _, name := range []string{"go.mod", "same.go", "pkg/edited.go", "gone.go", "readme.md", ".git/x.go", "node_modules/y.go"} {
		write(name, "one")
	}
	before := listFiles(root, profile)
	if len(before) != 4 {
		t.Fatalf("got %v", before)
	}

	// The same size, only another time.
	write("pkg/edited.go", "two")
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(filepath.Join(root, "pkg/edited.go"), later, later); err != nil {
		t.Fatal(err)
	}
	write("new.go", "new")
	write("readme.md", "changed")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	got := diskChanges(before, listFiles(root, profile), filepath.ToSlash)
	want := []fileEvent{{"new.go", fileCreated}, {"pkg/edited.go", fileChanged}, {"gone.go", fileDeleted}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
