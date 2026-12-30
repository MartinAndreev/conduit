package plugins

import "time"

// OriginKind says how a plugin folder got here.
type OriginKind string

const (
	OriginManual OriginKind = "manual"
	OriginGit    OriginKind = "git"
	OriginDev    OriginKind = "dev"
)

// Origin is what an approval remembers about where the plugin came from.
type Origin struct {
	Kind       OriginKind `json:"kind"`
	Repository string     `json:"repository,omitempty"`
	Path       string     `json:"path,omitempty"`
	// Commit is what git installed exactly. Tag or Branch says how it was found.
	Commit string `json:"commit,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Branch string `json:"branch,omitempty"`
}

// OriginRecord is written by the installer. A git record is valid only for the
// installed content and a dev record only for its folder, so a git folder that
// was edited by hand counts as manual again.
type OriginRecord struct {
	Origin
	ContentHash string `json:"content_hash,omitempty"`
}

// Grants are the rights that a human approves by name.
type Grants struct {
	Permissions  []string `json:"permissions,omitempty"`
	Processes    []string `json:"processes,omitempty"`
	WriteTools   []string `json:"write_tools,omitempty"`
	WriteMethods []string `json:"write_methods,omitempty"`
	Credentials  []string `json:"credentials,omitempty"`
	Environment  []string `json:"environment,omitempty"`
	Events       []string `json:"events,omitempty"`
	// ConnectionSecrets are the secrets that the user gives for each connection.
	ConnectionSecrets []string `json:"connection_secrets,omitempty"`
	WriteConnections  bool     `json:"write_connections,omitempty"`
}

// Reads names what runs without a question, because the plugin says that it only reads.
type Reads struct {
	Tools   []string
	Methods []string
	// ServerDecides: a tool that the manifest does not name can count as reading too.
	ServerDecides bool
}

// ApprovalFacts describe the plugin as it is on disk now.
type ApprovalFacts struct {
	PluginID    string
	Version     string
	Builtin     bool
	Level       ExecutionLevel
	ContentHash string
	Origin      Origin
	Grants      Grants
	Reads       Reads
}

// Approval is the stored decision of a human. A withdrawn approval allows
// nothing; it is kept to show what changed since then.
type Approval struct {
	PluginID    string         `json:"plugin_id"`
	Version     string         `json:"version"`
	ContentHash string         `json:"content_hash"`
	Level       ExecutionLevel `json:"level"`
	Origin      Origin         `json:"origin"`
	Grants      Grants         `json:"grants"`
	ApprovedAt  time.Time      `json:"approved_at"`
	// Tags are the commits of the tags that ran under an approval, to notice one that moves.
	Tags      map[string]string `json:"tags,omitempty"`
	Withdrawn *Withdrawal       `json:"withdrawn,omitempty"`
}

type Withdrawal struct {
	Reason ApprovalReason `json:"reason"`
	At     time.Time      `json:"at"`
}

type ApprovalKind string

const (
	ApprovalNotRequired ApprovalKind = "not_required"
	ApprovalGranted     ApprovalKind = "approved"
	ApprovalRequired    ApprovalKind = "required"
)

// ApprovalReason is a code, so each interface can say it in its own language.
type ApprovalReason string

const (
	ReasonBuiltin           ApprovalReason = "builtin"
	ReasonDataOnly          ApprovalReason = "data_only"
	ReasonUnchanged         ApprovalReason = "unchanged"
	ReasonSameRepository    ApprovalReason = "same_repository"
	ReasonDevelopmentFolder ApprovalReason = "development_folder"

	ReasonNeverApproved     ApprovalReason = "never_approved"
	ReasonLegacyTrust       ApprovalReason = "legacy_trust"
	ReasonRevoked           ApprovalReason = "revoked"
	ReasonContentUnknown    ApprovalReason = "content_unknown"
	ReasonOriginChanged     ApprovalReason = "origin_changed"
	ReasonRepositoryChanged ApprovalReason = "repository_changed"
	ReasonUnnamedCommit     ApprovalReason = "unnamed_commit"
	ReasonTagMoved          ApprovalReason = "tag_moved"
	ReasonLevelRaised       ApprovalReason = "level_raised"
	ReasonPermissionsAdded  ApprovalReason = "permissions_added"
	ReasonWriteNowReads     ApprovalReason = "write_now_reads"
	ReasonContentChanged    ApprovalReason = "content_changed"
)

type ApprovalChangeKind string

const (
	ChangeVersion     ApprovalChangeKind = "version"
	ChangeOrigin      ApprovalChangeKind = "origin"
	ChangeLevel       ApprovalChangeKind = "level"
	ChangePermission  ApprovalChangeKind = "permission"
	ChangeProcess     ApprovalChangeKind = "process"
	ChangeWriteTool   ApprovalChangeKind = "write_tool"
	ChangeWriteMethod ApprovalChangeKind = "write_method"
	ChangeCredential  ApprovalChangeKind = "credential"
	ChangeEnvironment ApprovalChangeKind = "environment"
	ChangeEvent       ApprovalChangeKind = "event"
	ChangeFiles       ApprovalChangeKind = "files"

	ChangeConnectionSecret ApprovalChangeKind = "connection_secret"
	ChangeWriteConnections ApprovalChangeKind = "write_connections"

	// ChangeTagMoved has the commit of the tag before and now.
	ChangeTagMoved ApprovalChangeKind = "tag_moved"
	// These two have only To: something that agents had to ask for before.
	ChangeToolNowReads   ApprovalChangeKind = "tool_now_reads"
	ChangeMethodNowReads ApprovalChangeKind = "method_now_reads"
)

// ApprovalChange is one difference from the last approval. A right that was
// added has only To, one that was removed has only From.
type ApprovalChange struct {
	Kind ApprovalChangeKind `json:"kind"`
	From string             `json:"from,omitempty"`
	To   string             `json:"to,omitempty"`
}

type ApprovalDecision struct {
	Kind    ApprovalKind
	Reason  ApprovalReason
	Changes []ApprovalChange
}

// MayRun reports whether the plugin may be used and its processes started.
func (d ApprovalDecision) MayRun() bool {
	return d.Kind == ApprovalGranted || d.Kind == ApprovalNotRequired
}

// ApprovalView is the approval state in the read model. ContentHash identifies
// the files that Access describes; the approve call has to repeat it.
type ApprovalView struct {
	Kind            ApprovalKind     `json:"kind"`
	Reason          ApprovalReason   `json:"reason"`
	Changes         []ApprovalChange `json:"changes,omitempty"`
	ContentHash     string           `json:"content_hash,omitempty"`
	Origin          Origin           `json:"origin"`
	ApprovedVersion string           `json:"approved_version,omitempty"`
	ApprovedAt      *time.Time       `json:"approved_at,omitempty"`
}

type ProcessSource string

const (
	ProcessBackend        ProcessSource = "backend"
	ProcessLanguageServer ProcessSource = "language_server"
)

// ProcessAccess is a program that the plugin starts.
type ProcessAccess struct {
	Source      ProcessSource `json:"source"`
	Command     string        `json:"command"`
	Args        []string      `json:"args,omitempty"`
	CommandLine string        `json:"command_line"`
	LanguageID  string        `json:"language_id,omitempty"`
	// DownloadsCode: the program can fetch what it runs at every start.
	DownloadsCode bool `json:"downloads_code,omitempty"`
}

type CredentialAccess struct {
	Provider string `json:"provider"`
	EnvVar   string `json:"env_var"`
}

type ToolAccess struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Access      AccessMode `json:"access"`
	Method      string     `json:"method"`
}

// AccessSummary says in plain terms what a plugin wants.
type AccessSummary struct {
	Level       ExecutionLevel     `json:"level"`
	Processes   []ProcessAccess    `json:"processes,omitempty"`
	Permissions []Permission       `json:"permissions,omitempty"`
	Events      []EventKind        `json:"events,omitempty"`
	Credentials []CredentialAccess `json:"credentials,omitempty"`
	Environment []string           `json:"environment,omitempty"`
	Tools       []ToolAccess       `json:"tools,omitempty"`
	Methods     []MethodSpec       `json:"methods,omitempty"`
	Panels      []PanelSpec        `json:"panels,omitempty"`
	Renderers   []RendererSpec     `json:"renderers,omitempty"`
	Languages   []LanguageSpec     `json:"languages,omitempty"`
	Connections *ConnectionsSpec   `json:"connections,omitempty"`
	// ToolsFromServer: an MCP server names its tools only after it starts.
	ToolsFromServer bool `json:"tools_from_server,omitempty"`
}

// InstallPreview is what an installer shows or checks before it puts a new
// version of a plugin in place.
type InstallPreview struct {
	Manifest    Manifest      `json:"manifest"`
	ContentHash string        `json:"content_hash"`
	Approval    ApprovalView  `json:"approval"`
	Access      AccessSummary `json:"access"`
}
