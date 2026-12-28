package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestReleaseVersionWins(t *testing.T) {
	version = "1.2.3"
	t.Cleanup(func() { version = "" })
	if got := Version(); got != "1.2.3" {
		t.Fatalf("Version() = %q, want the release version", got)
	}
}

func TestDevelopmentVersion(t *testing.T) {
	for name, fixture := range map[string]struct {
		settings []debug.BuildSetting
		expected string
	}{
		"no source control": {nil, "0.0.0-dev"},
		"clean commit":      {[]debug.BuildSetting{{Key: "vcs.revision", Value: "bc8b060f6e3c"}, {Key: "vcs.modified", Value: "false"}}, "0.0.0-dev+bc8b060"},
		"changed files":     {[]debug.BuildSetting{{Key: "vcs.revision", Value: "bc8b060f6e3c"}, {Key: "vcs.modified", Value: "true"}}, "0.0.0-dev+bc8b060.dirty"},
		"short revision":    {[]debug.BuildSetting{{Key: "vcs.revision", Value: "bc8"}}, "0.0.0-dev+bc8"},
	} {
		if got := fromSettings(fixture.settings); got != fixture.expected {
			t.Errorf("%s: got %q, want %q", name, got, fixture.expected)
		}
	}
}
