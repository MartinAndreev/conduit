package plugins

import "time"

// InstallCode says why a plugin could not be installed, updated or removed.
// Each interface says it in its own language.
type InstallCode string

const (
	InstallInvalidAddress     InstallCode = "invalid_address"
	InstallAddressHasPassword InstallCode = "address_has_password"
	InstallInvalidVersion     InstallCode = "invalid_version"
	InstallVersionNotFound    InstallCode = "version_not_found"
	InstallGitMissing         InstallCode = "git_missing"
	InstallNoAccess           InstallCode = "no_access"
	InstallHostUnreachable    InstallCode = "host_unreachable"
	InstallHostKeyUnknown     InstallCode = "host_key_unknown"
	InstallAddressMoved       InstallCode = "address_moved"
	InstallFetchTimeout       InstallCode = "fetch_timeout"
	InstallFetchFailed        InstallCode = "fetch_failed"
	InstallTooLarge           InstallCode = "too_large"
	InstallHasSubmodule       InstallCode = "has_submodule"
	InstallUnsafeFiles        InstallCode = "unsafe_files"
	InstallNoManifest         InstallCode = "no_manifest"
	InstallInvalidPlugin      InstallCode = "invalid_plugin"
	InstallNeedsNewerConduit  InstallCode = "needs_newer_conduit"
	InstallAlreadyInstalled   InstallCode = "already_installed"
	InstallExpired            InstallCode = "install_expired"
	InstallIDChanged          InstallCode = "id_changed"
	InstallLocallyChanged     InstallCode = "locally_changed"
	InstallNotFromGit         InstallCode = "not_from_git"
	InstallChangedMeanwhile   InstallCode = "changed_meanwhile"
	InstallNoWaitingUpdate    InstallCode = "no_waiting_update"
	InstallNotRemovable       InstallCode = "not_removable"
	InstallInvalidFolder      InstallCode = "invalid_folder"
	InstallNotSaved           InstallCode = "not_saved"
)

// InstallError is a failure with a code. Detail is for the author of the
// plugin and for logs, in English.
type InstallError struct {
	Code   InstallCode
	Detail string
	Err    error
}

func (e *InstallError) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.Code)
}

func (e *InstallError) Unwrap() error { return e.Err }

// RemoteRef is a tag or a branch in a repository, with the commit it points to.
type RemoteRef struct {
	Name   string
	Commit string
}

// RemoteRefs is what a repository offers. DefaultBranch is empty when HEAD is
// not on a branch.
type RemoteRefs struct {
	Head          string
	DefaultBranch string
	Tags          []RemoteRef
	Branches      []RemoteRef
}

// Release is the exact commit to install, and the tag or branch that led to it.
type Release struct {
	Commit string `json:"commit"`
	Tag    string `json:"tag,omitempty"`
	Branch string `json:"branch,omitempty"`
}

// StagedInstall is a fetched plugin that is not installed yet.
type StagedInstall struct {
	InstallID string         `json:"install_id"`
	Preview   InstallPreview `json:"preview"`
	ExpiresAt time.Time      `json:"expires_at"`
}

type UpdateState string

const (
	UpdateNone      UpdateState = "up_to_date"
	UpdateAvailable UpdateState = "available"
	UpdateInstalled UpdateState = "updated"
	UpdateWaiting   UpdateState = "waiting"
	UpdateFailed    UpdateState = "failed"
)

// UpdateCheck is what a look at the repository of one plugin found.
type UpdateCheck struct {
	PluginID string      `json:"plugin_id"`
	State    UpdateState `json:"state"`
	Current  Release     `json:"current"`
	Latest   *Release    `json:"latest,omitempty"`
	// TagMoved: the installed tag points to another commit now.
	TagMoved bool        `json:"tag_moved,omitempty"`
	Code     InstallCode `json:"code,omitempty"`
	Detail   string      `json:"detail,omitempty"`
}

type UpdateResult struct {
	State  UpdateState     `json:"state"`
	Plugin RuntimeSnapshot `json:"plugin"`
}

// BuildProblem is a mistake in the files of a plugin. Line is 0 when the
// mistake has no place.
type BuildProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Message string `json:"message"`
}

// DevelopmentStatus is the result of the last reload of a linked folder.
type DevelopmentStatus struct {
	Path       string         `json:"path"`
	Problems   []BuildProblem `json:"problems,omitempty"`
	ReloadedAt *time.Time     `json:"reloaded_at,omitempty"`
}

// PluginLogs is what helps to find why a plugin does not work.
type PluginLogs struct {
	PluginID    string             `json:"plugin_id"`
	State       LifecycleState     `json:"state,omitempty"`
	Approval    ApprovalKind       `json:"approval,omitempty"`
	LastError   string             `json:"last_error,omitempty"`
	Output      []string           `json:"output"`
	Development *DevelopmentStatus `json:"development,omitempty"`
}
