// Package tools composes the Conduit MCP tool registry and per-domain tool
// procedures in the application layer over consumer-side ports (no raw SQL or
// transport dependencies).
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/protocol"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

const (
	// MaxResponseBytes caps any single MCP tool JSON payload (256 KiB).
	// Exceeding this returns ErrResultTooLarge rather than slicing JSON.
	MaxResponseBytes = 256 * 1024

	defaultSearchScanLimit = 100
	defaultSearchLimit     = 10
	maxSearchLimit         = 25
	defaultListLimit       = 25
	maxListLimit           = 100
	defaultApprovalTTL     = 15 * time.Minute
)

// MemoryProposer is satisfied by internal/memory/records.Service.
type MemoryProposer interface {
	CreateRecord(ctx context.Context, request records.CreateRequest) (records.CreateResult, error)
}

// ProjectStateWriter is satisfied by internal/projectstate/service.Service.
type ProjectStateWriter interface {
	CreateTodo(ctx context.Context, req projectsvc.CreateTodoRequest) (projectsvc.TodoResult, error)
	UpdateTodo(ctx context.Context, req projectsvc.UpdateTodoRequest) (projectsvc.TodoResult, error)
	ReorderTodos(ctx context.Context, projectID, threadID string, orderedIDs []string, now time.Time) (projectstate.TodoReorderDecision, error)
	AppendHandover(ctx context.Context, req projectsvc.AppendHandoverRequest) (projectsvc.HandoverResult, error)
	CreateNote(ctx context.Context, req projectsvc.CreateNoteRequest) (projectsvc.NoteResult, error)
	UpdateNote(ctx context.Context, req projectsvc.UpdateNoteRequest) (projectsvc.NoteResult, error)
	RecordVerification(ctx context.Context, req projectsvc.RecordVerificationRequest) (projectsvc.VerificationResult, error)
}

// AskBotRequest is passed to BotMessenger (CON-6).
type AskBotRequest struct {
	ProjectID      string
	ThreadID       string
	FromBotID      string
	TargetBot      string
	Question       string
	ContextSummary string
}

// AskBotResult is returned by BotMessenger (CON-6).
type AskBotResult struct {
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	Reply     string `json:"reply,omitempty"`
}

// BotMessenger is the consumer-side port for conduit_ask_bot (CON-6).
type BotMessenger interface {
	AskBot(ctx context.Context, req AskBotRequest) (AskBotResult, error)
}

// ApprovalGate is the consumer-side port for approval-gated actions (CON-7).
// When nil, every approval-gated call fails closed with ErrApprovalGateUnavailable.
type ApprovalGate interface {
	RequestApproval(ctx context.Context, req mcp.ApprovalRequest) (mcp.ApprovalPending, error)
}

// ApprovalConnectorInspector is optionally implemented by ApprovalGate adapters
// backed by an ExecutorRegistry so conduit_request_approval can reject tools
// without a registered connector before creating a dead approval card.
type ApprovalConnectorInspector interface {
	HasConnector(toolName mcp.ToolName) bool
	RegisteredTools() []mcp.ToolName
}

// Ports bundles all consumer-side dependencies for the Conduit MCP tool set.
type Ports struct {
	MemoryReader         compose.MemoryReader
	SnapshotReader       compose.SnapshotReader
	SnapshotRefFor       func(projectID string) compose.SnapshotRef
	MemoryProposer       MemoryProposer
	NoteStore            projectstate.NoteStore
	TodoStore            projectstate.TodoStore
	HandoverStore        projectstate.HandoverStore
	VerificationStore    projectstate.VerificationStore
	ProjectWriter        ProjectStateWriter
	BotMessenger         BotMessenger
	ApprovalGate         ApprovalGate
	ApprovalTargetLookup func(name mcp.ToolName) (ToolEntry, bool)
	ApprovalTargetList   func() []ToolEntry
	Assistant            AssistantOrchestratorPort
	Watchers             WatchersPort
	BotMemory            BotMemoryPort
	BotProfiles          BotProfilePort
	Terminals            TerminalPort
	Browser              BrowserPort
	Visuals              VisualsPort
	Voice                VoicePort
	PM                   PMStoriesPort
	Plugins              PluginToolsPort
	Redactor             redaction.Redactor
	Now                  func() time.Time
}

// TargetHints holds optional caller-supplied scope hints parsed from tool
// arguments before policy evaluation.
type TargetHints struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
}

// RichResult lets a tool return compact JSON metadata alongside native MCP
// content blocks (for example, type:"image" screenshots) so binary/base64 data
// is never stuffed into JSON text blocks.
type RichResult struct {
	Metadata any
	Content  []protocol.ContentItem
}

