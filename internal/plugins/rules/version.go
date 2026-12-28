package rules

import (
	"fmt"

	"github.com/MartinAndreev/conduit/internal/semver"
)

type VersionKind string

const (
	VersionSupported VersionKind = "supported"
	VersionTooOld    VersionKind = "too_old"
)

type VersionDecision struct {
	Kind   VersionKind
	Reason string
}

// DecideConduitVersion compares the version a plugin asks for with this build.
// A development build has no release version, so it accepts every plugin.
func DecideConduitVersion(minimum, current string, development bool) VersionDecision {
	switch {
	case minimum == "":
		return VersionDecision{Kind: VersionSupported, Reason: "no minimum version"}
	case development:
		return VersionDecision{Kind: VersionSupported, Reason: "development build"}
	case !semver.Valid(current):
		return VersionDecision{Kind: VersionTooOld, Reason: fmt.Sprintf("needs Conduit %s, this build has the unknown version %q", minimum, current)}
	case semver.Compare(current, minimum) < 0:
		return VersionDecision{Kind: VersionTooOld, Reason: fmt.Sprintf("needs Conduit %s or newer, this is %s", minimum, current)}
	}
	return VersionDecision{Kind: VersionSupported, Reason: "new enough"}
}
