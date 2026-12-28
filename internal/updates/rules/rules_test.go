package rules

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
)

func TestDecideOffer(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	release := func(version string, change func(*updates.Release)) updates.Release {
		r := updates.Release{Version: version, PublishedAt: now.Add(-2 * time.Hour), Assets: []updates.Asset{{Name: "package"}}}
		if change != nil {
			change(&r)
		}
		return r
	}
	for name, tc := range map[string]struct {
		current     string
		development bool
		release     updates.Release
		want        OfferKind
	}{
		"newer":                {"0.8.1", false, release("0.9.0", nil), OfferNewer},
		"two digits":           {"0.9.0", false, release("0.10.0", nil), OfferNewer},
		"same":                 {"0.8.1", false, release("0.8.1", nil), OfferNothing},
		"older":                {"0.9.0", false, release("0.8.1", nil), OfferNothing},
		"from a pre-release":   {"0.9.0-rc.1", false, release("0.9.0", nil), OfferNewer},
		"to a pre-release":     {"0.8.1", false, release("0.9.0-rc.1", nil), OfferNothing},
		"marked pre-release":   {"0.8.1", false, release("0.9.0", func(r *updates.Release) { r.Prerelease = true }), OfferNothing},
		"draft":                {"0.8.1", false, release("0.9.0", func(r *updates.Release) { r.Draft = true }), OfferNothing},
		"no release":           {"0.8.1", false, updates.Release{}, OfferNothing},
		"unknown current":      {"local", false, release("0.9.0", nil), OfferNothing},
		"build from source":    {"0.0.0-dev+abc", true, release("0.1.0", nil), OfferNewer},
		"package not there":    {"0.8.1", false, release("0.9.0", func(r *updates.Release) { r.Assets = nil }), OfferNewer},
		"package on its way":   {"0.8.1", false, release("0.9.0", func(r *updates.Release) { r.Assets, r.PublishedAt = nil, now }), OfferNotReadyYet},
		"just now and settled": {"0.8.1", false, release("0.9.0", func(r *updates.Release) { r.PublishedAt = now }), OfferNewer},
	} {
		got := DecideOffer(OfferFacts{Current: tc.current, Development: tc.development, Release: tc.release, AssetName: "package", Now: now})
		if got.Kind != tc.want || got.Reason == "" {
			t.Errorf("%s: got %+v, want %s", name, got, tc.want)
		}
	}
}

func TestBuildFromSourceHearsOnlyAboutNewerSource(t *testing.T) {
	commit := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		source, release time.Time
		want            OfferKind
	}{
		"newer release":   {commit, commit.Add(time.Second), OfferNewer},
		"the same commit": {commit, commit, OfferNothing},
		"newer source":    {commit, commit.Add(-time.Hour), OfferNothing},
		"unknown source":  {time.Time{}, commit, OfferNewer},
		"unknown release": {commit, time.Time{}, OfferNewer},
	} {
		got := DecideOffer(OfferFacts{Current: "0.0.0-dev", Development: true, SourceTime: tc.source, Release: updates.Release{Version: "0.8.1", SourceTime: tc.release}})
		if got.Kind != tc.want {
			t.Errorf("%s: got %+v, want %s", name, got, tc.want)
		}
	}
}

func TestDecideSelfUpdate(t *testing.T) {
	app := updates.Installation{Kind: updates.InstallMacApp, Root: "/Applications/Conduit.app"}
	good := SelfUpdateFacts{OS: "darwin", Installation: app, Writable: true, HasPackage: true, WindowOpen: true, CanOpenWindow: true}
	for name, tc := range map[string]struct {
		change func(*SelfUpdateFacts)
		want   updates.ManualReason
	}{
		"app":           {func(*SelfUpdateFacts) {}, ""},
		"source":        {func(f *SelfUpdateFacts) { f.Development = true }, updates.ManualSourceBuild},
		"cli":           {func(f *SelfUpdateFacts) { f.Installation.Kind = updates.InstallCLI }, updates.ManualCLIOnly},
		"unknown":       {func(f *SelfUpdateFacts) { f.Installation.Kind = updates.InstallUnknown }, updates.ManualUnknownLayout},
		"mac folder":    {func(f *SelfUpdateFacts) { f.Installation.Kind = updates.InstallFolder }, updates.ManualUnknownLayout},
		"linux folder":  {func(f *SelfUpdateFacts) { f.OS, f.Installation.Kind = "linux", updates.InstallFolder }, ""},
		"translocated":  {func(f *SelfUpdateFacts) { f.Installation.Root = "/private/var/x/AppTranslocation/y/d/Conduit.app" }, updates.ManualTranslocated},
		"disk image":    {func(f *SelfUpdateFacts) { f.Installation.Root, f.Writable = "/Volumes/Conduit/Conduit.app", false }, updates.ManualDiskImage},
		"external disk": {func(f *SelfUpdateFacts) { f.Installation.Root = "/Volumes/Work/Conduit.app" }, ""},
		"read-only":     {func(f *SelfUpdateFacts) { f.Writable = false }, updates.ManualNotWritable},
		"no package":    {func(f *SelfUpdateFacts) { f.HasPackage = false }, updates.ManualNoPackage},
		"no desktop":    {func(f *SelfUpdateFacts) { f.CanOpenWindow = false }, updates.ManualNoDesktop},
		"no window":     {func(f *SelfUpdateFacts) { f.CanOpenWindow, f.WindowOpen = false, false }, ""},
	} {
		facts := good
		tc.change(&facts)
		got := DecideSelfUpdate(facts)
		if got.Manual != tc.want || (got.Kind == SelfUpdateAllowed) != (tc.want == "") {
			t.Errorf("%s: got %+v, want %q", name, got, tc.want)
		}
	}
}