// ToolError represents an expected domain/validation rejection inside an
// authorized tool call.
type ToolError struct {
	Code    string `json:"error_code"`
	Message string `json:"message"`
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ToolEntry binds a ToolSpec to its port availability check and handler.
type ToolEntry struct {
	Spec                 mcp.ToolSpec
	PortAvailable        func(Ports) bool
	ValidateApprovalArgs func(rawArgs json.RawMessage) (actionArgs json.RawMessage, rationale string, err error)
	Execute              func(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error)
	// ApprovalSummary makes the summary of the approval card, when the name of
	// the tool does not say enough.
	ApprovalSummary func(args json.RawMessage) string
	// ForeignArgs marks arguments that a plugin defines: a project_id among them
	// is not a project of Conduit.
	ForeignArgs bool
}

// TargetHints returns the scope that the arguments ask for.
func (e ToolEntry) TargetHints(rawArgs json.RawMessage) TargetHints {
	if e.ForeignArgs {
		return TargetHints{}
	}
	return ExtractTargetHints(rawArgs)
}

// Registry owns the catalog of Conduit MCP tools.
type Registry struct {
	mu      sync.Mutex
	ports   Ports
	ordered []ToolEntry
	byName  map[mcp.ToolName]ToolEntry
}

// NewRegistry constructs the default CON-4 MCP tool registry backed by ports.
func NewRegistry(ports Ports) *Registry {
	r := &Registry{
		ports:  ports,
		byName: make(map[mcp.ToolName]ToolEntry),
	}
	if r.ports.ApprovalTargetLookup == nil {
		r.ports.ApprovalTargetLookup = r.Lookup
	}
	if r.ports.ApprovalTargetList == nil {
		r.ports.ApprovalTargetList = r.Entries
	}
	for _, group := range [][]ToolEntry{
		memoryTools(),
		noteTools(),
		todoTools(),
		verificationTools(),
		collabTools(),
		botTools(),
		assistantTools(),
		watcherTools(),
		terminalTools(),
		browserTools(),
		visualTools(),
		voiceTools(),
		pmTools(),
		externalApprovalTools(),
	} {
		for _, entry := range group {
			r.Register(entry)
		}
	}
	return r
}

// Register adds or replaces a tool entry (refusing any forbidden tool).
func (r *Registry) Register(entry ToolEntry) {
	if entry.Spec.Forbidden || entry.Spec.Name == mcp.ToolPRMerge || entry.Spec.RequiredCapability == mcp.CapPRMerge {
		return
	}
	if _, exists := r.byName[entry.Spec.Name]; !exists {
		r.ordered = append(r.ordered, entry)
	} else {
		for i := range r.ordered {
			if r.ordered[i].Spec.Name == entry.Spec.Name {
				r.ordered[i] = entry
				break
			}
		}
	}
	r.byName[entry.Spec.Name] = entry
}

// Ports returns a snapshot copy of the registry's configured ports.
func (r *Registry) Ports() Ports {
	var snap Ports
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		snap = r.ports
		return nil
	})
	return snap
}

// UpdatePorts atomically updates the registry's backing ports (for example
// after the daemon acquires the single-writer lock and opens Turso).
func (r *Registry) UpdatePorts(fn func(*Ports)) {
	if fn == nil {
		return
	}
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		fn(&r.ports)
		return nil
	})
}

// Entries returns the tools of Conduit and those of the plugins that run now.
func (r *Registry) Entries() []ToolEntry {
	out := make([]ToolEntry, len(r.ordered))
	copy(out, r.ordered)
	return append(out, pluginTools(r.Ports())...)
}

func (r *Registry) Lookup(name mcp.ToolName) (ToolEntry, bool) {
	if e, ok := r.byName[name]; ok {
		return e, true
	}
	return pluginTool(r.Ports(), name)
}

// ExtractTargetHints inspects top-level project_id/thread_id/worktree_id fields
// from raw tool arguments.
func ExtractTargetHints(rawArgs json.RawMessage) TargetHints {
	if len(rawArgs) == 0 {
		return TargetHints{}
	}
	var fields struct {
		ProjectID  string `json:"project_id"`
		ThreadID   string `json:"thread_id"`
		WorktreeID string `json:"worktree_id"`
	}
	_ = json.Unmarshal(rawArgs, &fields)
	return TargetHints{
		ProjectID:  strings.TrimSpace(fields.ProjectID),
		ThreadID:   strings.TrimSpace(fields.ThreadID),
		WorktreeID: strings.TrimSpace(fields.WorktreeID),
	}
}

