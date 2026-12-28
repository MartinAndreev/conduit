package rules

import (
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestDecidePanelSession(t *testing.T) {
	live := PanelSessionFacts{PluginKnown: true, PluginEnabled: true, PluginMayRun: true, SameContent: true, Loaded: true, SinceOpened: 24 * time.Hour, SinceUsed: time.Hour}
	if got := DecidePanelSession(live); got.Kind != PanelSessionLive {
		t.Fatalf("a used session ended: %s", got.Reason)
	}
	for name, change := range map[string]func(*PanelSessionFacts){
		"removed":       func(f *PanelSessionFacts) { f.PluginKnown = false },
		"disabled":      func(f *PanelSessionFacts) { f.PluginEnabled = false },
		"not approved":  func(f *PanelSessionFacts) { f.PluginMayRun = false },
		"other content": func(f *PanelSessionFacts) { f.SameContent = false },
		"never loaded":  func(f *PanelSessionFacts) { f.Loaded = false },
		"idle":          func(f *PanelSessionFacts) { f.SinceUsed = PanelIdleLifetime + time.Second },
	} {
		facts := live
		change(&facts)
		if got := DecidePanelSession(facts); got.Kind != PanelSessionEnded || got.Reason == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestDecidePanelOpen(t *testing.T) {
	renderer := plugins.PanelView{ID: "model", Renderer: true, Extensions: []string{".glb", ".tar.gz"}}
	panel := plugins.PanelView{ID: "main"}
	for name, test := range map[string]struct {
		facts PanelOpenFacts
		want  PanelOpenKind
	}{
		"panel":                       {PanelOpenFacts{View: panel}, PanelOpenAllowed},
		"panel in a worktree":         {PanelOpenFacts{View: panel, ProjectID: "p", WorktreeID: "w"}, PanelOpenAllowed},
		"worktree without a project":  {PanelOpenFacts{View: panel, WorktreeID: "w"}, PanelOpenInvalid},
		"file with a panel":           {PanelOpenFacts{View: panel, ProjectID: "p", OpenedFile: "a.glb"}, PanelOpenInvalid},
		"file with a renderer":        {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "models/A.GLB"}, PanelOpenAllowed},
		"long extension":              {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "a.tar.gz"}, PanelOpenAllowed},
		"file without a project":      {PanelOpenFacts{View: renderer, OpenedFile: "a.glb"}, PanelOpenInvalid},
		"file of another type":        {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "notes.txt"}, PanelOpenWrongType},
		"extension only in a folder":  {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "a.glb/notes"}, PanelOpenWrongType},
		"file outside the project":    {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "../a.glb"}, PanelOpenInvalid},
		"absolute file":               {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: "/a.glb"}, PanelOpenInvalid},
		"file in .git":                {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: ".git/a.glb"}, PanelOpenProtected},
		"file in a folder with keys":  {PanelOpenFacts{View: renderer, ProjectID: "p", OpenedFile: ".ssh/a.glb"}, PanelOpenProtected},
		"renderer without extensions": {PanelOpenFacts{View: plugins.PanelView{Renderer: true}, ProjectID: "p", OpenedFile: "a.glb"}, PanelOpenWrongType},
	} {
		if got := DecidePanelOpen(test.facts); got.Kind != test.want {
			t.Errorf("%s: got %+v, want %s", name, got, test.want)
		}
	}
}

