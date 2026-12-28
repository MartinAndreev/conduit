// Package updates describes new versions of Conduit and how a copy of it on
// this computer is replaced.
package updates

import (
	"errors"
	"fmt"
	"time"
)

const (
	// Repository is the only place that updates come from.
	Repository = "MartinAndreev/conduit"
	// BundleID is the identity of the macOS app.
	BundleID = "io.conduit.desktop"
	// ChecksumsAsset lists the SHA-256 of all files of a release.
	ChecksumsAsset = "SHA256SUMS.txt"
)

const EventUpdated = "updates.updated"

// Asset is one file of a release. SHA256 is empty when GitHub gave no digest.
type Asset struct {
	Name   string
	URL    string
	Size   int64
	SHA256 string
}

// Release is a published version. Notes are text from the internet.
type Release struct {
	Version     string
	Notes       string
	PageURL     string
	PublishedAt time.Time
	// SourceTime is the time of the commit that the release is made from.
	SourceTime time.Time
	Prerelease bool
	Draft      bool
	Assets     []Asset
}

func (r Release) Asset(name string) (Asset, bool) {
	for _, asset := range r.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return Asset{}, false
}

type InstallKind string

const (
	// InstallMacApp is Conduit.app, replaced as a whole.
	InstallMacApp InstallKind = "mac_app"
	// InstallFolder is a folder with conduit-gui and conduit, where only the
	// files of Conduit are replaced.
	InstallFolder InstallKind = "folder"
	// InstallCLI is the conduit program without the desktop app.
	InstallCLI InstallKind = "cli"
	// InstallUnknown is a layout that no release has.
	InstallUnknown InstallKind = "unknown"
)

// Installation is one copy of Conduit. Root is the app or the folder.
type Installation struct {
	Kind InstallKind `json:"kind"`
	Root string      `json:"root"`
}

// ManualReason says why this copy can't replace itself. Clients have a text for each.
type ManualReason string

const (
	ManualSourceBuild   ManualReason = "source_build"
	ManualCLIOnly       ManualReason = "cli_only"
	ManualUnknownLayout ManualReason = "unknown_layout"
	ManualTranslocated  ManualReason = "translocated"
	ManualDiskImage     ManualReason = "disk_image"
	ManualNotWritable   ManualReason = "not_writable"
	ManualNoPackage     ManualReason = "no_package"
	ManualNoDesktop     ManualReason = "no_desktop"
)

type Phase string

const (
	PhaseIdle        Phase = "idle"
	PhaseDownloading Phase = "downloading"
	PhaseVerifying   Phase = "verifying"
	// PhaseReady waits for a person, because the restart ends all work.
	PhaseReady      Phase = "ready"
	PhaseRestarting Phase = "restarting"
	PhaseFailed     Phase = "failed"
)

// Problem names why a check or an update failed. Clients have a text for each.
type Problem string

const (
	ProblemOffline      Problem = "offline"
	ProblemRateLimited  Problem = "rate_limited"
	ProblemUnavailable  Problem = "unavailable"
	ProblemTooLarge     Problem = "too_large"
	ProblemChecksum     Problem = "checksum"
	ProblemBadPackage   Problem = "bad_package"
	ProblemWrongProgram Problem = "wrong_program"
	ProblemSignature    Problem = "signature"
	ProblemNotWritable  Problem = "not_writable"
	ProblemDiskFull     Problem = "disk_full"
	ProblemBusy         Problem = "busy"
	ProblemWindowOpen   Problem = "window_open"
	ProblemUnsavedFiles Problem = "unsaved_files"
	ProblemNotStarted   Problem = "not_started"
	ProblemInterrupted  Problem = "interrupted"
	ProblemInternal     Problem = "internal"
)

// Error is a failed step with the problem that the user reads about.
type Error struct {
	Problem Problem
	Detail  string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Detail, e.Err)
	}
	return e.Detail
}

func (e *Error) Unwrap() error { return e.Err }

// ProblemOf returns the problem of err, or ProblemInternal.
func ProblemOf(err error) Problem {
	var known *Error
	if errors.As(err, &known) {
		return known.Problem
	}
	return ProblemInternal
}

var (
	// ErrManualOnly reports an update that this copy can't install by itself.
	ErrManualOnly = errors.New("this copy of Conduit can't replace itself")
	// ErrNotOffered reports a version that is not the one on offer.
	ErrNotOffered = errors.New("this version is not on offer")
	// ErrNotReady reports a restart into a version that is not downloaded.
	ErrNotReady = errors.New("this version is not ready to be installed")
	// ErrInProgress reports a second update while one runs.
	ErrInProgress = errors.New("an update is already running")
)