// EncodeBoundedResponse marshals value to JSON and enforces MaxResponseBytes
// without truncating JSON mid-document.
func EncodeBoundedResponse(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode mcp tool result: %w", err)
	}
	if len(encoded) > MaxResponseBytes {
		return "", fmt.Errorf("%w: %d bytes (limit %d); narrow query or lower limit", mcp.ErrResultTooLarge, len(encoded), MaxResponseBytes)
	}
	return string(encoded), nil
}

// RequestApprovalForCall creates a tamper-resistant, hash-bound ApprovalRequest
// through the configured ApprovalGate port. Always fails closed when nil.
func RequestApprovalForCall(ctx context.Context, ports Ports, lease mcp.SessionLease, toolName mcp.ToolName, rawArgs json.RawMessage, rationale string) (mcp.ApprovalPending, error) {
	if ports.ApprovalGate == nil {
		return mcp.ApprovalPending{}, mcp.ErrApprovalGateUnavailable
	}
	red := ports.redactor()
	canonicalArgs, err := canonicalRedactedJSON(rawArgs, red)
	if err != nil {
		return mcp.ApprovalPending{}, err
	}
	redactedRationale := ""
	if strings.TrimSpace(rationale) != "" {
		redactedRationale = red.Redact(strings.TrimSpace(rationale)).Text
	}
	summary := ""
	if ports.ApprovalTargetLookup != nil {
		if entry, ok := ports.ApprovalTargetLookup(toolName); ok && entry.ApprovalSummary != nil {
			summary = entry.ApprovalSummary(rawArgs)
		}
	}
	now := ports.now()
	req := mcp.ApprovalRequest{
		LeaseID:           lease.ID,
		ProjectID:         lease.ProjectID,
		ThreadID:          lease.ThreadID,
		BotID:             lease.BotID,
		ToolName:          toolName,
		CanonicalArgsJSON: canonicalArgs,
		BindingHash:       mcp.ComputeApprovalBindingHash(toolName, canonicalArgs, lease.ProjectID, lease.ThreadID, lease.BotID),
		AgentRationale:    redactedRationale,
		OwnerSummary:      summary,
		CreatedAt:         now,
		ExpiresAt:         now.Add(defaultApprovalTTL),
	}
	return ports.ApprovalGate.RequestApproval(ctx, req)
}

func (p Ports) redactor() redaction.Redactor {
	if p.Redactor != nil {
		return p.Redactor
	}
	return redaction.Policy{}
}

func (p Ports) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func canonicalRedactedJSON(raw json.RawMessage, red redaction.Redactor) (string, error) {
	if len(raw) == 0 {
		return "{}", nil
	}
	// Numbers keep their digits: a large id must not change between the card and
	// the call.
	var parsed any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&parsed) != nil {
		return "", &ToolError{Code: "invalid_arguments", Message: "arguments must be valid JSON"}
	}
	cleaned := redactAny(parsed, red)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func redactAny(v any, red redaction.Redactor) any {
	switch x := v.(type) {
	case string:
		return red.Redact(x).Text
	case []any:
		res := make([]any, len(x))
		for i, item := range x {
			res[i] = redactAny(item, red)
		}
		return res
	case map[string]any:
		res := make(map[string]any, len(x))
		for k, item := range x {
			res[red.Redact(k).Text] = redactAny(item, red)
		}
		return res
	default:
		return v
	}
}

func decodeStrictArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &ToolError{Code: "invalid_arguments", Message: fmt.Sprintf("invalid tool arguments: %v", err)}
	}
	return nil
}

func clampLimit(requested, fallback, ceiling int) int {
	if requested <= 0 {
		return fallback
	}
	if requested > ceiling {
		return ceiling
	}
	return requested
}

// IsToolError reports whether err is a structured domain/validation ToolError.
func IsToolError(err error) (*ToolError, bool) {
	var te *ToolError
	if errors.As(err, &te) && te != nil {
		return te, true
	}
	return nil, false
}

func mapProjectStateErr(err error) error {
	switch {
	case errors.Is(err, projectstate.ErrNotFound):
		return &ToolError{Code: "not_found", Message: err.Error()}
	case errors.Is(err, projectstate.ErrVersionConflict):
		return &ToolError{Code: "version_conflict", Message: err.Error()}
	case errors.Is(err, projectstate.ErrDuplicateSlug):
		return &ToolError{Code: "duplicate_slug", Message: err.Error()}
	case errors.Is(err, projectstate.ErrVerificationNotFound):
		return &ToolError{Code: "verification_not_found", Message: err.Error()}
	case errors.Is(err, projectstate.ErrInvalidRequest):
		return &ToolError{Code: "invalid_arguments", Message: err.Error()}
	default:
		return err
	}
}