func TestDecidePanelCommand(t *testing.T) {
	all := []plugins.Permission{plugins.PermissionFilesRead, plugins.PermissionClipboardWrite, plugins.PermissionChatCompose}
	methods := []plugins.MethodSpec{{Name: "db.query", Access: plugins.AccessRead}}
	for name, test := range map[string]struct {
		facts PanelCommandFacts
		want  PanelCommandKind
	}{
		"read":                       {PanelCommandFacts{Command: "files.read", Permissions: all, HasProject: true, Path: "a"}, PanelCommandAllowed},
		"read without a project":     {PanelCommandFacts{Command: "files.read", Permissions: all, Path: "a"}, PanelCommandNeedsAProject},
		"read without permission":    {PanelCommandFacts{Command: "files.read", Permissions: all[1:], HasProject: true, Path: "a"}, PanelCommandNotPermitted},
		"read the opened file":       {PanelCommandFacts{Command: "files.read", HasProject: true, OpenedFile: "a.glb", Path: "a.glb"}, PanelCommandAllowed},
		"read next to it":            {PanelCommandFacts{Command: "files.read", HasProject: true, OpenedFile: "a.glb", Path: "b.glb"}, PanelCommandNotPermitted},
		"no path and no opened file": {PanelCommandFacts{Command: "files.read", HasProject: true}, PanelCommandNotPermitted},
		"clipboard":                  {PanelCommandFacts{Command: "clipboard.write", Permissions: all}, PanelCommandAllowed},
		"clipboard not permitted":    {PanelCommandFacts{Command: "clipboard.write", Permissions: all[:1]}, PanelCommandNotPermitted},
		"compose":                    {PanelCommandFacts{Command: "chat.compose", Permissions: all}, PanelCommandAllowed},
		"compose not permitted":      {PanelCommandFacts{Command: "chat.compose"}, PanelCommandNotPermitted},
		"declared method":            {PanelCommandFacts{Command: "backend.call", Methods: methods, Method: "db.query"}, PanelCommandAllowed},
		"other method":               {PanelCommandFacts{Command: "backend.call", Methods: methods, Permissions: all, Method: "db.drop"}, PanelCommandNotDeclared},
		"no backend":                 {PanelCommandFacts{Command: "backend.call", Method: "db.query"}, PanelCommandNotDeclared},
		"storage":                    {PanelCommandFacts{Command: "storage.set"}, PanelCommandAllowed},
		"unknown":                    {PanelCommandFacts{Command: "files.write", Permissions: all}, PanelCommandUnknown},
	} {
		if got := DecidePanelCommand(test.facts); got.Kind != test.want || got.Reason == "" {
			t.Errorf("%s: got %+v, want %s", name, got, test.want)
		}
	}
}

func TestDecideProjectFile(t *testing.T) {
	for want, paths := range map[ProjectFileKind][]string{
		ProjectFileAllowed: {
			"main.go", "src/app/page.tsx", ".github/workflows/ci.yml", ".env.example", ".env.sample", "id_rsa.pub", "docs/keys.md",
			"environment.ts", "monkey", ".gitignore",
		},
		ProjectFileInvalid: {
			"", ".", "/etc/passwd", "../x", "a/../../x", "a/../b", `a\b`, "C:/x", "a//b", "./a", "a/", "x\x00", "a\u202eb", "file.txt.", "file ", "a:stream",
		},
		ProjectFileProtected: {
			".git/config", "sub/.git/HEAD", ".GIT/config", "git~1/config", ".git", ".env", "app/.env", ".ENV", ".env.local", ".env.production",
			"prod.env", ".envrc", ".npmrc", ".netrc", ".ssh/config", "home/.aws/credentials", "certs/server.key", "certs/server.PEM", "id_ed25519",
			"credentials.json", "terraform.tfstate", ".\u017fsh/config",
		},
	} {
		for _, p := range paths {
			if got := DecideProjectFile(p); got.Kind != want {
				t.Errorf("%q: got %+v, want %s", p, got, want)
			}
		}
	}
}

func TestDecidePanelAsset(t *testing.T) {
	for _, p := range []string{"viewer.html", "lib/three.module.js", "models/duck.glb", "sub/plugin.json"} {
		if got := DecidePanelAsset(p); got.Kind != PanelAssetAllowed {
			t.Errorf("%q: %+v", p, got)
		}
	}
	for _, p := range []string{"", "plugin.json", "Plugin.JSON", ".env", "a/.hidden/x.js", ".git/config", "../x", "/etc/passwd", "a/../b", `a\b`, "a//b"} {
		if got := DecidePanelAsset(p); got.Kind != PanelAssetHidden {
			t.Errorf("%q is served: %+v", p, got)
		}
	}
}
