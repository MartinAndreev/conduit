package rules

import (
	"slices"
	"testing"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/testtemp"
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

func TestWhichServerGetsAFile(t *testing.T) {
	fromPlugin := func(id, language string, extensions ...string) lsp.Profile {
		return lsp.Profile{
			ID: id, Name: id, LanguageIDs: []string{language}, Extensions: extensions, Command: "x",
			Source: "plugin", Plugin: &lsp.PluginRef{ID: id},
		}
	}
	user := []lsp.Profile{
		{ID: "my-python", Name: "Mine", LanguageIDs: []string{"python"}, Extensions: []string{".py"}, Filenames: []string{"SConstruct"}, Command: "x", Source: "user"},
	}
	plugins := []lsp.Profile{
		fromPlugin("a", "template", ".tpl", ".rs"),
		fromPlugin("b", "blade", ".blade.tpl", ".tpl"),
		{ID: "gopls", Command: "x", Source: "plugin", Extensions: []string{".gox"}},
	}
	plugins[1].Filenames = []string{"Mini.tpl"}
	merged := MergeProfiles(user, DefaultProfiles(), plugins)
	for file, want := range map[string][2]string{
		"a.py":             {"my-python", "python"},
		"dir/SConstruct":   {"my-python", "python"},
		"sconstruct":       {},
		"main.rs":          {"rust-analyzer", "rust"},
		"a.TPL":            {"a", "template"},
		"x/page.blade.tpl": {"b", "blade"},
		"Mini.tpl":         {"b", "blade"},
		"a.gox":            {},
		"noextension":      {},
	} {
		p, language, ok := DecideProfileForFile(file, merged)
		if p.ID != want[0] || language != want[1] || ok != (want[0] != "") {
			t.Errorf("%s: got %q %q %v, want %v", file, p.ID, language, ok, want)
		}
	}

	overlaps := map[string][]lsp.FileOverlap{}
	for _, p := range merged {
		overlaps[p.ID] = DecideOverlaps(p, merged)
	}
	for id, want := range map[string][]lsp.FileOverlap{
		"my-python": nil,
		"pyright":   {{Files: ".py", ServerName: "Mine"}},
		"a":         {{Files: ".rs", ServerName: "Rust (rust-analyzer)"}},
		"b":         {{Files: ".tpl", ServerName: "a"}},
	} {
		if !slices.Equal(overlaps[id], want) {
			t.Errorf("overlaps of %s = %v, want %v", id, overlaps[id], want)
		}
	}
}

func TestDocumentURIContainment(t *testing.T) {
	root := testtemp.Abs("/repo/wt1")
	uri, _, ok := DecideDocumentURI(root, "internal/app/main.go")
	if !ok || uri != fileuri.FromPath(root)+"/internal/app/main.go" {
		t.Fatalf("unexpected uri: %q ok=%v", uri, ok)
	}
	if _, _, ok := DecideDocumentURI(root, "../../etc/passwd"); ok {
		t.Fatal("expected traversal path to be rejected")
	}
	rel, ext := DecideRelPathFromURI(root, fileuri.FromPath(root)+"/pkg/foo.go")
	if ext || rel != "pkg/foo.go" {
		t.Fatalf("expected internal rel path, got rel=%q ext=%v", rel, ext)
	}
	_, ext2 := DecideRelPathFromURI(root, fileuri.FromPath(testtemp.Abs("/usr/local/go/src/fmt/print.go")))
	if !ext2 {
		t.Fatal("expected stdlib URI to be marked external")
	}
}

func TestDecideServer(t *testing.T) {
	missing := lsp.Profile{ID: "zls", Command: "zls"}
	installed := lsp.Profile{ID: "zls", Command: "zls", Installed: true}
	cases := []struct {
		name    string
		profile lsp.Profile
		matched bool
		want    lsp.ServerStatus
	}{
		{"no profile", lsp.Profile{}, false, lsp.ServerNoProfile},
		{"missing program", missing, true, lsp.ServerNotInstalled},
		{"installed", installed, true, lsp.ServerReady},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideServer(tc.profile, tc.matched)
			if got.Kind != tc.want {
				t.Fatalf("got %q, want %q", got.Kind, tc.want)
			}
			if (got.Reason == "") != (got.Kind == lsp.ServerReady) {
				t.Fatalf("unexpected reason %q for %q", got.Reason, got.Kind)
			}
		})
	}
}

func TestBuiltinProfilesSayHowToInstallThem(t *testing.T) {
	for _, p := range DefaultProfiles() {
		if p.InstallHint == "" {
			t.Errorf("profile %q has no install hint", p.ID)
		}
	}
}
