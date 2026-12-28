// Package semver validates and compares versions like 1.2.3 and 1.2.3-beta.1.
package semver

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

// Valid accepts a version without a leading "v" and without build metadata.
func Valid(version string) bool { return versionRe.MatchString(version) }

// IsPrerelease reports a version like 1.2.0-beta.1.
func IsPrerelease(version string) bool { return strings.Contains(version, "-") }

// Compare follows semver.org precedence for versions that are Valid.
func Compare(a, b string) int {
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
