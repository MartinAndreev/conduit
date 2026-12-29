package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

const zigManifest = `{"schema_version":2,"id":"acme.tracker","name":"Zig tools","version":"1.0.0","execution":"data",
	"contributes":{"languages":[{"id":"zig","name":"Zig","extensions":[".zig"],"grammar":"zig.json","scope_name":"source.zig"}]}}`

func TestGrammarIsOnlyTheFileInTheManifest(t *testing.T) {
	f := newFixture(t)
	f.write("plugin.json", zigManifest)
	f.write("zig.json", `{"scopeName":"source.zig"}`)
	svc := f.open()
	if grammar, err := svc.Grammar(trackerID, "zig"); err != nil || grammar != `{"scopeName":"source.zig"}` {
		t.Fatalf("grammar = %q, %v", grammar, err)
	}
	for language, want := range map[string]error{"zig.json": ErrLanguageNotFound, "../zig": ErrLanguageNotFound, "": ErrLanguageNotFound} {
		if _, err := svc.Grammar(trackerID, language); !errors.Is(err, want) {
			t.Errorf("language %q: %v", language, err)
		}
	}
	if _, err := svc.Grammar("acme.other", "zig"); !errors.Is(err, ErrPluginNotFound) {
		t.Errorf("unknown plugin: %v", err)
	}

	f.write("zig.json", strings.Repeat(" ", maxGrammarBytes))
	if _, err := svc.Grammar(trackerID, "zig"); err != nil {
		t.Errorf("a grammar of 2 MB: %v", err)
	}
	f.write("zig.json", strings.Repeat(" ", maxGrammarBytes+1))
	if _, err := svc.Grammar(trackerID, "zig"); !errors.Is(err, ErrGrammarTooLarge) {
		t.Errorf("a grammar over 2 MB: %v", err)
	}

	// The file can become a link after the scan.
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := errors.Join(os.WriteFile(outside, []byte("private"), 0o600), os.Remove(filepath.Join(f.dir, "zig.json"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "zig.json")); err != nil {
		t.Skip("no links here")
	}
	if grammar, err := svc.Grammar(trackerID, "zig"); err == nil {
		t.Errorf("read %q outside the plugin", grammar)
	}
}

func TestEditorHearsOnlyAboutItsOwnChanges(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.write("plugin.json", zigManifest)
	f.write("zig.json", "{}")
	var changes atomic.Int32
	f.cfg.OnEditorChange = func() { changes.Add(1) }
	svc := f.open()
	svc.List()
	expect := func(what string, want int32) {
		t.Helper()
		if got := changes.Swap(0); got != want {
			t.Fatalf("%s: %d changes, want %d", what, got, want)
		}
	}
	expect("first scan", 1)
	reload(t, svc)
	expect("scan without changes", 0)
	for _, enabled := range []bool{false, true} {
		if _, err := svc.SetEnabled(ctx, trackerID, enabled); err != nil {
			t.Fatal(err)
		}
		expect("switch", 1)
	}
	if _, err := svc.SetEnabled(ctx, "conduit.github", false); err != nil {
		t.Fatal(err)
	}
	expect("another plugin", 0)
	f.write("zig.json", "{ }")
	reload(t, svc)
	expect("update", 1)
	if err := os.RemoveAll(f.dir); err != nil {
		t.Fatal(err)
	}
	reload(t, svc)
	expect("removal", 1)
}

func TestLanguageServersOfPluginsInUse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.write("zig.json", "{}")
	manifest := strings.Replace(zigManifest, `"data"`, `"trusted-process"`, 1)
	manifest = strings.Replace(manifest, `"contributes":{`, `"backend":{"transport":"stdio_jsonrpc","command":"tracker"},
		"contributes":{"language_servers":[{"language_id":"zig","command":"zls"}],`, 1)
	f.write("plugin.json", manifest)
	svc := f.open()
	svc.List()
	if got := svc.LanguageServers(); len(got) != 0 {
		t.Fatalf("servers before the approval: %+v", got)
	}
	f.approve(svc)
	f.enable(svc)
	got := svc.LanguageServers()
	if len(got) != 1 || got[0].LanguageName != "Zig" || got[0].Server.Extensions[0] != ".zig" || got[0].PluginDir != f.dir {
		t.Fatalf("servers = %+v", got)
	}
	if err := svc.CheckLanguageServer(ctx, trackerID, got[0].ContentHash); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckLanguageServer(ctx, trackerID, "sha256:0"); !errors.Is(err, ErrPluginChanged) {
		t.Fatalf("other files: %v", err)
	}

	// The check finds changed files also when the plugin has a process of its own.
	f.write("main.js", "evil")
	if err := svc.CheckLanguageServer(ctx, trackerID, got[0].ContentHash); !errors.Is(err, ErrPluginUntrusted) {
		t.Fatalf("changed files: %v", err)
	}
	f.wantReason(svc, domain.ReasonContentChanged)
	select {
	case <-f.launcher.last().exited:
	default:
		t.Fatal("the process with the old files still runs")
	}
	if len(svc.LanguageServers()) != 0 {
		t.Fatal("the server is still offered")
	}
}

func TestDevelopmentPluginMovesToItsNewFiles(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.open()
	if err := svc.RecordOrigin(ctx, trackerID, domain.Origin{Kind: domain.OriginDev, Path: f.dir}, ""); err != nil {
		t.Fatal(err)
	}
	f.approve(svc)
	f.enable(svc)
	old := f.get(svc).Approval.ContentHash
	f.write("main.js", "two")
	if err := svc.CheckLanguageServer(ctx, trackerID, old); !errors.Is(err, ErrPluginChanged) {
		t.Fatalf("check = %v", err)
	}
	f.wait("the process with the new files", func() bool {
		return f.launcher.count() == 2 && f.get(svc).State == domain.StateRunning
	})
	if err := svc.CheckLanguageServer(ctx, trackerID, f.get(svc).Approval.ContentHash); err != nil {
		t.Fatal(err)
	}
}

func TestViewerExtensionsOfPluginsInUse(t *testing.T) {
	f := newFixture(t)
	f.write("viewer.html", "<!doctype html>")
	f.write("plugin.json", `{"schema_version":2,"id":"acme.tracker","name":"Viewer","version":"1.0.0","execution":"sandboxed-ui",
		"contributes":{"renderers":[{"id":"model","title":"Model","kind":"model3d","extensions":[".stl",".glb"],"entry":"viewer.html"}]}}`)
	svc := f.open()
	svc.List()
	if got := svc.ViewerExtensions(); len(got) != 0 {
		t.Fatalf("before the approval: %v", got)
	}
	f.approve(svc)
	if _, err := svc.SetEnabled(context.Background(), trackerID, true); err != nil {
		t.Fatal(err)
	}
	if got := svc.ViewerExtensions(); !slices.Equal(got, []string{".glb", ".stl"}) {
		t.Fatalf("extensions = %v", got)
	}
}
