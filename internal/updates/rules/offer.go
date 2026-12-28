// Package rules has the decisions about updates of Conduit.
package rules

import (
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/semver"
	"github.com/MartinAndreev/conduit/internal/updates"
)

// uploadTime is how long the files of a release may still be arriving after
// the release itself is public.
const uploadTime = time.Hour

type OfferKind string

const (
	OfferNewer       OfferKind = "newer"
	OfferNothing     OfferKind = "nothing"
	OfferNotReadyYet OfferKind = "not_ready_yet"
)

type OfferDecision struct {
	Kind   OfferKind
	Reason string
}

type OfferFacts struct {
	Current     string
	Development bool
	// SourceTime is the time of the commit that a build from source has.
	SourceTime time.Time
	Release    updates.Release
	// AssetName is the package for this computer, or "" when there is none.
	AssetName string
	Now       time.Time
}

// DecideOffer answers whether the user should hear about a release. A build from
// source has no place in the order of versions, so the time of its commit counts.
func DecideOffer(f OfferFacts) OfferDecision {
	nothing := func(reason string) OfferDecision { return OfferDecision{Kind: OfferNothing, Reason: reason} }
	next := f.Release.Version
	switch {
	case !semver.Valid(next):
		return nothing("the release has no valid version")
	case f.Release.Draft, f.Release.Prerelease, semver.IsPrerelease(next):
		return nothing("the release is not stable")
	case f.Development:
		if !f.SourceTime.IsZero() && !f.Release.SourceTime.IsZero() && !f.Release.SourceTime.After(f.SourceTime) {
			return nothing("the source of this build is not older")
		}
	case !semver.Valid(f.Current):
		return nothing(fmt.Sprintf("this build has the unknown version %q", f.Current))
	case semver.Compare(next, f.Current) <= 0:
		return nothing("the running version is not older")
	}
	if _, ready := f.Release.Asset(f.AssetName); f.AssetName != "" && !ready && f.Now.Sub(f.Release.PublishedAt) < uploadTime {
		return OfferDecision{Kind: OfferNotReadyYet, Reason: "the package is still being uploaded"}
	}
	return OfferDecision{Kind: OfferNewer, Reason: "newer stable release"}
}

// AssetName is the package of a release that has the desktop app for a system,
// or "" when no release has one.
func AssetName(version, goos, goarch string) string {
	switch {
	case goos == "darwin" && (goarch == "arm64" || goarch == "amd64"), goos == "windows" && goarch == "amd64":
		return fmt.Sprintf("Conduit-%s-%s-%s.zip", version, goos, goarch)
	case goos == "linux" && goarch == "amd64":
		return fmt.Sprintf("Conduit-%s-%s-%s.tar.gz", version, goos, goarch)
	}
	return ""
}

type SelfUpdateKind string

const (
	SelfUpdateAllowed SelfUpdateKind = "allowed"
	SelfUpdateManual  SelfUpdateKind = "manual"
)

type SelfUpdateDecision struct {
	Kind   SelfUpdateKind
	Manual updates.ManualReason
	Reason string
}

type SelfUpdateFacts struct {
	Development  bool
	OS           string
	Installation updates.Installation
	// Writable means that the app and the folder around it can be changed.
	Writable   bool
	HasPackage bool
	WindowOpen bool
	// CanOpenWindow is false when the daemon runs outside of a desktop session.
	CanOpenWindow bool
}

// DecideSelfUpdate answers whether this copy can replace itself without help.
func DecideSelfUpdate(f SelfUpdateFacts) SelfUpdateDecision {
	manual := func(why updates.ManualReason, reason string) SelfUpdateDecision {
		return SelfUpdateDecision{Kind: SelfUpdateManual, Manual: why, Reason: reason}
	}
	root := f.Installation.Root
	switch {
	case f.Development:
		return manual(updates.ManualSourceBuild, "this build is not a release")
	case f.Installation.Kind == updates.InstallCLI:
		return manual(updates.ManualCLIOnly, "the daemon runs from an installation without the desktop app")
	case !releasedLayout(f.OS, f.Installation.Kind):
		return manual(updates.ManualUnknownLayout, "no release has this layout")
	case strings.Contains(root, "/AppTranslocation/"):
		return manual(updates.ManualTranslocated, "macOS runs a temporary copy of the app")
	case !f.Writable && f.OS == "darwin" && strings.HasPrefix(root, "/Volumes/"):
		return manual(updates.ManualDiskImage, "the app runs from a disk image")
	case !f.Writable:
		return manual(updates.ManualNotWritable, "the folder of the app is read-only")
	case !f.HasPackage:
		return manual(updates.ManualNoPackage, "the release has no package for this system")
	case f.WindowOpen && !f.CanOpenWindow:
		return manual(updates.ManualNoDesktop, "the daemon can't open a window after the update")
	}
	return SelfUpdateDecision{Kind: SelfUpdateAllowed, Reason: "the app can be replaced"}
}

func releasedLayout(goos string, kind updates.InstallKind) bool {
	if goos == "darwin" {
		return kind == updates.InstallMacApp
	}
	return kind == updates.InstallFolder
}
