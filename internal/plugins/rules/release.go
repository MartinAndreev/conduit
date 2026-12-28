package rules

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/semver"
)

type AddressKind string

const (
	AddressRemote      AddressKind = "remote"
	AddressLocal       AddressKind = "local"
	AddressHasPassword AddressKind = "has_password"
	AddressInvalid     AddressKind = "invalid"
)

// AddressDecision classifies the address of a Git repository. Repository is the
// form that Conduit remembers and gives to git.
type AddressDecision struct {
	Kind       AddressKind
	Reason     string
	Repository string
}

var (
	urlAddressRe = regexp.MustCompile(`^(?i:(https|ssh))://([^/@]*@)?([A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?)(:[0-9]{1,5})?(/.+)$`)
	scpAddressRe = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*)@([A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?):([^:]+)$`)
	sshUserRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	repoPathRe   = regexp.MustCompile(`^[A-Za-z0-9_.~/%+@=-]+$`)
)

// DecideAddress accepts https and ssh. A repository on this computer is only
// for tests and development, because its files change without a trace.
func DecideAddress(address string, allowLocal bool) AddressDecision {
	invalid := func(reason string) AddressDecision {
		return AddressDecision{Kind: AddressInvalid, Reason: reason}
	}
	address = strings.TrimSpace(address)
	switch {
	case address == "":
		return invalid("the address is empty")
	case len(address) > maxPathLength:
		return invalid("the address is too long")
	case !isPlainLine(address):
		return invalid("the address has invisible characters")
	case strings.HasPrefix(address, "-"):
		return invalid("the address starts with a dash")
	case strings.Contains(address, "::"):
		return invalid("the address names a git helper program")
	}
	if match := urlAddressRe.FindStringSubmatch(address); match != nil {
		scheme, user, host, port, repo := strings.ToLower(match[1]), match[2], strings.ToLower(match[3]), match[4], match[5]
		if reason := unsafeRepositoryPath(repo); reason != "" {
			return invalid(reason)
		}
		if user != "" {
			if scheme == "https" || strings.Contains(user, ":") {
				return AddressDecision{Kind: AddressHasPassword, Reason: "the address contains a user name or a password"}
			}
			if !sshUserRe.MatchString(strings.TrimSuffix(user, "@")) {
				return invalid("the user name in the address is not valid")
			}
		}
		return AddressDecision{Kind: AddressRemote, Reason: scheme, Repository: scheme + "://" + user + host + port + strings.TrimRight(repo, "/")}
	}
	if match := scpAddressRe.FindStringSubmatch(address); match != nil {
		if reason := unsafeRepositoryPath(match[3]); reason != "" {
			return invalid(reason)
		}
		return AddressDecision{Kind: AddressRemote, Reason: "ssh", Repository: match[1] + "@" + strings.ToLower(match[2]) + ":" + strings.TrimRight(match[3], "/")}
	}
	if allowLocal {
		if local, ok := strings.CutPrefix(address, "file://"); ok && path.IsAbs(local) || filepath.IsAbs(address) {
			return AddressDecision{Kind: AddressLocal, Reason: "a folder on this computer", Repository: address}
		}
	}
	return invalid("use an https:// address, an ssh:// address or git@host:path")
}

func unsafeRepositoryPath(p string) string {
	switch {
	case strings.Trim(p, "/") == "":
		return "the address has no repository"
	case !repoPathRe.MatchString(p):
		return "the path in the address has characters that are not allowed"
	case hasParentSegment(p):
		return "the path in the address must not contain .."
	case strings.HasPrefix(strings.TrimLeft(p, "/"), "-"):
		return "the path in the address starts with a dash"
	}
	return ""
}

type ReleaseKind string

const (
	ReleaseFound          ReleaseKind = "found"
	ReleaseEmpty          ReleaseKind = "empty_repository"
	ReleaseUnknown        ReleaseKind = "unknown_version"
	ReleaseInvalidVersion ReleaseKind = "invalid_version"
)

type ReleaseDecision struct {
	Kind    ReleaseKind
	Reason  string
	Release plugins.Release
}

var (
	// refNameRe is narrower than git. Names from a repository end up in the
	// arguments of git, so a name that could mean something else is ignored.
	refNameRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+/-]{0,199}$`)
	fullCommitRe = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

