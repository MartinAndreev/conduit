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
	SourceOAuth      Source = "oauth"
	SourceCLISession Source = "cli_session"
)

// OAuthFlowKind classifies which browser OAuth flow a provider uses.
type OAuthFlowKind string

const (
	OAuthFlowNone       OAuthFlowKind = ""
	OAuthFlowMCPDCRPKCE OAuthFlowKind = "mcp_dcr_pkce" // RFC 9728 + RFC 8414 + RFC 7591 DCR + PKCE S256
	OAuthFlowPKCE       OAuthFlowKind = "pkce"         // OAuth 2.0 Authorization Code + PKCE S256
	OAuthFlowDeviceFlow OAuthFlowKind = "device_flow"  // RFC 8628 OAuth 2.0 Device Authorization Grant
)

// OAuthTokenEnvelope is the structured JSON payload stored exclusively inside
// the OS Keychain secret slot for OAuth-connected integrations. It is never
// written to Turso or plaintext JSON files and never serialized in HTTP responses.
type OAuthTokenEnvelope struct {
	ConduitOAuthV1 bool       `json:"__conduit_oauth_v1"`
	AccessToken    string     `json:"access_token"`
	RefreshToken   string     `json:"refresh_token,omitempty"`
	TokenType      string     `json:"token_type,omitempty"`
	Scope          string     `json:"scope,omitempty"`
	ClientID       string     `json:"client_id,omitempty"`
	ClientSecret   string     `json:"client_secret,omitempty"`
	TokenEndpoint  string     `json:"token_endpoint,omitempty"`
	ResourceURL    string     `json:"resource_url,omitempty"`
	SiteURL        string     `json:"site_url,omitempty"`
	Account        string     `json:"account,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	IssuedAt       time.Time  `json:"issued_at"`
}

// ProviderSpec describes a first-class or plugin-declared credential provider.
type ProviderSpec struct {
	ID                    string        `json:"id"`
	Label                 string        `json:"label"`
	Description           string        `json:"description"`
	CLITool               string        `json:"cli_tool,omitempty"`
	DocsHint              string        `json:"docs_hint,omitempty"`
	OAuthSupported        bool          `json:"oauth_supported,omitempty"`
	OAuthFlow             OAuthFlowKind `json:"oauth_flow,omitempty"`
	OAuthResourceURL      string        `json:"oauth_resource_url,omitempty"`
	OAuthRequiresClientID bool          `json:"oauth_requires_client_id,omitempty"`
}

// CLISessionInfo summarizes an existing locally authenticated CLI session
// (such as `gh`, `glab`, or `acli`) that Conduit can reuse without duplicating secrets.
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
	Provider              string        `json:"provider"`
	Label                 string        `json:"label"`
	Description           string        `json:"description"`
	Backend               string        `json:"backend"`
	Source                Source        `json:"source"`
	Configured            bool          `json:"configured"`
	Account               string        `json:"account,omitempty"`
	MaskedHint            string        `json:"masked_hint,omitempty"`
	CLITool               string        `json:"cli_tool,omitempty"`
	CLIReusable           bool          `json:"cli_reusable"`
	CLIAccount            string        `json:"cli_account,omitempty"`
	OAuthSupported        bool          `json:"oauth_supported"`
	OAuthFlow             OAuthFlowKind `json:"oauth_flow,omitempty"`
	OAuthRequiresClientID bool          `json:"oauth_requires_client_id,omitempty"`
	OAuthResourceURL      string        `json:"oauth_resource_url,omitempty"`
	OAuthExpiresAt        *time.Time    `json:"oauth_expires_at,omitempty"`
	OAuthHasRefresh       bool          `json:"oauth_has_refresh,omitempty"`
	OAuthScope            string        `json:"oauth_scope,omitempty"`
	SiteURL               string        `json:"site_url,omitempty"`
	Error                 string        `json:"error,omitempty"`
	UpdatedAt             *time.Time    `json:"updated_at,omitempty"`
}

// ResolvedSecret is an internal-only credential payload passed directly to
// daemon adapters or isolated plugin child processes. It must never be logged or serialized.
type ResolvedSecret struct {
	Provider    string
	Source      Source
	Account     string
	Secret      string
	AuthScheme  string // "bearer" for OAuth tokens, "" for provider default (API key / PAT)
	ResourceURL string // Optional OAuth MCP resource URL (e.g. https://mcp.linear.app)
	SiteURL     string // Optional discovered cloud site / API base URL (e.g. Atlassian Jira cloud)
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

// CLISessionProbe checks whether a local CLI (`gh`, `glab`, `acli`) has an active
// authenticated session whose token can be reused by Conduit.
type CLISessionProbe interface {
	Probe(ctx context.Context, provider string) (CLISessionInfo, error)
}

// DefaultProviders returns the built-in integration providers defined by Spec 020 & CON-27.
func DefaultProviders() []ProviderSpec {
	return []ProviderSpec{
		{
			ID:                    "linear",
			Label:                 "Linear",
			Description:           "Issues, projects, comments & Kanban sync (1-click Browser OAuth via MCP DCR or API key)",
			DocsHint:              "1-click Sign in with Browser or Personal API Key (lin_api_...)",
			OAuthSupported:        true,
			OAuthFlow:             OAuthFlowMCPDCRPKCE,
			OAuthResourceURL:      "https://mcp.linear.app",
			OAuthRequiresClientID: false,
		},
		{
			ID:                    "github",
			Label:                 "GitHub",
			Description:           "Pull requests, CI checks, review comments & Spec Kit (Device Flow OAuth or gh CLI session)",
			CLITool:               "gh",
			DocsHint:              "Sign in with Browser (Device Flow), `gh auth login`, or PAT (ghp_/github_pat_)",
			OAuthSupported:        true,
			OAuthFlow:             OAuthFlowDeviceFlow,
			OAuthRequiresClientID: true,
		},
		{
			ID:                    "gitlab",
			Label:                 "GitLab",
			Description:           "Merge requests, pipelines & discussions (Browser PKCE OAuth or glab CLI session)",
			CLITool:               "glab",
			DocsHint:              "Sign in with Browser (PKCE), `glab auth login`, or PAT (glpat-)",
			OAuthSupported:        true,
			OAuthFlow:             OAuthFlowPKCE,
			OAuthRequiresClientID: true,
		},
		{
			ID:                    "jira",
			Label:                 "Jira / Atlassian",
			Description:           "Workitems, sprints, comments & boards (1-click Atlassian OAuth via MCP DCR, acli CLI, or API token)",
			CLITool:               "acli",
			DocsHint:              "1-click Sign in with Browser, `acli jira auth login`, or Atlassian API Token (ATATT...)",
			OAuthSupported:        true,
			OAuthFlow:             OAuthFlowMCPDCRPKCE,
			OAuthResourceURL:      "https://mcp.atlassian.com",
			OAuthRequiresClientID: false,
		},
		{
			ID:          "clickup",
			Label:       "ClickUp",
			Description: "Tasks, spaces, lists & status sync",
			DocsHint:    "ClickUp Personal Token (pk_...)",
		},
	}
}
