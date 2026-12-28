package updatesinfra_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/MartinAndreev/conduit/internal/updatesinfra/updatestest"
)

func TestPrepare(t *testing.T) {
	name := rules.AssetName("2.0.0", runtime.GOOS, runtime.GOARCH)
	if name == "" {
		t.Skip("no release for this system")
	}
	running := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "1.0.0"})
	next := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "2.0.0"})
	pack := updatestest.Pack(t, next)
	text := func(value string) *string { return &value }

	for name, tc := range map[string]struct {
		change func(*testing.T, *updatestest.GitHub)
		want   updates.Problem
	}{
		"good":              {func(*testing.T, *updatestest.GitHub) {}, ""},
		"only the digest":   {func(_ *testing.T, g *updatestest.GitHub) { g.Checksums = text("") }, ""},
		"only the list":     {func(_ *testing.T, g *updatestest.GitHub) { g.Digest = text("") }, ""},
		"no checksum":       {func(_ *testing.T, g *updatestest.GitHub) { g.Digest, g.Checksums = text(""), text("") }, updates.ProblemChecksum},
		"checksums differ":  {func(_ *testing.T, g *updatestest.GitHub) { g.Digest = text("sha256:" + g.Sum()[1:] + "0") }, updates.ProblemChecksum},
		"other version":     {func(_ *testing.T, g *updatestest.GitHub) { g.Version = "3.0.0" }, updates.ProblemWrongProgram},
		"not a real packet": {func(_ *testing.T, g *updatestest.GitHub) { g.Package = []byte("junk") }, updates.ProblemBadPackage},
		"changed after signing": {func(t *testing.T, g *updatestest.GitHub) {
			if runtime.GOOS != "darwin" {
				t.Skip("only macOS checks signatures")
			}
			changed := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "2.0.0"})
			if err := os.WriteFile(filepath.Join(changed.Root, "Contents", "Resources", "extra"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			g.Package = updatestest.Pack(t, changed)
		}, updates.ProblemSignature},
		"other app": {func(t *testing.T, g *updatestest.GitHub) {
			if runtime.GOOS != "darwin" {
				t.Skip("only macOS has app identities")
			}
			other := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "2.0.0"})
			info := filepath.Join(other.Root, "Contents", "Info.plist")
			if out, err := exec.Command("/usr/bin/plutil", "-replace", "CFBundleIdentifier", "-string", "com.example.other", info).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			updatestest.Sign(t, other.Root)
			g.Package = updatestest.Pack(t, other)
		}, updates.ProblemWrongProgram},
		"other system": {func(t *testing.T, g *updatestest.GitHub) {
			other := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "2.0.0"})
			program := updatesinfra.WindowProgram(other)
			if err := os.WriteFile(program, []byte("#!/bin/sh\necho conduit 2.0.0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS == "darwin" {
				updatestest.Sign(t, other.Root)
			}
			g.Package = updatestest.Pack(t, other)
		}, updates.ProblemWrongProgram},
	} {
		t.Run(name, func(t *testing.T) {
			fake := updatestest.NewGitHub(t, "2.0.0", pack)
			tc.change(t, fake)
			github := updatesinfra.NewGitHub(fake.Transport)
			latest, err := github.Latest(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			area := updatesinfra.AreaOf(running)
			locked, err := area.Lock()
			if err != nil {
				t.Fatal(err)
			}
			defer locked.Discard()
			err = locked.Prepare(t.Context(), github, updatesinfra.Package{
				Installation: running, Release: latest.Release, From: "1.0.0",
				AssetName: rules.AssetName(latest.Release.Version, runtime.GOOS, runtime.GOARCH),
			}, func(updates.Phase, int64, int64) {})
			if tc.want != "" {
				if updates.ProblemOf(err) != tc.want {
					t.Fatalf("got %v, want %s", err, tc.want)
				}
				if _, err := area.ReadJournal(); err == nil {
					t.Fatal("there is a journal for a bad package")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			journal, err := area.ReadJournal()
			if err != nil {
				t.Fatal(err)
			}
			if err := (updatesinfra.Swapper{Area: area, Journal: journal}).CheckStaged(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
