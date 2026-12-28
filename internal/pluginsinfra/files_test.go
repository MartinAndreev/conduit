package pluginsinfra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPluginFilesGiveOnlyHashedContent(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "plugin.json"), `{"schema_version":2,"id":"acme.files","name":"Files","version":"1.0.0","execution":"sandboxed-ui",
		"contributes":{"panels":[{"id":"main","title":"Main","location":"center","kind":"html","entry":"a/index.html"}]}}`)
	writeTestFile(t, filepath.Join(dir, "a", "index.html"), "page")
	writeTestFile(t, filepath.Join(dir, "a", "b", "deep.js"), "deep")
	writeTestFile(t, filepath.Join(dir, ".git", "config"), "secret")
	for link, target := range map[string]string{"link.js": "a/b/deep.js", "folder": "a", "a/b/up": "../../a", "chain": "folder"} {
		if err := os.Symlink(filepath.FromSlash(target), filepath.Join(dir, filepath.FromSlash(link))); err != nil {
			t.Skip("no links here:", err)
		}
	}
	item, files, err := LoadPluginFiles(context.Background(), dir, plugins.SourceUserDir)
	if err != nil {
		t.Fatal(err)
	}
	if files.ContentHash() != item.ContentHash || item.ContentHash == "" {
		t.Fatal("the files have another hash than the plugin")
	}
	for name, want := range map[string]string{
		"a/index.html": "a/index.html", "link.js": "a/b/deep.js", "folder/b/deep.js": "a/b/deep.js", "chain/b/up/b/up/index.html": "a/index.html",
	} {
		if got, ok := files.Resolve(name); !ok || got != want {
			t.Errorf("%s leads to %q %v, want %s", name, got, ok, want)
		}
		if _, err := files.Read(name, 100); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "a", "folder", "missing", ".git/config", "../x", "/etc/passwd", "a/../a/index.html", "a//index.html", "A/index.html"} {
		if _, err := files.Read(name, 100); !errors.Is(err, ErrPluginFileMissing) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := files.Read("a/index.html", 3); !errors.Is(err, ErrPluginFileTooLarge) {
		t.Errorf("limit: %v", err)
	}

	writeTestFile(t, filepath.Join(dir, "a", "index.html"), "PAGE")
	if _, err := files.Read("a/index.html", 100); !errors.Is(err, ErrPluginFileChanged) {
		t.Errorf("changed: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside.js")
	writeTestFile(t, outside, "deep")
	target := filepath.Join(dir, "a", "b", "deep.js")
	if err := errors.Join(os.Remove(target), os.Symlink(outside, target)); err != nil {
		t.Fatal(err)
	}
	if raw, err := files.Read("a/b/deep.js", 100); err == nil {
		t.Errorf("a link out of the folder was followed: %s", raw)
	}
}

func TestPluginStorageLimitsAndIsolation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	storage := NewPluginStorage(dir)
	set := func(id, key, value string) error { return storage.Set(id, key, json.RawMessage(value)) }
	get := func(id, key string) string {
		t.Helper()
		value, err := storage.Get(id, key)
		if err != nil {
			t.Fatal(err)
		}
		return string(value)
	}
	if err := errors.Join(set("acme.a", "k", `"a"`), set("acme.b", "k", `"b"`), set("con", "k", "1")); err != nil {
		t.Fatal(err)
	}
	if get("acme.a", "k") != `"a"` || get("acme.b", "k") != `"b"` || get("acme.c", "k") != "null" {
		t.Fatal("plugins share values")
	}
	if reopened, err := NewPluginStorage(dir).Get("acme.a", "k"); err != nil || string(reopened) != `"a"` {
		t.Fatalf("after a restart: %s %v", reopened, err)
	}
	if err := set("acme.a", "k", " null "); err != nil || get("acme.a", "k") != "null" {
		t.Fatalf("null did not delete the key: %v", err)
	}

	big := `"` + strings.Repeat("x", maxStorageValueBytes-2) + `"`
	for name, err := range map[string]error{
		"empty key": set("acme.a", "", "1"),
		"long key":  set("acme.a", strings.Repeat("k", maxStorageKeyBytes+1), "1"),
		"big value": set("acme.a", "k", big+" "),
	} {
		if !errors.Is(err, ErrStorageLimit) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var err error
	for i := 0; err == nil && i < 100; i++ {
		err = set("acme.a", fmt.Sprint(i), big)
	}
	if !errors.Is(err, ErrStorageLimit) {
		t.Fatalf("no limit in total: %v", err)
	}
	if info, statErr := os.Stat(storage.file("acme.a")); statErr != nil || info.Size() > maxStorageBytes {
		t.Fatalf("file = %v %v", info, statErr)
	}
	if err := set("acme.a", "k", "not json"); err == nil {
		t.Fatal("broken JSON was stored")
	}

	if err := errors.Join(storage.Remove("acme.a"), storage.Remove("acme.a")); err != nil {
		t.Fatal(err)
	}
	if get("acme.a", "0") != "null" || get("acme.b", "k") != `"b"` {
		t.Fatal("remove deleted the wrong values")
	}
	if got := storage.file("../../x"); filepath.Dir(got) != dir {
		t.Fatalf("a strange id leaves the folder: %s", got)
	}

	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() { _ = set("acme.c", fmt.Sprint(i), "1") })
	}
	group.Wait()
	for i := range 20 {
		if get("acme.c", fmt.Sprint(i)) != "1" {
			t.Fatalf("value %d was lost", i)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".storage-*")); len(left) != 0 {
		t.Fatalf("temporary files stay: %v", left)
	}
}