func isRefName(name string) bool {
	return refNameRe.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, "//") &&
		!strings.HasSuffix(name, "/") && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, ".lock")
}

// IsCommit reports whether value is a full commit id.
func IsCommit(value string) bool { return fullCommitRe.MatchString(value) }

// ChooseRelease picks the commit for the version that was asked for: a tag,
// with or without its v, a branch or a full commit id. A commit id that a tag or
// a branch points to counts as that tag or branch. Without a version it is
// the newest release, then the newest pre-release, then the default branch.
func ChooseRelease(refs plugins.RemoteRefs, wanted string) ReleaseDecision {
	if wanted != "" {
		return chooseWanted(refs, wanted)
	}
	var newest plugins.RemoteRef
	for _, tag := range refs.Tags {
		if tagVersion(tag.Name) != "" && IsCommit(tag.Commit) && (newest.Name == "" || newerTag(tag.Name, newest.Name)) {
			newest = tag
		}
	}
	if newest.Name != "" {
		return ReleaseDecision{Kind: ReleaseFound, Reason: "newest tag", Release: plugins.Release{Commit: newest.Commit, Tag: newest.Name}}
	}
	if !IsCommit(refs.Head) {
		return ReleaseDecision{Kind: ReleaseEmpty, Reason: "the repository has no commits"}
	}
	release := plugins.Release{Commit: refs.Head}
	if isRefName(refs.DefaultBranch) {
		release.Branch = refs.DefaultBranch
	}
	return ReleaseDecision{Kind: ReleaseFound, Reason: "no version tags, so the default branch", Release: release}
}

func chooseWanted(refs plugins.RemoteRefs, wanted string) ReleaseDecision {
	if !isRefName(wanted) {
		return ReleaseDecision{Kind: ReleaseInvalidVersion, Reason: "the version is not a tag, a branch or a full commit id"}
	}
	if IsCommit(wanted) {
		return ReleaseDecision{Kind: ReleaseFound, Reason: "commit", Release: nameCommit(refs, wanted)}
	}
	named := func(list []plugins.RemoteRef, name string) string {
		index := slices.IndexFunc(list, func(ref plugins.RemoteRef) bool { return ref.Name == name && IsCommit(ref.Commit) })
		if index < 0 {
			return ""
		}
		return list[index].Commit
	}
	names := []string{wanted}
	if semver.Valid(wanted) {
		names = append(names, "v"+wanted)
	}
	for _, name := range names {
		if commit := named(refs.Tags, name); commit != "" {
			return ReleaseDecision{Kind: ReleaseFound, Reason: "tag", Release: plugins.Release{Commit: commit, Tag: name}}
		}
	}
	if commit := named(refs.Branches, wanted); commit != "" {
		return ReleaseDecision{Kind: ReleaseFound, Reason: "branch", Release: plugins.Release{Commit: commit, Branch: wanted}}
	}
	return ReleaseDecision{Kind: ReleaseUnknown, Reason: "the repository has no tag or branch " + wanted}
}

// nameCommit finds the tag or the branch that points to commit. Without one the
// commit can come from a fork or a pull request: hosts serve those from the
// address of the main repository too.
func nameCommit(refs plugins.RemoteRefs, commit string) plugins.Release {
	points := func(ref plugins.RemoteRef) bool { return ref.Commit == commit && isRefName(ref.Name) }
	var newest string
	for _, tag := range refs.Tags {
		if points(tag) && tagVersion(tag.Name) != "" && (newest == "" || newerTag(tag.Name, newest)) {
			newest = tag.Name
		}
	}
	if newest != "" {
		return plugins.Release{Commit: commit, Tag: newest}
	}
	if i := slices.IndexFunc(refs.Tags, points); i >= 0 {
		return plugins.Release{Commit: commit, Tag: refs.Tags[i].Name}
	}
	if refs.Head == commit && isRefName(refs.DefaultBranch) {
		return plugins.Release{Commit: commit, Branch: refs.DefaultBranch}
	}
	if i := slices.IndexFunc(refs.Branches, points); i >= 0 {
		return plugins.Release{Commit: commit, Branch: refs.Branches[i].Name}
	}
	return plugins.Release{Commit: commit}
}

