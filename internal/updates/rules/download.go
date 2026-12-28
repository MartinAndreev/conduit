package rules

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// allowedHosts are GitHub and the servers that it keeps release files on.
var allowedHosts = []string{
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

type AddressKind string

const (
	AddressAllowed AddressKind = "allowed"
	AddressRefused AddressKind = "refused"
)

type AddressDecision struct {
	Kind   AddressKind
	Reason string
}

// DecideAddress allows only https to GitHub. It is asked again for every redirect.
func DecideAddress(address *url.URL) AddressDecision {
	refused := func(reason string) AddressDecision { return AddressDecision{Kind: AddressRefused, Reason: reason} }
	switch {
	case address == nil:
		return refused("no address")
	case address.Scheme != "https":
		return refused("not https")
	case address.User != nil:
		return refused("the address has a user name")
	case address.Port() != "" && address.Port() != "443":
		return refused("not the usual port")
	case !slices.Contains(allowedHosts, strings.ToLower(address.Hostname())):
		return refused("not a server of GitHub: " + address.Hostname())
	}
	return AddressDecision{Kind: AddressAllowed, Reason: "GitHub"}
}

type ChecksumKind string

const (
	ChecksumKnown    ChecksumKind = "known"
	ChecksumMissing  ChecksumKind = "missing"
	ChecksumDisagree ChecksumKind = "disagree"
)

type ChecksumDecision struct {
	Kind     ChecksumKind
	Reason   string
	Expected string
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// DecideChecksum combines the digest of GitHub with the line of the checksum
// file. Either is enough, but two that differ mean that something was replaced.
func DecideChecksum(fromAPI, fromFile string) ChecksumDecision {
	fromAPI, fromFile = strings.ToLower(fromAPI), strings.ToLower(fromFile)
	for _, sum := range []string{fromAPI, fromFile} {
		if sum != "" && !sha256Re.MatchString(sum) {
			return ChecksumDecision{Kind: ChecksumDisagree, Reason: "a checksum is not a SHA-256"}
		}
	}
	switch {
	case fromAPI == "" && fromFile == "":
		return ChecksumDecision{Kind: ChecksumMissing, Reason: "the release has no checksum for the package"}
	case fromAPI != "" && fromFile != "" && fromAPI != fromFile:
		return ChecksumDecision{Kind: ChecksumDisagree, Reason: "GitHub and the checksum file disagree"}
	case fromAPI == "":
		return ChecksumDecision{Kind: ChecksumKnown, Reason: "checksum file", Expected: fromFile}
	}
	return ChecksumDecision{Kind: ChecksumKnown, Reason: "GitHub", Expected: fromAPI}
}

type EntryKind string

const (
	EntryWrite   EntryKind = "write"
	EntrySkip    EntryKind = "skip"
	EntryRefused EntryKind = "refused"
)

type EntryType string

const (
	EntryFile   EntryType = "file"
	EntryFolder EntryType = "folder"
	EntryLink   EntryType = "link"
	EntryOther  EntryType = "other"
)

type EntryDecision struct {
	Kind   EntryKind
	Reason string
	// Path is the clean name, with slashes.
	Path string
}

type EntryFacts struct {
	Name string
	Type EntryType
	// LinkTarget is what a link points to.
	LinkTarget string
	// LinksAllowed is true for a macOS app, where frameworks need them.
	LinksAllowed bool
}

// DecideArchiveEntry answers what to do with one entry of a package. A link that
// stays inside by name can still leave through another link, so the caller also
// follows it on the disk.
func DecideArchiveEntry(f EntryFacts) EntryDecision {
	refused := func(reason string) EntryDecision { return EntryDecision{Kind: EntryRefused, Reason: reason} }
	if strings.ContainsAny(f.Name, "\\:\x00") {
		return refused("the name has characters that are not allowed")
	}
	clean := path.Clean(f.Name)
	switch {
	case f.Name == "", path.IsAbs(f.Name), clean == "..", strings.HasPrefix(clean, "../"),
		slices.Contains(strings.Split(f.Name, "/"), ".."):
		return refused("the name leads outside of the package")
	case clean == "__MACOSX", strings.HasPrefix(clean, "__MACOSX/"):
		return EntryDecision{Kind: EntrySkip, Reason: "Finder data"}
	}
	switch f.Type {
	case EntryFile, EntryFolder:
	case EntryLink:
		if !f.LinksAllowed {
			return refused("this package may not have links")
		}
		if f.LinkTarget == "" || path.IsAbs(f.LinkTarget) || strings.ContainsAny(f.LinkTarget, "\\\x00") {
			return refused("the link is not relative")
		}
		if target := path.Join(path.Dir(clean), f.LinkTarget); target == ".." || strings.HasPrefix(target, "../") {
			return refused("the link leads outside of the package")
		}
	default:
		return refused("only files, folders and links are allowed")
	}
	return EntryDecision{Kind: EntryWrite, Reason: string(f.Type), Path: clean}
}
