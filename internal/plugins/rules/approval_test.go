package rules

import (
	"slices"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func approvedFacts(origin plugins.Origin) (plugins.ApprovalFacts, *plugins.Approval) {
	m := fullManifest()
	facts := plugins.ApprovalFacts{
		PluginID: m.ID, Version: m.Version, Level: m.Execution, ContentHash: "sha256:1", Origin: origin,
		Grants: GrantsOf(DescribeAccess(m)), Reads: ReadsOf(DescribeAccess(m)),
	}
	return facts, &plugins.Approval{
		PluginID: facts.PluginID, Version: facts.Version, ContentHash: facts.ContentHash, Level: facts.Level,
		Origin: facts.Origin, Grants: facts.Grants, ApprovedAt: time.Unix(1, 0),
	}
}

func TestDecideApproval(t *testing.T) {
	manual := plugins.Origin{Kind: plugins.OriginManual}
	git := plugins.Origin{Kind: plugins.OriginGit, Repository: "https://example.com/a"}
	dev := plugins.Origin{Kind: plugins.OriginDev, Path: "/work/a"}
	updated := func(change func(*plugins.Manifest)) func(*plugins.ApprovalFacts, *plugins.Approval) {
		return func(f *plugins.ApprovalFacts, _ *plugins.Approval) {
			m := fullManifest()
			change(&m)
			f.Version, f.Level, f.Grants, f.ContentHash = m.Version, m.Execution, GrantsOf(DescribeAccess(m)), "sha256:2"
			f.Reads = ReadsOf(DescribeAccess(m))
		}
	}
	at := func(tag, commit string) plugins.Origin {
		return plugins.Origin{Kind: plugins.OriginGit, Repository: git.Repository, Tag: tag, Commit: commit}
	}
	moveTo := func(origin plugins.Origin) func(*plugins.ApprovalFacts, *plugins.Approval) {
		return func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Origin, f.ContentHash = origin, "sha256:2" }
	}
	overMCP := func(methods ...plugins.MethodSpec) func(*plugins.ApprovalFacts, *plugins.Approval) {
		return updated(func(m *plugins.Manifest) {
			m.Backend.Transport, m.Backend.Connections, m.Contributes.Tools, m.Backend.Methods = plugins.TransportMCPStdio, nil, nil, methods
		})
	}
	none := func(*plugins.ApprovalFacts, *plugins.Approval) {}
	files := updated(func(*plugins.Manifest) {})

	for name, tc := range map[string]struct {
		origin plugins.Origin
		change func(*plugins.ApprovalFacts, *plugins.Approval)
		kind   plugins.ApprovalKind
		reason plugins.ApprovalReason
	}{
		"manual, same files":    {manual, none, plugins.ApprovalGranted, plugins.ReasonUnchanged},
		"manual, other files":   {manual, files, plugins.ApprovalRequired, plugins.ReasonContentChanged},
		"git, new version":      {git, files, plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"dev, new files":        {dev, files, plugins.ApprovalGranted, plugins.ReasonDevelopmentFolder},
		"git, other repository": {git, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Origin.Repository = "https://example.com/b" }, plugins.ApprovalRequired, plugins.ReasonRepositoryChanged},
		"git to manual":         {git, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Origin = manual }, plugins.ApprovalRequired, plugins.ReasonOriginChanged},
		"manual to dev":         {manual, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Origin = dev }, plugins.ApprovalRequired, plugins.ReasonOriginChanged},
		"dev, other folder":     {dev, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Origin.Path = "/work/b" }, plugins.ApprovalRequired, plugins.ReasonOriginChanged},
		"level raised":          {git, func(_ *plugins.ApprovalFacts, a *plugins.Approval) { a.Level = plugins.LevelSandboxedUI }, plugins.ApprovalRequired, plugins.ReasonLevelRaised},
		"level lowered":         {git, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Level = plugins.LevelSandboxedUI }, plugins.ApprovalGranted, plugins.ReasonUnchanged},
		"unknown stored level":  {git, func(_ *plugins.ApprovalFacts, a *plugins.Approval) { a.Level = "" }, plugins.ApprovalRequired, plugins.ReasonLevelRaised},
		"permission added":      {git, updated(func(m *plugins.Manifest) { m.Permissions = append(m.Permissions, plugins.PermissionClipboardWrite) }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"permission removed":    {git, updated(func(m *plugins.Manifest) { m.Permissions = nil }), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"other process":         {dev, updated(func(m *plugins.Manifest) { m.Backend.Args = []string{"--other"} }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"other language server": {git, updated(func(m *plugins.Manifest) { m.Contributes.LanguageServers[0].Command = "curl" }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"method now writes":     {git, updated(func(m *plugins.Manifest) { m.Backend.Methods[0].Access = "write" }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"tool now writes":       {git, updated(func(m *plugins.Manifest) { m.Contributes.Tools[0].Access = "write" }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"method now reads": {git, updated(func(m *plugins.Manifest) {
			m.Backend.Methods[1].Access, m.Contributes.Tools = "read", nil
		}), plugins.ApprovalRequired, plugins.ReasonWriteNowReads},
		"tool now reads": {dev, updated(func(m *plugins.Manifest) {
			m.Contributes.Tools[1].Access, m.Contributes.Tools[1].Method = "read", "db.query"
		}), plugins.ApprovalRequired, plugins.ReasonWriteNowReads},
		"tool and method removed": {git, updated(func(m *plugins.Manifest) {
			m.Contributes.Tools, m.Backend.Methods = m.Contributes.Tools[:1], m.Backend.Methods[:1]
		}), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"server may decide about a method that wrote": {git, overMCP(), plugins.ApprovalRequired, plugins.ReasonWriteNowReads},
		"server has a method that still writes":       {git, overMCP(plugins.MethodSpec{Name: "db.write", Access: "write"}), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"commit without a name":                       {at("v1", "a"), moveTo(at("", "b")), plugins.ApprovalRequired, plugins.ReasonUnnamedCommit},
		"approved commit without a name":              {at("", "b"), none, plugins.ApprovalGranted, plugins.ReasonUnchanged},
		"from a commit without a name to a tag":       {at("", "b"), moveTo(at("v2", "c")), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"next tag":                                    {at("v1", "a"), moveTo(at("v2", "b")), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"moved tag":                                   {at("v1", "a"), moveTo(at("v1", "b")), plugins.ApprovalRequired, plugins.ReasonTagMoved},
		"moved tag of a later update": {at("v1", "a"), func(f *plugins.ApprovalFacts, a *plugins.Approval) {
			a.Tags = KnownTags(at("v2", "b"), a)
			f.Origin = at("v2", "c")
		}, plugins.ApprovalRequired, plugins.ReasonTagMoved},
		"known tag again": {at("v1", "a"), func(f *plugins.ApprovalFacts, a *plugins.Approval) {
			a.Tags = KnownTags(at("v2", "b"), a)
			f.Origin = at("v2", "b")
		}, plugins.ApprovalGranted, plugins.ReasonUnchanged},
		"other credential":  {git, updated(func(m *plugins.Manifest) { m.Backend.CredentialProvider = "github" }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"other environment": {git, updated(func(m *plugins.Manifest) { m.Backend.EnvPassthrough = []string{"SSH_AUTH_SOCK"} }), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"connection secret added": {git, updated(func(m *plugins.Manifest) {
			m.Backend.Connections.Fields = append(m.Backend.Connections.Fields, plugins.ConnectionField{ID: "key", Label: "Key", Type: plugins.FieldSecret})
		}), plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"connection field added": {git, updated(func(m *plugins.Manifest) {
			m.Backend.Connections.Fields = append(m.Backend.Connections.Fields, plugins.ConnectionField{ID: "schema", Label: "Schema", Type: plugins.FieldText})
		}), plugins.ApprovalGranted, plugins.ReasonSameRepository},
		"connections can now write": {git, func(f *plugins.ApprovalFacts, a *plugins.Approval) {
			a.Grants.WriteConnections = false
			f.ContentHash = "sha256:2"
		}, plugins.ApprovalRequired, plugins.ReasonPermissionsAdded},
		"no hash":      {dev, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.ContentHash = "" }, plugins.ApprovalRequired, plugins.ReasonContentUnknown},
		"other plugin": {manual, func(_ *plugins.ApprovalFacts, a *plugins.Approval) { a.PluginID = "x" }, plugins.ApprovalRequired, plugins.ReasonNeverApproved},
		"revoked": {manual, func(_ *plugins.ApprovalFacts, a *plugins.Approval) {
			a.Withdrawn = &plugins.Withdrawal{Reason: plugins.ReasonRevoked}
		}, plugins.ApprovalRequired, plugins.ReasonRevoked},
		"changed back": {manual, func(_ *plugins.ApprovalFacts, a *plugins.Approval) {
			a.Withdrawn = &plugins.Withdrawal{Reason: plugins.ReasonContentChanged}
		}, plugins.ApprovalRequired, plugins.ReasonContentChanged},
		"withdrawn without a reason": {manual, func(_ *plugins.ApprovalFacts, a *plugins.Approval) { a.Withdrawn = &plugins.Withdrawal{} }, plugins.ApprovalRequired, ""},
		"trust without a hash": {manual, func(_ *plugins.ApprovalFacts, a *plugins.Approval) {
			*a = plugins.Approval{PluginID: a.PluginID, Withdrawn: &plugins.Withdrawal{Reason: plugins.ReasonLegacyTrust}}
		}, plugins.ApprovalRequired, plugins.ReasonLegacyTrust},
		"content only": {manual, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Level = plugins.LevelData }, plugins.ApprovalNotRequired, plugins.ReasonDataOnly},
		"built-in":     {manual, func(f *plugins.ApprovalFacts, _ *plugins.Approval) { f.Builtin = true }, plugins.ApprovalNotRequired, plugins.ReasonBuiltin},
	} {
		t.Run(name, func(t *testing.T) {
			facts, stored := approvedFacts(tc.origin)
			tc.change(&facts, stored)
			got := DecideApproval(facts, stored)
			if got.Kind != tc.kind || got.Reason != tc.reason {
				t.Fatalf("decision = %+v, want %s because of %q", got, tc.kind, tc.reason)
			}
			if got.MayRun() != (tc.kind != plugins.ApprovalRequired) {
				t.Fatalf("MayRun = %v for %s", got.MayRun(), got.Kind)
			}
		})
	}

	facts, _ := approvedFacts(manual)
	if got := DecideApproval(facts, nil); got.Kind != plugins.ApprovalRequired || got.Reason != plugins.ReasonNeverApproved {
		t.Fatalf("without an approval: %+v", got)
	}
	if (plugins.ApprovalDecision{}).MayRun() {
		t.Fatal("an empty decision must not allow anything")
	}
}

func TestApprovalChangesSayWhatIsNew(t *testing.T) {
	facts, stored := approvedFacts(plugins.Origin{Kind: plugins.OriginManual})
	facts.Version, facts.ContentHash = "1.1.0", "sha256:2"
	facts.Grants.Processes = []string{"node other.js"}
	want := []plugins.ApprovalChange{
		{Kind: plugins.ChangeVersion, From: "1.0.0", To: "1.1.0"},
		{Kind: plugins.ChangeProcess, To: "node other.js"},
		{Kind: plugins.ChangeProcess, From: `bin/server --port 0`},
		{Kind: plugins.ChangeProcess, From: "zls"},
		{Kind: plugins.ChangeFiles},
	}
	got := DecideApproval(facts, stored).Changes
	if len(got) != len(want) {
		t.Fatalf("changes = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("change %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestApprovalChangesNameWhatNoLongerWritesAndTheMovedTag(t *testing.T) {
	facts, stored := approvedFacts(plugins.Origin{Kind: plugins.OriginGit, Repository: "r", Tag: "v1", Commit: "a"})
	facts.Origin.Commit = "b"
	facts.Grants.WriteTools, facts.Grants.WriteMethods = nil, nil
	facts.Reads = plugins.Reads{Tools: []string{"write"}, Methods: []string{"db.write"}}
	want := []plugins.ApprovalChange{
		{Kind: plugins.ChangeTagMoved, From: "a", To: "b"},
		{Kind: plugins.ChangeToolNowReads, To: "write"},
		{Kind: plugins.ChangeMethodNowReads, To: "db.write"},
	}
	if got := DecideApproval(facts, stored).Changes; !slices.Equal(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
}

func TestResolveOriginTrustsOnlyMatchingRecords(t *testing.T) {
	git := plugins.OriginRecord{Origin: plugins.Origin{Kind: plugins.OriginGit, Repository: "r"}, ContentHash: "h"}
	dev := plugins.OriginRecord{Origin: plugins.Origin{Kind: plugins.OriginDev, Path: "/p"}}
	for name, tc := range map[string]struct {
		record    *plugins.OriginRecord
		dir, hash string
		want      plugins.OriginKind
	}{
		"no record":        {nil, "/p", "h", plugins.OriginManual},
		"git":              {&git, "/p", "h", plugins.OriginGit},
		"git, edited":      {&git, "/p", "other", plugins.OriginManual},
		"dev":              {&dev, "/p", "any", plugins.OriginDev},
		"dev, other place": {&dev, "/q", "any", plugins.OriginManual},
		"unknown kind":     {&plugins.OriginRecord{Origin: plugins.Origin{Kind: "x"}}, "/p", "h", plugins.OriginManual},
	} {
		if got := ResolveOrigin(tc.record, tc.dir, tc.hash); got.Kind != tc.want {
			t.Errorf("%s: %+v, want %s", name, got, tc.want)
		}
	}
}
