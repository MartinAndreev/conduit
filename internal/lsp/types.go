// Package lsp defines domain types, declarative LSP server profiles, and typed
// errors for Conduit's Go daemon LSP bridge. It performs no I/O.
package lsp

import "errors"

var (
	ErrNoProfileForFile  = errors.New("no lsp profile configured for file language")
	ErrServerUnavailable = errors.New("lsp server executable is not installed")
	ErrInvalidPath       = errors.New("file path escapes allowed worktree root")
	ErrClosed            = errors.New("lsp service is shutting down")
)

// Profile declares one language server profile (built-in, user-level, or plugin).
type Profile struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	LanguageIDs    []string       `json:"language_ids"`
	Extensions     []string       `json:"extensions"`
	Command        string         `json:"command"`
	Args           []string       `json:"args,omitempty"`
	RootMarkers    []string       `json:"root_markers,omitempty"`
	InitOptions    map[string]any `json:"init_options,omitempty"`
	Source         string         `json:"source,omitempty"`
	InstallHint    string         `json:"install_hint,omitempty"`
	Installed      bool           `json:"installed"`
	ExecutablePath string         `json:"executable_path,omitempty"`
	Running        bool           `json:"running,omitempty"`
}

// Position is a 0-based LSP line/character coordinate.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range spans Start..End in 0-based LSP coordinates.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Diagnostic represents one compiler/linter diagnostic from an LSP server.
type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity"` // 1=Error, 2=Warning, 3=Info, 4=Hint
	Code     string `json:"code,omitempty"`
	Source   string `json:"source,omitempty"`
	Message  string `json:"message"`
}

// CompletionItem represents one LSP autocomplete candidate.
type CompletionItem struct {
	Label         string `json:"label"`
	Kind          int    `json:"kind,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Documentation string `json:"documentation,omitempty"`
	InsertText    string `json:"insert_text,omitempty"`
}

// Location is a go-to-definition target resolved to a worktree-relative path when inside root.
type Location struct {
	URI      string `json:"uri"`
	Path     string `json:"path,omitempty"`
	External bool   `json:"external,omitempty"`
	Range    Range  `json:"range"`
}

// HoverResult holds markdown/plain hover documentation at a cursor position,
// plus an optional worktree-local go-to-definition target when the symbol is owned by this workspace.
type HoverResult struct {
	Contents   string    `json:"contents"`
	Range      *Range    `json:"range,omitempty"`
	Definition *Location `json:"definition,omitempty"`
}

// SignatureParameter describes one parameter in an LSP SignatureInformation.
type SignatureParameter struct {
	Label         string `json:"label"`
	Documentation string `json:"documentation,omitempty"`
}

// SignatureHelpResult holds active function call signature + parameter docs.
type SignatureHelpResult struct {
	Label           string               `json:"label"`
	Documentation   string               `json:"documentation,omitempty"`
	Parameters      []SignatureParameter `json:"parameters,omitempty"`
	ActiveParameter int                  `json:"active_parameter"`
}

// ServerStatus tells whether a file has a language server.
type ServerStatus string

const (
	ServerReady        ServerStatus = "ready"
	ServerNoProfile    ServerStatus = "no_profile"
	ServerNotInstalled ServerStatus = "not_installed"
	ServerFailed       ServerStatus = "failed"
)

// SyncResult returns active server metadata plus current diagnostics for a file.
type SyncResult struct {
	ProfileID   string       `json:"profile_id,omitempty"`
	ServerName  string       `json:"server_name,omitempty"`
	LanguageID  string       `json:"language_id,omitempty"`
	Status      ServerStatus `json:"status"`
	InstallHint string       `json:"install_hint,omitempty"`
	Available   bool         `json:"available"`
	Reason      string       `json:"reason,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}
