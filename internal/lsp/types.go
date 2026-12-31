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
	Filenames      []string       `json:"filenames,omitempty"`
	Command        string         `json:"command"`
	Args           []string       `json:"args,omitempty"`
	RootMarkers    []string       `json:"root_markers,omitempty"`
	InitOptions    map[string]any `json:"init_options,omitempty"`
	Source         string         `json:"source,omitempty"`
	InstallHint    string         `json:"install_hint,omitempty"`
	Installed      bool           `json:"installed"`
	ExecutablePath string         `json:"executable_path,omitempty"`
	Running        bool           `json:"running,omitempty"`
	Plugin         *PluginRef     `json:"plugin,omitempty"`
	Overlaps       []FileOverlap  `json:"overlaps,omitempty"`
}

// PluginRef names the plugin that a profile comes from.
type PluginRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Dir is the folder of the plugin and ContentHash identifies its files.
	Dir         string `json:"-"`
	ContentHash string `json:"-"`
}

// FileOverlap names files of a profile that another server takes first.
type FileOverlap struct {
	// Files is an extension with its dot, or a whole file name.
	Files      string `json:"files"`
	ServerName string `json:"server_name"`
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

// TextEdit describes a single LSP range replacement in a document.
type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"new_text"`
}

// FileTextEdits groups edits targeting a single worktree-relative file.
type FileTextEdits struct {
	URI        string     `json:"uri,omitempty"`
	Path       string     `json:"path"`
	Edits      []TextEdit `json:"edits"`
	NewContent string     `json:"new_content,omitempty"`
	// ContentHash is of the saved file, when the edits were written to disk.
	ContentHash string `json:"content_hash,omitempty"`
}

// WorkspaceEdit groups text edits across one or more files.
type WorkspaceEdit struct {
	Files []FileTextEdits `json:"files"`
}

// FormatOptions configures textDocument/formatting.
type FormatOptions struct {
	TabSize      int  `json:"tab_size"`
	InsertSpaces bool `json:"insert_spaces"`
}

// FormatResult returns both structured edits and the resulting formatted document text.
type FormatResult struct {
	Edits     []TextEdit `json:"edits"`
	Formatted string     `json:"formatted"`
	Changed   bool       `json:"changed"`
}

// CodeAction represents one LSP Quick Fix / Refactoring action.
type CodeAction struct {
	Title       string         `json:"title"`
	Kind        string         `json:"kind,omitempty"`
	IsPreferred bool           `json:"is_preferred,omitempty"`
	Edit        *WorkspaceEdit `json:"edit,omitempty"`
}

// DocumentSymbol represents an outline symbol (function, class, type, method, etc.).
type DocumentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail,omitempty"`
	Kind           int              `json:"kind"`
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selection_range"`
	ContainerName  string           `json:"container_name,omitempty"`
	Children       []DocumentSymbol `json:"children,omitempty"`
}

// RenameResult reports the files updated by textDocument/rename.
type RenameResult struct {
	Files         []FileTextEdits `json:"files"`
	FilesModified int             `json:"files_modified"`
	EditsApplied  int             `json:"edits_applied"`
}
