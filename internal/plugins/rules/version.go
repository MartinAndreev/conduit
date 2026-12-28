package rules

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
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
	case !semverRe.MatchString(current):
		return VersionDecision{Kind: VersionTooOld, Reason: fmt.Sprintf("needs Conduit %s, this build has the unknown version %q", minimum, current)}
	case compareSemver(current, minimum) < 0:
		return VersionDecision{Kind: VersionTooOld, Reason: fmt.Sprintf("needs Conduit %s or newer, this is %s", minimum, current)}
	}
	return VersionDecision{Kind: VersionSupported, Reason: "new enough"}
}

// compareSemver follows semver.org precedence for versions that match semverRe.
func compareSemver(a, b string) int {
	coreA, preA, _ := strings.Cut(a, "-")
	coreB, preB, _ := strings.Cut(b, "-")
	if order := compareIdentifiers(coreA, coreB); order != 0 {
		return order
	}
	switch {
	case preA == preB:
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	return compareIdentifiers(preA, preB)
}

func compareIdentifiers(a, b string) int {
	partsA, partsB := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(partsA), len(partsB)) {
		if order := compareIdentifier(partsA[i], partsB[i]); order != 0 {
			return order
		}
	}
	return cmp.Compare(len(partsA), len(partsB))
}

func compareIdentifier(a, b string) int {
	numberA, errA := strconv.ParseUint(a, 10, 64)
	numberB, errB := strconv.ParseUint(b, 10, 64)
	switch {
	case errA == nil && errB == nil:
		return cmp.Compare(numberA, numberB)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
}