func TestDecideAddress(t *testing.T) {
	for address, want := range map[string]AddressKind{
		"https://api.github.com/repos":                           AddressAllowed,
		"https://github.com/a/b":                                 AddressAllowed,
		"https://objects.githubusercontent.com/x?sig=1":          AddressAllowed,
		"https://release-assets.githubusercontent.com:443/x":     AddressAllowed,
		"http://github.com/a/b":                                  AddressRefused,
		"https://github.com:8443/a":                              AddressRefused,
		"https://github.com.example.com/a":                       AddressRefused,
		"https://user@github.com/a":                              AddressRefused,
		"https://raw.githubusercontent.com/a":                    AddressRefused,
		"https://127.0.0.1/a":                                    AddressRefused,
		"file:///etc/passwd":                                     AddressRefused,
		"https://evil.example/https://release-assets.github.com": AddressRefused,
	} {
		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := DecideAddress(parsed); got.Kind != want {
			t.Errorf("%s: got %+v", address, got)
		}
	}
}

func TestDecideChecksum(t *testing.T) {
	one, two := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for name, tc := range map[string]struct {
		api, file, expected string
		want                ChecksumKind
	}{
		"both":      {one, strings.ToUpper(one), one, ChecksumKnown},
		"only api":  {one, "", one, ChecksumKnown},
		"only file": {"", two, two, ChecksumKnown},
		"none":      {"", "", "", ChecksumMissing},
		"differ":    {one, two, "", ChecksumDisagree},
		"other":     {"sha512:abc", one, "", ChecksumDisagree},
	} {
		if got := DecideChecksum(tc.api, tc.file); got.Kind != tc.want || got.Expected != tc.expected {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestDecideArchiveEntry(t *testing.T) {
	for _, tc := range []struct {
		facts EntryFacts
		want  EntryKind
	}{
		{EntryFacts{Name: "Conduit.app/Contents/", Type: EntryFolder}, EntryWrite},
		{EntryFacts{Name: "./conduit", Type: EntryFile}, EntryWrite},
		{EntryFacts{Name: "__MACOSX/._Conduit.app", Type: EntryFile}, EntrySkip},
		{EntryFacts{Name: "../conduit", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "a/../../conduit", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "a/../b", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "/etc/conduit", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: `..\conduit`, Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "C:conduit", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "conduit\x00.txt", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "", Type: EntryFile}, EntryRefused},
		{EntryFacts{Name: "pipe", Type: EntryOther}, EntryRefused},
		{EntryFacts{Name: "a/link", Type: EntryLink, LinkTarget: "b"}, EntryRefused},
		{EntryFacts{Name: "a/link", Type: EntryLink, LinkTarget: "../b", LinksAllowed: true}, EntryWrite},
		{EntryFacts{Name: "a/link", Type: EntryLink, LinkTarget: "../../b", LinksAllowed: true}, EntryRefused},
		{EntryFacts{Name: "a/link", Type: EntryLink, LinkTarget: "/etc", LinksAllowed: true}, EntryRefused},
		{EntryFacts{Name: "a/link", Type: EntryLink, LinksAllowed: true}, EntryRefused},
	} {
		if got := DecideArchiveEntry(tc.facts); got.Kind != tc.want {
			t.Errorf("%+v: got %+v", tc.facts, got)
		}
	}
}

func TestDecideRecovery(t *testing.T) {
	old, fresh, broken := FileFacts{Installed: FileOld, StagedIntact: true}, FileFacts{Installed: FileNew}, FileFacts{Installed: FileBroken}
	waiting := FileFacts{Installed: FileBroken, StagedIntact: true}
	lost := FileFacts{Installed: FileOld}
	files := func(all ...FileFacts) []FileFacts { return all }
	for name, tc := range map[string]struct {
		facts   RecoveryFacts
		want    RecoveryKind
		updated bool
	}{
		"prepared":                {RecoveryFacts{Phase: SwapPrepared, Files: files(old)}, RecoveryDiscard, false},
		"nothing changed":         {RecoveryFacts{Phase: SwapReplacing, Files: files(old, old)}, RecoveryDiscard, false},
		"nothing changed, no new": {RecoveryFacts{Phase: SwapReplacing, Files: files(lost, old)}, RecoveryDiscard, false},
		"all changed":             {RecoveryFacts{Phase: SwapReplacing, Files: files(fresh, fresh)}, RecoveryFinish, true},
		"half":                    {RecoveryFacts{Phase: SwapReplacing, Files: files(fresh, old)}, RecoveryFinish, true},
		"moved away":              {RecoveryFacts{Phase: SwapReplacing, Files: files(waiting, old)}, RecoveryFinish, true},
		"half, the rest is lost":  {RecoveryFacts{Phase: SwapReplacing, Files: files(fresh, lost)}, RecoveryUndo, false},
		"moved away and lost":     {RecoveryFacts{Phase: SwapReplacing, Files: files(broken, old)}, RecoveryUndo, false},

		"not confirmed, the daemon starts": {RecoveryFacts{Phase: SwapReplaced, Files: files(fresh), DaemonStarts: true}, RecoveryTry, true},
		"not confirmed, a window":          {RecoveryFacts{Phase: SwapReplaced, Files: files(fresh)}, RecoveryWait, false},
		"it failed once":                   {RecoveryFacts{Phase: SwapReplaced, Files: files(fresh), Tried: true, DaemonStarts: true}, RecoveryGoBack, false},
		"it failed once, a window":         {RecoveryFacts{Phase: SwapReplaced, Files: files(fresh), Tried: true}, RecoveryGoBack, false},
		"it came up":                       {RecoveryFacts{Phase: SwapReplaced, Files: files(fresh), Started: true, Tried: true, DaemonStarts: true}, RecoveryDiscard, true},
		"the old one by hand":              {RecoveryFacts{Phase: SwapReplaced, Files: files(old), DaemonStarts: true}, RecoveryGoBack, false},
		"another one by hand":              {RecoveryFacts{Phase: SwapReplaced, Files: files(broken), Tried: true, DaemonStarts: true}, RecoveryTry, true},

		"on the way back":       {RecoveryFacts{Phase: SwapRestoring, Files: files(fresh), Started: true}, RecoveryGoBack, false},
		"a phase of the future": {RecoveryFacts{Phase: "folding", Files: files(fresh), DaemonStarts: true}, RecoveryWait, false},
	} {
		if got := DecideRecovery(tc.facts); got.Kind != tc.want || got.Updated != tc.updated || got.Reason == "" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestDecideLeftovers(t *testing.T) {
	for phase, want := range map[SwapPhase]LeftoversKind{
		SwapPrepared: LeftoversDelete, SwapReplacing: LeftoversNeeded, SwapReplaced: LeftoversNeeded, SwapRestoring: LeftoversNeeded, "folding": LeftoversNeeded,
	} {
		if got := DecideLeftovers(true, phase); got.Kind != want {
			t.Errorf("%s: got %+v", phase, got)
		}
	}
	if got := DecideLeftovers(false, ""); got.Kind != LeftoversDelete {
		t.Errorf("no journal: got %+v", got)
	}
}

func TestAssetName(t *testing.T) {
	for _, tc := range [][3]string{
		{"darwin", "arm64", "Conduit-0.8.1-darwin-arm64.zip"}, {"darwin", "amd64", "Conduit-0.8.1-darwin-amd64.zip"},
		{"windows", "amd64", "Conduit-0.8.1-windows-amd64.zip"}, {"linux", "amd64", "Conduit-0.8.1-linux-amd64.tar.gz"},
		{"linux", "arm64", ""}, {"windows", "arm64", ""}, {"freebsd", "amd64", ""},
	} {
		if got := AssetName("0.8.1", tc[0], tc[1]); got != tc[2] {
			t.Errorf("%s/%s: %q", tc[0], tc[1], got)
		}
	}
}