// tagVersion returns the version in a tag like 1.2.0 or v1.2.0, or "".
func tagVersion(tag string) string {
	version := strings.TrimPrefix(tag, "v")
	if len(tag) > maxNameLength || !semver.Valid(version) || !isRefName(tag) {
		return ""
	}
	return version
}

func newerTag(a, b string) bool {
	versionA, versionB := tagVersion(a), tagVersion(b)
	stableA, stableB := !strings.Contains(versionA, "-"), !strings.Contains(versionB, "-")
	if stableA != stableB {
		return stableA
	}
	return semver.Compare(versionA, versionB) > 0
}

type UpdateKind string

const (
	UpdateIsNewer   UpdateKind = "newer"
	UpdateIsCurrent UpdateKind = "current"
	// UpdateTagMoved is the installed tag on another commit. It needs a new approval.
	UpdateTagMoved UpdateKind = "tag_moved"
)

type UpdateDecision struct {
	Kind   UpdateKind
	Reason string
}

// DecideUpdate answers whether latest should replace the installed commit when
// the user names no version. It never goes back to an older tag.
func DecideUpdate(installed plugins.Origin, latest plugins.Release) UpdateDecision {
	if installed.Commit == latest.Commit {
		return UpdateDecision{Kind: UpdateIsCurrent, Reason: "same commit"}
	}
	if installed.Tag != "" && installed.Tag == latest.Tag {
		return UpdateDecision{Kind: UpdateTagMoved, Reason: "the tag points to another commit now"}
	}
	before, after := tagVersion(installed.Tag), tagVersion(latest.Tag)
	if before != "" && after != "" && semver.Compare(after, before) < 0 {
		return UpdateDecision{Kind: UpdateIsCurrent, Reason: "the installed version is newer"}
	}
	return UpdateDecision{Kind: UpdateIsNewer, Reason: "another commit"}
}

type PlacementKind string

const (
	PlaceNow             PlacementKind = "now"
	PlaceAfterItsAllowed PlacementKind = "after_approval"
)

type PlacementDecision struct {
	Kind   PlacementKind
	Reason string
}

// DecidePlacement keeps a version that works until the human allows the new
// one. When the installed version may not run either, nothing is lost.
func DecidePlacement(installed, next plugins.ApprovalKind) PlacementDecision {
	switch {
	case next != plugins.ApprovalRequired:
		return PlacementDecision{Kind: PlaceNow, Reason: "it needs no approval"}
	case installed == plugins.ApprovalRequired:
		return PlacementDecision{Kind: PlaceNow, Reason: "the installed version waits for approval too"}
	}
	return PlacementDecision{Kind: PlaceAfterItsAllowed, Reason: "it needs an approval"}
}

type RemovalKind string

const (
	RemovalAllowed    RemovalKind = "allowed"
	RemovalNeedsHuman RemovalKind = "needs_human"
)

type RemovalDecision struct {
	Kind   RemovalKind
	Reason string
}

// DecideRemoval says who may remove a plugin. Its connections and their
// passwords go with it, and only a person may delete those.
func DecideRemoval(connections int, byHuman bool) RemovalDecision {
	if connections > 0 && !byHuman {
		return RemovalDecision{Kind: RemovalNeedsHuman, Reason: "the plugin has saved connections"}
	}
	return RemovalDecision{Kind: RemovalAllowed, Reason: "nothing that only a person may delete, or a person asks"}
}

// reservedNameRe matches names that Windows keeps for devices.
var reservedNameRe = regexp.MustCompile(`^(?:con|prn|aux|nul|com[0-9]|lpt[0-9])(?:\.|$)`)

// FolderName is the folder that an installed plugin gets.
func FolderName(pluginID string) string {
	if reservedNameRe.MatchString(pluginID) || strings.HasSuffix(pluginID, ".") {
		return "_" + pluginID
	}
	return pluginID
}

// DecideRepositoryFile says whether a file may be written from a repository.
// The reason is empty when it may.
func DecideRepositoryFile(name string) string {
	return unsafePathReason(name)
}
