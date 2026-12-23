package credentials

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound reports that no secret is stored in OS Keychain for the provider.
var ErrNotFound = errors.New("credential not found")

// ErrUnsupportedPlatform reports that no native OS Keychain backend is available.
var ErrUnsupportedPlatform = errors.New("os keychain backend unsupported on this platform")

// Source identifies where a resolved credential originates.
type Source string

const (
	SourceNone       Source = "none"
	SourceOSKeychain Source = "os_keychain"
	SourceCLISession Source = "cli_session"
)

// ProviderSpec describes a first-class or plugin-declared credential provider.
type ProviderSpec struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	CLITool     string `json:"cli_tool,omitempty"`
	DocsHint    string `json:"docs_hint,omitempty"`
}

// CLISessionInfo summarizes an existing locally authenticated CLI session
// (such as `gh` or `glab`) that Conduit can reuse without duplicating secrets.
type CLISessionInfo struct {
	Tool          string
	Authenticated bool
	Account       string
	Host          string
	Token         string // Never serialized to JSON or returned over HTTP.
}

// Descriptor is the safe, redacted view of a provider's credential state.
// It MUST never carry a raw secret token.
type Descriptor struct {
	Provider      string     `json:"provider"`
	Label         string     `json:"label"`
	Description   string     `json:"description"`
	Backend       string     `json:"backend"`
	Source        Source     `json:"source"`
	Configured    bool       `json:"configured"`
	Account       string     `json:"account,omitempty"`
	MaskedHint    string     `json:"masked_hint,omitempty"`
	CLITool       string     `json:"cli_tool,omitempty"`
	CLIReusable   bool       `json:"cli_reusable"`
	CLIAccount    string     `json:"cli_account,omitempty"`
	Error         string     `json:"error,omitempty"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
}

// ResolvedSecret is an internal-only credential payload passed directly to
// isolated plugin child processes. It must never be logged or serialized.
type ResolvedSecret struct {
	Provider string
	Source   Source
	Account  string
	Secret   string
}

// Store persists secrets exclusively in the OS Keychain (or an in-memory test
// double during automated tests). Implementations must never write plaintext
// secrets to disk, SQLite/Turso, or Git repositories.
type Store interface {
	BackendName() string
	Get(ctx context.Context, provider string) (account string, secret string, err error)
	Set(ctx context.Context, provider string, account string, secret string) error
	Delete(ctx context.Context, provider string) error
}

// CLISessionProbe checks whether a local CLI (`gh`, `glab`) has an active
// authenticated session whose token can be reused by Conduit.
type CLISessionProbe interface {
	Probe(ctx context.Context, provider string) (CLISessionInfo, error)
}

// DefaultProviders returns the built-in integration providers defined by Spec 020.
func DefaultProviders() []ProviderSpec {
	return []ProviderSpec{
		{
			ID:          "github",
			Label:       "GitHub",
			Description: "Pull requests, CI checks, review comments & Spec Kit (reuses gh CLI when logged in)",
			CLITool:     "gh",
			DocsHint:    "Personal Access Token (ghp_/github_pat_) or `gh auth login`",
		},
		{
			ID:          "gitlab",
			Label:       "GitLab",
			Description: "Merge requests, pipelines & discussions (reuses glab CLI when logged in)",
			CLITool:     "glab",
			DocsHint:    "Personal Access Token (glpat-) or `glab auth login`",
		},
		{
			ID:          "linear",
			Label:       "Linear",
			Description: "Issues, projects, comments & Kanban sync",
			DocsHint:    "Linear Personal API Key (lin_api_...)",
		},
		{
			ID:          "jira",
			Label:       "Jira",
			Description: "Workitems, sprints, comments & boards",
			DocsHint:    "Atlassian API Token (ATATT...)",
		},
		{
			ID:          "clickup",
			Label:       "ClickUp",
			Description: "Tasks, spaces, lists & status sync",
			DocsHint:    "ClickUp Personal Token (pk_...)",
		},
	}
}
