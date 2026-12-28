package rules

import (
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestDecideAddress(t *testing.T) {
	for address, want := range map[string]string{
		"https://github.com/acme/tool":                     "https://github.com/acme/tool",
		" HTTPS://GitHub.com/Acme/Tool.git/ ":              "https://github.com/Acme/Tool.git",
		"https://git.example.com:8443/a/b":                 "https://git.example.com:8443/a/b",
		"ssh://git@example.com:2222/a/b.git":               "ssh://git@example.com:2222/a/b.git",
		"git@GitHub.com:acme/tool.git":                     "git@github.com:acme/tool.git",
		"":                                                 "",
		"github.com/acme/tool":                             "",
		"http://github.com/acme/tool":                      "",
		"git://github.com/acme/tool":                       "",
		"ext::sh -c id":                                    "",
		"fd::17":                                           "",
		"--upload-pack=touch /tmp/x":                       "",
		"https://-oProxyCommand=id/a":                      "",
		"ssh://-oProxyCommand=id/a":                        "",
		"ssh://-oProxyCommand=id@example.com/a":            "",
		"-oProxyCommand=id@example.com:a":                  "",
		"git@example.com:-a":                               "",
		"git@example.com:--upload-pack=id":                 "",
		"https://example.com":                              "",
		"https://example.com/":                             "",
		"https://example.com/a/../../b":                    "",
		"https://example.com/a?b=c":                        "",
		"https://example.com/a b":                          "",
		"https://example.com/a\nb":                         "",
		"https://example.com/a\u202eb":                     "",
		"file:///work/tool":                                "",
		"/work/tool":                                       "",
		"https://example.com/" + strings.Repeat("a", 5000): "",
	} {
		got := DecideAddress(address, false)
		wantKind := AddressRemote
		if want == "" {
			wantKind = AddressInvalid
		}
		if got.Kind != wantKind || got.Repository != want || got.Reason == "" {
			t.Errorf("%.80q: %+v, want %s %q", address, got, wantKind, want)
		}
	}
	for _, address := range []string{"https://user:secret@example.com/a", "https://token@example.com/a", "ssh://git:secret@example.com/a"} {
		if got := DecideAddress(address, true); got.Kind != AddressHasPassword || got.Repository != "" || strings.Contains(got.Reason, "secret") {
			t.Errorf("%q: %+v", address, got)
		}
	}
	if got := DecideAddress("file:///work/tool", true); got.Kind != AddressLocal || got.Repository != "file:///work/tool" {
		t.Errorf("a local repository in development: %+v", got)
	}
}

func commitOf(digit string) string { return strings.Repeat(digit, 40) }

func TestChooseRelease(t *testing.T) {
	tags := func(names ...string) (refs []plugins.RemoteRef) {
		for i, name := range names {
			refs = append(refs, plugins.RemoteRef{Name: name, Commit: commitOf(string("123456789"[i]))})
		}
		return refs
	}
	head := commitOf("a")
	for name, tc := range map[string]struct {
		tags   []plugins.RemoteRef
		wanted string
		kind   ReleaseKind
		want   plugins.Release
	}{
		"newest by number, not by text": {tags: tags("v1.9.0", "v1.10.0", "v1.2.0"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("2"), Tag: "v1.10.0"}},
		"stable before a pre-release":   {tags: tags("v2.0.0-beta.1", "1.0.0"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("2"), Tag: "1.0.0"}},
		"pre-release when nothing else": {tags: tags("v0.1.0-a", "v0.1.0-b"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("2"), Tag: "v0.1.0-b"}},
		"other tags are not versions":   {tags: tags("latest", "release-9", "--upload-pack=id", "v1"), kind: ReleaseFound, want: plugins.Release{Commit: head, Branch: "main"}},
		"tag without its v":             {tags: tags("v1.0.0", "v2.0.0"), wanted: "1.0.0", kind: ReleaseFound, want: plugins.Release{Commit: commitOf("1"), Tag: "v1.0.0"}},
		"any tag by name":               {tags: tags("latest"), wanted: "latest", kind: ReleaseFound, want: plugins.Release{Commit: commitOf("1"), Tag: "latest"}},
		"branch":                        {wanted: "next", kind: ReleaseFound, want: plugins.Release{Commit: commitOf("b"), Branch: "next"}},
		"commit of nobody":              {tags: tags("v1.0.0"), wanted: commitOf("c"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("c")}},
		"commit of a tag":               {tags: tags("latest", "v1.0.0"), wanted: commitOf("2"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("2"), Tag: "v1.0.0"}},
		"commit of a branch":            {wanted: commitOf("b"), kind: ReleaseFound, want: plugins.Release{Commit: commitOf("b"), Branch: "next"}},
		"commit of the default branch":  {wanted: head, kind: ReleaseFound, want: plugins.Release{Commit: head, Branch: "main"}},
		"unknown":                       {wanted: "9.9.9", kind: ReleaseUnknown},
		"option":                        {tags: tags("--upload-pack=id"), wanted: "--upload-pack=id", kind: ReleaseInvalidVersion},
		"refspec":                       {wanted: "main:refs/heads/x", kind: ReleaseInvalidVersion},
		"range":                         {wanted: "a..b", kind: ReleaseInvalidVersion},
	} {
		got := ChooseRelease(plugins.RemoteRefs{
			Head: head, DefaultBranch: "main", Tags: tc.tags,
			Branches: []plugins.RemoteRef{{Name: "next", Commit: commitOf("b")}},
		}, tc.wanted)
		if got.Kind != tc.kind || got.Release != tc.want || got.Reason == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := ChooseRelease(plugins.RemoteRefs{}, ""); got.Kind != ReleaseEmpty {
		t.Errorf("an empty repository: %+v", got)
	}
}

func TestDecideUpdate(t *testing.T) {
	installed := plugins.Origin{Commit: commitOf("1"), Tag: "v1.2.0"}
	for name, tc := range map[string]struct {
		latest plugins.Release
		want   UpdateKind
	}{
		"same commit":      {plugins.Release{Commit: commitOf("1"), Tag: "v1.3.0"}, UpdateIsCurrent},
		"newer tag":        {plugins.Release{Commit: commitOf("2"), Tag: "v1.3.0"}, UpdateIsNewer},
		"older tag":        {plugins.Release{Commit: commitOf("2"), Tag: "v1.1.0"}, UpdateIsCurrent},
		"tag that moved":   {plugins.Release{Commit: commitOf("2"), Tag: "v1.2.0"}, UpdateTagMoved},
		"tags disappeared": {plugins.Release{Commit: commitOf("2"), Branch: "main"}, UpdateIsNewer},
	} {
		if got := DecideUpdate(installed, tc.latest); got.Kind != tc.want || got.Reason == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestDecidePlacement(t *testing.T) {
	for _, tc := range []struct {
		installed, next plugins.ApprovalKind
		want            PlacementKind
	}{
		{plugins.ApprovalGranted, plugins.ApprovalGranted, PlaceNow},
		{plugins.ApprovalGranted, plugins.ApprovalNotRequired, PlaceNow},
		{plugins.ApprovalGranted, plugins.ApprovalRequired, PlaceAfterItsAllowed},
		{plugins.ApprovalNotRequired, plugins.ApprovalRequired, PlaceAfterItsAllowed},
		{plugins.ApprovalRequired, plugins.ApprovalRequired, PlaceNow},
	} {
		if got := DecidePlacement(tc.installed, tc.next); got.Kind != tc.want {
			t.Errorf("%s then %s: %+v", tc.installed, tc.next, got)
		}
	}
}

func TestCommitWithManyNamesTakesTheNewestVersion(t *testing.T) {
	same := func(names ...string) (refs []plugins.RemoteRef) {
		for _, name := range names {
			refs = append(refs, plugins.RemoteRef{Name: name, Commit: commitOf("1")})
		}
		return refs
	}
	refs := plugins.RemoteRefs{Tags: same("latest", "v1.0.0", "v1.1.0"), Branches: same("main")}
	if got := ChooseRelease(refs, commitOf("1")).Release.Tag; got != "v1.1.0" {
		t.Errorf("tag = %q", got)
	}
}

func TestDecideRemoval(t *testing.T) {
	for _, tc := range []struct {
		connections int
		byHuman     bool
		want        RemovalKind
	}{{0, false, RemovalAllowed}, {0, true, RemovalAllowed}, {1, true, RemovalAllowed}, {1, false, RemovalNeedsHuman}} {
		if got := DecideRemoval(tc.connections, tc.byHuman); got.Kind != tc.want || got.Reason == "" {
			t.Errorf("%d connections, by a person %t: %+v", tc.connections, tc.byHuman, got)
		}
	}
}

func TestFolderName(t *testing.T) {
	for id, want := range map[string]string{"acme.tool": "acme.tool", "con": "_con", "nul.tool": "_nul.tool", "console": "console"} {
		if got := FolderName(id); got != want {
			t.Errorf("%s: %s", id, got)
		}
	}
}
