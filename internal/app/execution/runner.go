package execution

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/app"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/events"
	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/id"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// DefaultCloseTimeout bounds session.Close during cleanup even when the caller
// context has already been cancelled.
const DefaultCloseTimeout = 10 * time.Second

// globalHomeProjectID stands for the project where one is required, in chats
// that belong to no project.
const globalHomeProjectID = "_global_home"

var (
	// ErrNilProvider reports a lifecycle call without a harness provider.
	ErrNilProvider = errors.New("app execution: provider is required")
	// ErrInvalidRunRequest reports missing required fields in RunTurnRequest or
	// RunMemoryAuditRequest before any I/O is attempted.
	ErrInvalidRunRequest = errors.New("app execution: invalid run request")
)

// ProposalRecorder records memory proposals extracted from an agent's final
// report (spec 012 task 5.1). proposals.Service satisfies this port.
type ProposalRecorder interface {
	RecordProposals(ctx context.Context, request proposals.RecordRequest) (proposals.RecordResult, error)
}

// MemoryAuditor reads audit material and records audit agent suggestions
// (spec 012 task 5.5). audit.Service satisfies this port.
type MemoryAuditor interface {
	AuditMaterial(ctx context.Context, request audit.MaterialRequest) (audit.Material, error)
	RecordSuggestions(ctx context.Context, request audit.RecordRequest) (audit.RecordResult, error)
}

// BotContextComposer resolves an effective bot profile (with .conduit/ trust
// gate) and renders SOUL.md + 2-layer Bot Memory + active SKILL.md context.
// appbots.Service satisfies this port.
type BotContextComposer interface {
	ComposeBotContext(ctx context.Context, req appbots.ComposeContextRequest) (domainbots.RenderedBotContext, domainbots.EffectiveBotProfile, error)
}

// WorktreeFencer verifies canonical worktree path, git toplevel, branch, and
// scope before opening a harness session (CON-8 / spec 017).
type WorktreeFencer interface {
	FenceWorktreeForRun(ctx context.Context, projectID, threadID, worktreeID string) (canonicalPath string, headSHA string, err error)
}

// TurnTelemetryRecorder records per-turn token, cost, duration, and error
// telemetry into Conduit's durable quota/telemetry store.
type TurnTelemetryRecorder interface {
	Record(ctx context.Context, ev projectstate.TelemetryEvent) (projectstate.TelemetryEvent, error)
}

// TurnUsageTotals accumulates token and cost counters observed during one turn.
type TurnUsageTotals struct {
	InputTokens            int64
	OutputTokens           int64
	CacheReadTokens        int64
	CacheWriteTokens       int64
	ContextWindowTokens    int64
	ContextOccupancyTokens int64
	CostMicroUSD           int64
}

// Runner owns the single-turn session lifecycle procedures (spec 003 Slice A):
// RunTurn and RunMemoryAudit.
type Runner struct {
	Dispatch    Service
	Persistence app.Persistence
	// Sessions is optional; when wired, closeSession transitions the persisted
	// sessions.Record.State from "open" to "closed" after session.Close.
	Sessions  sessions.Repository
	Events    events.Appender
	Proposals ProposalRecorder
	Audit     MemoryAuditor
	Redactor  redaction.Redactor
	// Bots is optional; when wired and RunTurnRequest.BotID is set, RunTurn
	// composes SOUL.md + 2-layer Bot Memory + SKILL.md and enforces the
	// .conduit/ repo trust gate on workspace writability and MCP capabilities.
	Bots BotContextComposer
	// WorktreeFencer is optional; when wired and RunTurnRequest.WorktreeID is
	// set, RunTurn enforces canonical path + branch fencing before OpenSession.
	WorktreeFencer WorktreeFencer
	// Telemetry is optional; when wired, RunTurn records one durable
	// TelemetryTurn (or TelemetryError) event per executed turn.
	Telemetry TurnTelemetryRecorder
	// SessionPool is optional; when wired and RunTurnRequest.PoolKey is set,
	// RunTurn reuses warm per-(conversation, bot) sessions across turns and
	// enables live mid-turn Steer dispatch.
	SessionPool *SessionPool
	// PermissionBridge is optional; when wired, live provider.PermissionRequestedEvent
	// emissions create 1-click Conduit Approval Cards and forward human
	// Allow/Deny clicks back to session.RespondPermission.
	PermissionBridge *PermissionBridge
	// MCPRuntime and MCPBridgeBinary wire per-session capability-scoped MCP
	// servers into RunTurn when RunTurnRequest.EnableMCP is true (CON-4).
	MCPRuntime      *appmcp.Runtime
	MCPBridgeBinary string
	// ViewerExtensions is optional; it lists the types of files that plugins show
	// in the chat right now.
	ViewerExtensions func() []string
	Now              func() time.Time
	NewID            func(prefix string) (string, error)
	NewMarker        func() (render.Marker, error)
	CloseTimeout     time.Duration
}

func fileViewersInstruction(extensions []string) string {
	return "## Files in the chat\n" +
		"Conduit can show these types of project files inside this chat: " + strings.Join(extensions, ", ") + ". " +
		"To show one, write `::conduit-file{path=\"models/part.stl\" title=\"Part\"}` on its own line in your reply, with the path from the root of the project. " +
		"Do it for a file that you made or that the user asks to see, not for every file that you mention."
}

// RunTurnRequest describes one headless single-turn execution.
type RunTurnRequest struct {
	ProjectID      string
	WorkspaceDir   string
	ReadOnly       bool
	Model          provider.ModelSelection
	ResultContract provider.ResultContractRef
	PermissionMode provider.PermissionMode
	Parts          []provider.InputPart
	Memory         MemoryOptions
	// RecordProposals extracts and records conduit-memory blocks from the
	// complete final report (task 5.1) when Runner.Proposals is wired.
	RecordProposals bool
	BaseCommit      string
	Author          string
	// MCP session context (CON-4) & Bot profile context (CON-5): ThreadID,
	// WorktreeID, BotID, Role, and BotSkills bind the ephemeral MCP lease and
	// optional bot persona/memory stack.
	ThreadID           string
	WorktreeID         string
	BotID              string
	Role               domainmcp.Role
	ScopeKind          domainmcp.ScopeKind
	BotSkills          []domainbots.SkillID
	DeniedCapabilities []domainmcp.Capability
	EnableMCP          bool
	RunTimeout         time.Duration
	// ConversationID is the chat that shows approval cards of this turn. Empty
	// means the group chat of ThreadID.
	ConversationID string
	// Unattended marks a turn that no human started (schedule, automation,
	// watcher), so its permission requests are denied instead of shown.
	Unattended bool
	// Optional explicit IDs; empty values are generated via Runner.NewID.
	RunID        sessions.RunID
	AttemptID    sessions.AttemptID
	AssignmentID sessions.AssignmentID
	SessionID    sessions.ID
	IntentID     domainexec.IntentID
	// Optional warm session pool key. When Runner.SessionPool is wired and
	// PoolKey is non-nil, RunTurn reuses idle warm sessions and keeps healthy
	// sessions warm for subsequent turns and mid-turn Steer.
	PoolKey *SessionPoolKey
	// OnEvent is an optional read-only observer invoked for each provider event
	// after observation (e.g. CLI progress rendering).
	OnEvent func(provider.ProviderEvent)
}

// CleanupResult reports session.Close separately from turn execution so
// cleanup failures never hide a completed report or pretend quiescence.
type CleanupResult struct {
	Attempted bool
	Result    provider.CloseSessionResult
	Err       error
}

// RunTurnResult is the structured outcome of RunTurn. Dispatch, Report,
// Proposals, JournalIncomplete and Cleanup remain distinct facts.
type RunTurnResult struct {
	SessionID         sessions.ID
	AdapterSessionID  provider.AdapterSessionID
	Assignment        provider.AssignmentRef
	IntentID          domainexec.IntentID
	Capabilities      provider.CapabilitySnapshot
	Dispatch          DispatchResult
	Report            FinalReportDecision
	ResultCandidate   *provider.ResultCandidate
	EventCount        int
	JournalIncomplete bool
	JournalErr        error
	ProposalsRecorded bool
	ProposalsSkipped  string
	Proposals         proposals.RecordResult
	ProposalsErr      error
	BotProfile        *domainbots.EffectiveBotProfile
	Usage             TurnUsageTotals
	ContextReport     *provider.ContextUsageReport
	DurationMS        int64
	ReusedWarmSession bool
	RateLimit         *RateLimitInfo
	// DeniedPermissions lists what the harness asked for and Conduit refused
	// without a human decision.
	DeniedPermissions []DeniedPermission
	Cleanup           CleanupResult
}

// RunTurn executes one bounded single-turn lifecycle:
// validate -> OpenSession -> subscribe Events -> persist session + opened ->
// Dispatch.StartTurn (with memory composition) -> observe & journal redacted
// ProviderEvents until terminal -> assemble FinalReport -> optional 5.1
// RecordProposals -> bounded CloseSession.
func (r Runner) RunTurn(ctx context.Context, p provider.Provider, req RunTurnRequest) (RunTurnResult, error) {
	if err := r.validateRunTurn(p, req); err != nil {
		return RunTurnResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return RunTurnResult{}, err
	}

	ids, err := r.allocateIDs(req)
	if err != nil {
		return RunTurnResult{}, err
	}
	permMode := req.PermissionMode
	if permMode == "" {
		permMode = provider.PermissionDeny
	}
	contract := req.ResultContract
	if contract.Requested == "" {
		contract.Requested = provider.SchemaNone
	}

	writable := !req.ReadOnly
	effectiveBotID := strings.TrimSpace(req.BotID)
	effectiveRole := req.Role
	deniedCaps := slices.Clone(req.DeniedCapabilities)
	turnParts := slices.Clone(req.Parts)
	memOpts := req.Memory

	scopeKind := req.ScopeKind
	if scopeKind == "" {
		scopeKind = domainmcp.ScopeProjectThread
	}

	if r.WorktreeFencer != nil && strings.TrimSpace(req.WorktreeID) != "" && scopeKind != domainmcp.ScopeGlobalHome {
		canonPath, headSHA, ferr := r.WorktreeFencer.FenceWorktreeForRun(ctx, req.ProjectID, req.ThreadID, req.WorktreeID)
		if ferr != nil {
			return RunTurnResult{
				SessionID:  ids.sessionID,
				Assignment: ids.assignment,
				IntentID:   ids.intentID,
			}, fmt.Errorf("worktree fencing failed: %w", ferr)
		}
		if strings.TrimSpace(canonPath) != "" {
			req.WorkspaceDir = canonPath
		}
		if strings.TrimSpace(req.BaseCommit) == "" && strings.TrimSpace(headSHA) != "" {
			req.BaseCommit = headSHA
		}
	}

	var resolvedBot *domainbots.EffectiveBotProfile
	if r.Bots != nil && effectiveBotID != "" {
		botProject := appbots.ProjectRef{
			ProjectID: req.ProjectID,
			RepoRoot:  req.WorkspaceDir,
		}
		if scopeKind == domainmcp.ScopeGlobalHome {
			// Global Bot Home Chat operates strictly outside any project context:
			// never load project Bot Memory or repository .conduit/ definitions.
			botProject = appbots.ProjectRef{}
		}
		renderedBot, botProfile, berr := r.Bots.ComposeBotContext(ctx, appbots.ComposeContextRequest{
			BotID:         effectiveBotID,
			Project:       botProject,
			ExtraSkillIDs: req.BotSkills,
		})
		if berr != nil {
			return RunTurnResult{
				SessionID:  ids.sessionID,
				Assignment: ids.assignment,
				IntentID:   ids.intentID,
			}, fmt.Errorf("compose bot context: %w", berr)
		}
		resolvedBot = &botProfile
		effectiveBotID = botProfile.Handle
		if effectiveRole == "" {
			effectiveRole = botProfile.Role
		}
		// Trust gate and bot profile read-only constraints strictly narrow
		// writability and MCP capabilities (never widen them).
		if !botProfile.WorkspaceWritable {
			writable = false
		}
		for _, dc := range botProfile.DeniedCapabilities {
			if !slices.Contains(deniedCaps, dc) {
				deniedCaps = append(deniedCaps, dc)
			}
		}
		if strings.TrimSpace(renderedBot.Text) != "" {
			// InputContext is reserved for spec-012 Project Memory manifests;
			// bot persona/memory/skills enter as a marker-delimited instruction
			// part so dispatch accounts for its tokens alongside req.Parts.
			turnParts = append([]provider.InputPart{{Kind: provider.InputInstruction, Text: renderedBot.Text}}, turnParts...)
		}
	}

	// Attempt warm session reuse when SessionPool + PoolKey are configured.
	var (
		pooledEntry      *PooledSession
		reusedWarm       bool
		session          provider.Session
		stream           provider.EventStream
		sessionPersisted bool
		mcpLease         *appmcp.LeaseHandle
		out              RunTurnResult
	)
	if r.SessionPool != nil && req.PoolKey != nil {
		if entry, ok := r.SessionPool.CheckoutIdle(*req.PoolKey); ok {
			pooledEntry = entry
			reusedWarm = true
			session = entry.Session
			stream = entry.Stream
			mcpLease = entry.MCPLease
			ids.sessionID = entry.SessionID
			ids.assignment = entry.Assignment
			sessionPersisted = true
			out = RunTurnResult{
				SessionID:         entry.SessionID,
				AdapterSessionID:  session.Ref().AdapterSessionID,
				Assignment:        entry.Assignment,
				IntentID:          ids.intentID,
				Capabilities:      entry.Capabilities,
				BotProfile:        resolvedBot,
				ReusedWarmSession: true,
			}
		}
	}

	if !reusedWarm {
		openReq := provider.OpenSessionRequest{
			RequestID:      provider.RequestID(ids.openRequestID),
			Assignment:     ids.assignment,
			Workspace:      provider.WorkspaceBinding{WorkspaceID: provider.WorkspaceID(req.ProjectID), Path: req.WorkspaceDir, Writable: writable},
			Model:          req.Model,
			ResultContract: contract,
			PermissionMode: permMode,
		}

		if req.EnableMCP {
			if r.MCPRuntime == nil || strings.TrimSpace(r.MCPBridgeBinary) == "" {
				return RunTurnResult{}, fmt.Errorf("%w: mcp runtime and bridge binary are required when EnableMCP is true", ErrMissingPort)
			}
			var err error
			leaseProjectID := req.ProjectID
			leaseThreadID := req.ThreadID
			leaseWorktreeID := req.WorktreeID
			if scopeKind == domainmcp.ScopeGlobalHome {
				leaseProjectID = ""
				leaseThreadID = ""
				leaseWorktreeID = ""
			}
			mcpLease, err = r.MCPRuntime.OpenLease(ctx, appmcp.OpenLeaseRequest{
				BotID:              effectiveBotID,
				Role:               effectiveRole,
				ScopeKind:          scopeKind,
				ProjectID:          leaseProjectID,
				ThreadID:           leaseThreadID,
				WorktreeID:         leaseWorktreeID,
				RunID:              string(ids.assignment.RunID),
				AttemptID:          string(ids.assignment.AttemptID),
				BaseCommit:         req.BaseCommit,
				SessionID:          string(ids.sessionID),
				DeniedCapabilities: deniedCaps,
				RequireActiveTurn:  true,
				RunTimeout:         req.RunTimeout,
				RequireHarnessPID:  true,
			})
			if err != nil {
				return RunTurnResult{
					SessionID:  ids.sessionID,
					Assignment: ids.assignment,
					IntentID:   ids.intentID,
				}, fmt.Errorf("open mcp lease: %w", err)
			}
			mcpCfg, err := mcpLease.ServerConfig(r.MCPBridgeBinary)
			if err != nil {
				_ = mcpLease.Revoke("server_config_failed")
				return RunTurnResult{
					SessionID:  ids.sessionID,
					Assignment: ids.assignment,
					IntentID:   ids.intentID,
				}, fmt.Errorf("build mcp server config: %w", err)
			}
			if r.MCPRuntime.Registry() != nil && r.MCPRuntime.Registry().Ports().Visuals != nil && !slices.Contains(deniedCaps, domainmcp.CapVisualRender) {
				turnParts = append([]provider.InputPart{{
					Kind: provider.InputInstruction,
					Text: "## Inline chat visuals\n" +
						"Conduit can render interactive HTML visuals (charts, diagrams, galleries, grids, comparison tables, reports, or UI mockups) inline inside this chat. " +
						"When a visual would help answer the user's request, call the MCP tool `conduit_render_visual` with a clean, self-contained HTML document styled with host CSS variables " +
						"(`--background`, `--foreground`, `--card`, `--panel`, `--border`, `--muted-foreground`, `--primary`, `--font-sans`, `--font-mono`, `--chart-1`..`--chart-5`), " +
						"then place the returned `::conduit-visual{id=\"...\" title=\"...\"}` directive on its own line in your reply.",
				}}, turnParts...)
			}
			openReq.MCPServers = []provider.MCPServerConfig{mcpCfg}
			openReq.OnProcessStarted = mcpLease.AttachHarnessPID
		}
		if r.ViewerExtensions != nil {
			if extensions := r.ViewerExtensions(); len(extensions) > 0 {
				turnParts = append([]provider.InputPart{{Kind: provider.InputInstruction, Text: fileViewersInstruction(extensions)}}, turnParts...)
			}
		}

		opened, err := p.OpenSession(ctx, openReq)
		if err != nil {
			if mcpLease != nil {
				_ = mcpLease.Revoke("open_session_failed")
			}
			return RunTurnResult{
				SessionID:  ids.sessionID,
				Assignment: ids.assignment,
				IntentID:   ids.intentID,
			}, fmt.Errorf("open harness session: %w", err)
		}
		session = opened.Session
		if mcpLease != nil {
			if reporter, ok := session.(provider.ProcessPIDReporter); ok {
				if pid := reporter.RootPID(); pid > 0 {
					mcpLease.AttachHarnessPID(pid)
				}
			}
		}
		out = RunTurnResult{
			SessionID:        ids.sessionID,
			AdapterSessionID: session.Ref().AdapterSessionID,
			Assignment:       ids.assignment,
			IntentID:         ids.intentID,
			Capabilities:     session.Capabilities(),
			BotProfile:       resolvedBot,
		}

		stream, err = session.Events(ctx, provider.EventCursor{})
		if err != nil {
			if mcpLease != nil {
				_ = mcpLease.Revoke("events_subscribe_failed")
			}
			out.Cleanup = r.closeSession(session, ids.sessionID, ids.assignment.RunID, ids.closeRequestID, false, &out)
			return out, fmt.Errorf("subscribe session events: %w", err)
		}

		if err := r.persistOpenedSession(ctx, ids, session, out.Capabilities); err != nil {
			_ = stream.Close()
			if mcpLease != nil {
				_ = mcpLease.Revoke("persist_session_failed")
			}
			out.Cleanup = r.closeSession(session, ids.sessionID, ids.assignment.RunID, ids.closeRequestID, false, &out)
			return out, err
		}
		sessionPersisted = true

		if r.SessionPool != nil && req.PoolKey != nil {
			capturedSession := session
			capturedStream := stream
			capturedLease := mcpLease
			capturedSessionID := ids.sessionID
			capturedRunID := ids.assignment.RunID
			capturedCloseReqID := ids.closeRequestID
			pooledEntry = &PooledSession{
				Key:          *req.PoolKey,
				Session:      capturedSession,
				Stream:       capturedStream,
				SessionID:    capturedSessionID,
				Assignment:   ids.assignment,
				Capabilities: out.Capabilities,
				MCPLease:     capturedLease,
				CloseFunc: func() {
					_ = capturedStream.Close()
					if capturedLease != nil {
						_ = capturedLease.Revoke("session_closed")
					}
					var dummy RunTurnResult
					_ = r.closeSession(capturedSession, capturedSessionID, capturedRunID, capturedCloseReqID, true, &dummy)
				},
			}
			r.SessionPool.RegisterActive(pooledEntry)
		}
	}

	finalizeTurn := func(reusable bool) {
		if mcpLease != nil {
			mcpLease.UnbindTurn(string(ids.intentID))
		}
		if pooledEntry != nil && r.SessionPool != nil {
			r.SessionPool.Release(pooledEntry, reusable)
			return
		}
		if stream != nil {
			_ = stream.Close()
		}
		if mcpLease != nil {
			_ = mcpLease.Revoke("session_closed")
		}
		out.Cleanup = r.closeSession(session, ids.sessionID, ids.assignment.RunID, ids.closeRequestID, sessionPersisted, &out)
	}

	if memOpts.Mode == MemoryModeCompose && memOpts.WorkspaceDir == "" {
		memOpts.WorkspaceDir = req.WorkspaceDir
	}
	// CON-4 H2: Bind the turn BEFORE Dispatch.StartTurn delivers the prompt so
	// a fast model's immediate MCP tool call never hits turn_inactive.
	if mcpLease != nil {
		mcpLease.BindTurn(string(ids.intentID))
	}
	dispRes, dispErr := r.Dispatch.StartTurn(ctx, session, StartTurnRequest{
		IntentID:       ids.intentID,
		SessionID:      ids.sessionID,
		Session:        session.Ref(),
		Current:        ids.assignment,
		ResultContract: contract,
		Parts:          turnParts,
		Memory:         memOpts,
	})
	out.Dispatch = dispRes
	if dispErr != nil {
		if rl := ClassifyRateLimit(out.Capabilities.ProviderName, dispErr.Error(), "", r.now()); rl.Limited {
			out.RateLimit = &rl
		}
		finalizeTurn(false)
		return out, dispErr
	}
	if dispRes.Kind != ResultDispatched || dispRes.Dispatch.IntentState != domainexec.StateAccepted {
		finalizeTurn(false)
		return out, nil
	}

	startedAt := r.now()
	turnID := dispRes.Dispatch.Outcome.AdapterTurnID
	if mcpLease != nil {
		mcpLease.AttachAdapterTurnID(string(ids.intentID), string(turnID))
	}
	if pooledEntry != nil && r.SessionPool != nil && req.PoolKey != nil {
		r.SessionPool.SetActiveTurn(*req.PoolKey, pooledEntry, turnID)
	}
	permissions := r.newTurnPermissions(ctx, session, req, writable)
	streamErr := r.observeTurnStream(ctx, permissions, stream, ids.sessionID, ids.assignment.RunID, turnID, req.OnEvent, &out)
	out.DeniedPermissions = permissions.Finish()
	out.DurationMS = r.now().Sub(startedAt).Milliseconds()
	if out.DurationMS < 0 {
		out.DurationMS = 0
	}

	r.appendTurnFinished(ids.sessionID, ids.assignment.RunID, turnID, &out)
	r.recordTurnTelemetry(req, ids, &out, streamErr)

	if req.RecordProposals && r.Proposals != nil {
		r.recordProposalsIfEligible(ctx, req, ids, &out)
	}

	if streamErr == nil && out.Report.Complete() && ctx.Err() == nil {
		if ctxReporter, ok := session.(provider.ContextUsageReporter); ok {
			probeCtx, probeCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			if report, ok := ctxReporter.GetContextUsage(probeCtx); ok {
				out.ContextReport = &report
			}
			probeCancel()
		}
	}

	keepWarm := streamErr == nil && out.Report.Complete() && ctx.Err() == nil && pooledEntry != nil
	finalizeTurn(keepWarm)
	return out, streamErr
}

type allocatedIDs struct {
	sessionID      sessions.ID
	intentID       domainexec.IntentID
	openRequestID  string
	closeRequestID string
	assignment     provider.AssignmentRef
}

func (r Runner) validateRunTurn(p provider.Provider, req RunTurnRequest) error {
	if p == nil {
		return ErrNilProvider
	}
	if r.Persistence == nil {
		return fmt.Errorf("%w: persistence", ErrMissingPort)
	}
	if r.Events == nil {
		return fmt.Errorf("%w: events", ErrMissingPort)
	}
	scopeKind := req.ScopeKind
	if scopeKind == "" {
		scopeKind = domainmcp.ScopeProjectThread
	}
	if !domainmcp.ValidScopeKind(scopeKind) {
		return fmt.Errorf("%w: invalid scope kind %q", ErrInvalidRunRequest, req.ScopeKind)
	}
	if scopeKind != domainmcp.ScopeGlobalHome && strings.TrimSpace(req.ProjectID) == "" {
		return fmt.Errorf("%w: project id is required", ErrInvalidRunRequest)
	}
	if strings.TrimSpace(req.WorkspaceDir) == "" {
		return fmt.Errorf("%w: workspace directory is required", ErrInvalidRunRequest)
	}
	if strings.TrimSpace(req.Model.ModelID) == "" {
		return fmt.Errorf("%w: model id is required", ErrInvalidRunRequest)
	}
	if len(req.Parts) == 0 {
		return fmt.Errorf("%w: at least one input part is required", ErrInvalidRunRequest)
	}
	if DecideMemoryDispatchMode(MemoryDispatchModeFacts{Requested: req.Memory.Mode}).Kind == MemoryPathInvalid {
		return fmt.Errorf("%w: unknown memory mode %q", ErrInvalidMemoryMode, req.Memory.Mode)
	}
	return nil
}

func (r Runner) allocateIDs(req RunTurnRequest) (allocatedIDs, error) {
	gen := func(prefix, existing string) (string, error) {
		if existing != "" {
			return existing, nil
		}
		return r.newID(prefix)
	}
	runID, err := gen("run", string(req.RunID))
	if err != nil {
		return allocatedIDs{}, err
	}
	attemptID, err := gen("attempt", string(req.AttemptID))
	if err != nil {
		return allocatedIDs{}, err
	}
	assignmentID, err := gen("assignment", string(req.AssignmentID))
	if err != nil {
		return allocatedIDs{}, err
	}
	sessionID, err := gen("session", string(req.SessionID))
	if err != nil {
		return allocatedIDs{}, err
	}
	intentID, err := gen("intent", string(req.IntentID))
	if err != nil {
		return allocatedIDs{}, err
	}
	openID, err := r.newID("open")
	if err != nil {
		return allocatedIDs{}, err
	}
	closeID, err := r.newID("close")
	if err != nil {
		return allocatedIDs{}, err
	}
	assignProjectID := strings.TrimSpace(req.ProjectID)
	if assignProjectID == "" && req.ScopeKind == domainmcp.ScopeGlobalHome {
		assignProjectID = globalHomeProjectID
	}
	return allocatedIDs{
		sessionID:      sessions.ID(sessionID),
		intentID:       domainexec.IntentID(intentID),
		openRequestID:  openID,
		closeRequestID: closeID,
		assignment: provider.AssignmentRef{
			ProjectID:    sessions.ProjectID(assignProjectID),
			RunID:        sessions.RunID(runID),
			AttemptID:    sessions.AttemptID(attemptID),
			AssignmentID: sessions.AssignmentID(assignmentID),
			Revision:     1,
		},
	}, nil
}

func (r Runner) persistOpenedSession(ctx context.Context, ids allocatedIDs, session provider.Session, caps provider.CapabilitySnapshot) error {
	now := r.now()
	reserveApplied := DecideNativeContextReserve(caps.NativeContext).Kind == NativeReserveApply
	openedEvent, err := EncodeLifecycleEvent(
		events.EventID(fmt.Sprintf("session/%s/opened", ids.sessionID)),
		events.RunID(ids.assignment.RunID),
		EventSessionOpened,
		sessionOpenedPayload{
			SessionID:        string(ids.sessionID),
			AdapterSessionID: string(session.Ref().AdapterSessionID),
			ProviderName:     caps.ProviderName,
			AdapterVersion:   caps.AdapterVersion,
			HarnessVersion:   caps.HarnessVersion,
			Model:            caps.Model,
			ProtectedPaths:   caps.NativeContext.ProtectedPathsState(),
			NativeReserve:    reserveApplied,
		},
		now,
	)
	if err != nil {
		return err
	}
	err = r.Persistence.WithinUnitOfWork(ctx, func(writer sessions.Writer, appender events.Appender) error {
		_, err := writer.Save(ctx, sessions.Record{
			ID:               ids.sessionID,
			ProjectID:        string(ids.assignment.ProjectID),
			RunID:            string(ids.assignment.RunID),
			AttemptID:        string(ids.assignment.AttemptID),
			AssignmentID:     string(ids.assignment.AssignmentID),
			Revision:         ids.assignment.Revision,
			AdapterSessionID: string(session.Ref().AdapterSessionID),
			State:            "open",
			CreatedAt:        now,
			UpdatedAt:        now,
		}, 0)
		if err != nil {
			return err
		}
		_, err = appender.Append(ctx, openedEvent)
		return err
	})
	if err != nil {
		return fmt.Errorf("persist opened session: %w", err)
	}
	return nil
}

func (r Runner) observeTurnStream(ctx context.Context, permissions *turnPermissions, stream provider.EventStream, sessionID sessions.ID, runID sessions.RunID, turnID provider.AdapterTurnID, onEvent func(provider.ProviderEvent), out *RunTurnResult) error {
	assembler := NewTextAssembler(turnID)
	redactor := r.redactor()
	var streamErr error
	var lastNativeErrText string
	var lastNativeErrCode string

	for {
		ev, err := stream.Receive(ctx)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				streamErr = fmt.Errorf("receive provider event: %w", err)
			}
			break
		}
		out.EventCount++
		assembler.Observe(ev)
		switch body := ev.Body().(type) {
		case provider.UsageEvent:
			accumulateTurnUsage(&out.Usage, body)
		case provider.ProtocolWarningEvent:
			if body.Code == "native_turn_error" || strings.Contains(strings.ToLower(body.Code), "rate") {
				lastNativeErrText = body.Detail.Text
				lastNativeErrCode = body.Code
			}
			permissions.NoteAdapterDenial(body)
		case provider.PermissionRequestedEvent:
			permissions.Handle(body)
		case provider.PermissionWithdrawnEvent:
			permissions.Withdraw(body)
		}

		if shouldJournalProviderEvent(ev) {
			journalEv, _, encErr := EncodeProviderEvent(events.RunID(runID), sessionID, ev, redactor, r.now())
			if encErr != nil {
				out.JournalIncomplete = true
				out.JournalErr = errors.Join(out.JournalErr, encErr)
			} else if _, appErr := r.Events.Append(ctx, journalEv); appErr != nil {
				out.JournalIncomplete = true
				out.JournalErr = errors.Join(out.JournalErr, fmt.Errorf("append provider event: %w", appErr))
			}
		}

		if onEvent != nil {
			onEvent(ev)
		}
		if assembler.Terminal() {
			break
		}
	}

	facts := assembler.Facts()
	out.Report = DecideFinalReport(facts)
	out.ResultCandidate = facts.ResultCandidate
	if !out.Report.Complete() {
		errSource := strings.TrimSpace(lastNativeErrText + " " + out.Report.TerminalReason + " " + out.Report.Reason)
		if streamErr != nil {
			errSource = strings.TrimSpace(errSource + " " + streamErr.Error())
		}
		if rl := ClassifyRateLimit(out.Capabilities.ProviderName, errSource, lastNativeErrCode, r.now()); rl.Limited {
			out.RateLimit = &rl
		}
	}
	return streamErr
}

func (r Runner) appendTurnFinished(sessionID sessions.ID, runID sessions.RunID, turnID provider.AdapterTurnID, out *RunTurnResult) {
	redactedReason := r.redactor().Redact(out.Report.TerminalReason).Text
	ev, err := EncodeLifecycleEvent(
		events.EventID(fmt.Sprintf("session/%s/turn/%s/finished", sessionID, turnID)),
		events.RunID(runID),
		EventTurnFinished,
		turnFinishedPayload{
			SessionID:         string(sessionID),
			AdapterTurnID:     string(turnID),
			ReportKind:        out.Report.Kind,
			TerminalReason:    redactedReason,
			JournalIncomplete: out.JournalIncomplete,
			EventCount:        out.EventCount,
		},
		r.now(),
	)
	if err != nil {
		out.JournalIncomplete = true
		out.JournalErr = errors.Join(out.JournalErr, err)
		return
	}
	appendCtx, cancel := context.WithTimeout(context.Background(), r.closeTimeout())
	defer cancel()
	if _, err := r.Events.Append(appendCtx, ev); err != nil {
		out.JournalIncomplete = true
		out.JournalErr = errors.Join(out.JournalErr, fmt.Errorf("append turn finished event: %w", err))
	}
}

func accumulateTurnUsage(dst *TurnUsageTotals, ev provider.UsageEvent) {
	if dst == nil {
		return
	}
	c := ev.Counters
	if c.ContextWindowTokens.Present && int64(c.ContextWindowTokens.Value) > dst.ContextWindowTokens {
		dst.ContextWindowTokens = int64(c.ContextWindowTokens.Value)
	}
	if c.ContextOccupancyTokens.Present && c.ContextOccupancyTokens.Value > 0 {
		dst.ContextOccupancyTokens = int64(c.ContextOccupancyTokens.Value)
	}
	switch ev.Measurement {
	case provider.UsageCumulativeSnapshot:
		if c.InputTokens.Present && int64(c.InputTokens.Value) > dst.InputTokens {
			dst.InputTokens = int64(c.InputTokens.Value)
		}
		if c.OutputTokens.Present && int64(c.OutputTokens.Value) > dst.OutputTokens {
			dst.OutputTokens = int64(c.OutputTokens.Value)
		}
		if c.CacheReadTokens.Present && int64(c.CacheReadTokens.Value) > dst.CacheReadTokens {
			dst.CacheReadTokens = int64(c.CacheReadTokens.Value)
		}
		if c.CacheWriteTokens.Present && int64(c.CacheWriteTokens.Value) > dst.CacheWriteTokens {
			dst.CacheWriteTokens = int64(c.CacheWriteTokens.Value)
		}
		if c.Cost.Present {
			micros := int64(c.Cost.Value * 1_000_000)
			if micros > dst.CostMicroUSD {
				dst.CostMicroUSD = micros
			}
		}
	default:
		if c.InputTokens.Present {
			dst.InputTokens += int64(c.InputTokens.Value)
		}
		if c.OutputTokens.Present {
			dst.OutputTokens += int64(c.OutputTokens.Value)
		}
		if c.CacheReadTokens.Present {
			dst.CacheReadTokens += int64(c.CacheReadTokens.Value)
		}
		if c.CacheWriteTokens.Present {
			dst.CacheWriteTokens += int64(c.CacheWriteTokens.Value)
		}
		if c.Cost.Present {
			dst.CostMicroUSD += int64(c.Cost.Value * 1_000_000)
		}
	}
}

func (r Runner) recordTurnTelemetry(req RunTurnRequest, ids allocatedIDs, out *RunTurnResult, streamErr error) {
	if r.Telemetry == nil {
		return
	}
	telID, err := r.newID("tel")
	if err != nil {
		return
	}
	harnessID := strings.TrimSpace(out.Capabilities.ProviderName)
	if harnessID == "" {
		harnessID = "unknown"
	}
	kind := projectstate.TelemetryTurn
	var errCode string
	if streamErr != nil || !out.Report.HasReply() {
		kind = projectstate.TelemetryError
		if streamErr != nil {
			errCode = "stream_error"
		} else {
			errCode = string(out.Report.Kind)
		}
	}
	recCtx, cancel := context.WithTimeout(context.Background(), r.closeTimeout())
	defer cancel()
	_, _ = r.Telemetry.Record(recCtx, projectstate.TelemetryEvent{
		ID:               telID,
		ProjectID:        strings.TrimSpace(req.ProjectID),
		ThreadID:         strings.TrimSpace(req.ThreadID),
		BotID:            strings.TrimSpace(req.BotID),
		HarnessID:        harnessID,
		ModelID:          strings.TrimSpace(req.Model.ModelID),
		EventKind:        kind,
		InputTokens:      out.Usage.InputTokens,
		OutputTokens:     out.Usage.OutputTokens,
		CacheReadTokens:  out.Usage.CacheReadTokens,
		CacheWriteTokens: out.Usage.CacheWriteTokens,
		CostMicroUSD:     out.Usage.CostMicroUSD,
		DurationMS:       out.DurationMS,
		ErrorCode:        errCode,
		ObservedAt:       r.now(),
	})
}

func (r Runner) recordProposalsIfEligible(ctx context.Context, req RunTurnRequest, ids allocatedIDs, out *RunTurnResult) {
	decision := DecidePostTurnExtraction(out.Report)
	if decision.Kind != ExtractionRun {
		out.ProposalsSkipped = decision.Reason
		return
	}
	author := req.Author
	if author == "" {
		author = out.Capabilities.ProviderName
		if author == "" {
			author = "agent"
		}
	}
	recRes, err := r.Proposals.RecordProposals(ctx, proposals.RecordRequest{
		Report:     out.Report.Text,
		ProjectID:  req.ProjectID,
		RunID:      string(ids.assignment.RunID),
		AttemptID:  string(ids.assignment.AttemptID),
		BaseCommit: req.BaseCommit,
		Author:     author,
		Now:        r.now(),
	})
	out.Proposals = recRes
	if err != nil {
		out.ProposalsErr = err
		return
	}
	out.ProposalsRecorded = true
}

func (r Runner) closeSession(session provider.Session, sessionID sessions.ID, runID sessions.RunID, closeReqID string, sessionPersisted bool, out *RunTurnResult) CleanupResult {
	closeCtx, cancel := context.WithTimeout(context.Background(), r.closeTimeout())
	res, err := session.Close(closeCtx, provider.CloseSessionRequest{
		RequestID: provider.RequestID(closeReqID),
		Session:   session.Ref(),
		Policy:    provider.CloseInterruptThenClose,
	})
	cancel()
	cleanup := CleanupResult{Attempted: true, Result: res, Err: err}
	if !sessionPersisted {
		return cleanup
	}

	// Use a fresh bounded context for durable recording so a session.Close
	// timeout never silently drops session.closed or the state update.
	persistCtx, persistCancel := context.WithTimeout(context.Background(), r.closeTimeout())
	defer persistCancel()

	if r.Sessions != nil {
		if rec, getErr := r.Sessions.Get(persistCtx, sessionID); getErr == nil {
			rec.State = "closed"
			rec.UpdatedAt = r.now()
			if _, saveErr := r.Sessions.Save(persistCtx, rec, rec.Version); saveErr != nil {
				out.JournalIncomplete = true
				out.JournalErr = errors.Join(out.JournalErr, fmt.Errorf("mark session closed: %w", saveErr))
			}
		} else {
			out.JournalIncomplete = true
			out.JournalErr = errors.Join(out.JournalErr, fmt.Errorf("read session for close update: %w", getErr))
		}
	}

	closeErrText := ""
	if err != nil {
		closeErrText = r.redactor().Redact(err.Error()).Text
	}
	ev, encErr := EncodeLifecycleEvent(
		events.EventID(fmt.Sprintf("session/%s/closed", sessionID)),
		events.RunID(runID),
		EventSessionClosed,
		sessionClosedPayload{
			SessionID:         string(sessionID),
			AdapterSessionID:  string(session.Ref().AdapterSessionID),
			HandleClosed:      res.HandleClosed,
			ExecutionState:    res.ExecutionState,
			ResourcesReleased: res.ResourcesReleased,
			CloseError:        closeErrText,
		},
		r.now(),
	)
	if encErr != nil {
		out.JournalIncomplete = true
		out.JournalErr = errors.Join(out.JournalErr, encErr)
		return cleanup
	}
	if _, appErr := r.Events.Append(persistCtx, ev); appErr != nil {
		out.JournalIncomplete = true
		out.JournalErr = errors.Join(out.JournalErr, fmt.Errorf("append session closed event: %w", appErr))
	}
	return cleanup
}

// MemoryAuditKind summarizes the outcome of RunMemoryAudit.
type MemoryAuditKind string

const (
	// AuditCompleted: the audit agent ran and suggestions were extracted/recorded.
	AuditCompleted MemoryAuditKind = "completed"
	// AuditEmpty: no active or needs_verification records exist to audit; no
	// harness session was opened.
	AuditEmpty MemoryAuditKind = "empty"
	// AuditRenderRefused: audit material could not be rendered safely; no
	// harness session was opened.
	AuditRenderRefused MemoryAuditKind = "render_refused"
	// AuditSkippedExtraction: the turn ended without a complete final report,
	// so suggestions were not recorded.
	AuditSkippedExtraction MemoryAuditKind = "skipped_extraction"
	// AuditDispatchRefused: the turn could not be dispatched.
	AuditDispatchRefused MemoryAuditKind = "dispatch_refused"
)

// RunMemoryAuditRequest configures one memory audit pass (spec 012 task 5.5).
type RunMemoryAuditRequest struct {
	ProjectID    string
	WorkspaceDir string
	Model        provider.ModelSelection
	After        records.ProposalPosition
	// Limit bounds the audit page size (1..audit.MaxAuditPageSize). Zero uses
	// audit.MaxAuditPageSize.
	Limit    int
	Reviewer string
	OnEvent  func(provider.ProviderEvent)
}

// RunMemoryAuditResult combines the audited page, the turn execution result
// and the recorded agent suggestions. Human confirmation remains separate.
type RunMemoryAuditResult struct {
	Kind           MemoryAuditKind
	Reason         string
	Material       audit.Material
	Rendered       render.Rendered
	Run            RunTurnResult
	Suggestions    audit.RecordResult
	SuggestionsErr error
}

// RunMemoryAudit executes one read-only memory audit pass (task 5.5):
// AuditMaterial -> RenderAudit -> RunTurn (read-only, MemoryModeNone) ->
// audit.RecordSuggestions. It never archives or deletes records directly;
// suggestions stay pending until confirmed by a human.
func (r Runner) RunMemoryAudit(ctx context.Context, p provider.Provider, req RunMemoryAuditRequest) (RunMemoryAuditResult, error) {
	if p == nil {
		return RunMemoryAuditResult{}, ErrNilProvider
	}
	if r.Audit == nil {
		return RunMemoryAuditResult{}, fmt.Errorf("%w: audit", ErrMissingPort)
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		return RunMemoryAuditResult{}, fmt.Errorf("%w: project id is required", ErrInvalidRunRequest)
	}
	if strings.TrimSpace(req.WorkspaceDir) == "" {
		return RunMemoryAuditResult{}, fmt.Errorf("%w: workspace directory is required", ErrInvalidRunRequest)
	}
	if strings.TrimSpace(req.Model.ModelID) == "" {
		return RunMemoryAuditResult{}, fmt.Errorf("%w: model id is required", ErrInvalidRunRequest)
	}
	limit := req.Limit
	if limit == 0 {
		limit = audit.MaxAuditPageSize
	}
	if err := ctx.Err(); err != nil {
		return RunMemoryAuditResult{}, err
	}

	material, err := r.Audit.AuditMaterial(ctx, audit.MaterialRequest{
		ProjectID: req.ProjectID,
		After:     req.After,
		Limit:     limit,
	})
	if err != nil {
		return RunMemoryAuditResult{}, err
	}
	if len(material.Items) == 0 {
		return RunMemoryAuditResult{
			Kind:     AuditEmpty,
			Reason:   "no active or needs_verification memory records to audit",
			Material: material,
		}, nil
	}

	marker, err := r.newMarker()
	if err != nil {
		return RunMemoryAuditResult{Material: material}, fmt.Errorf("draw audit marker: %w", err)
	}
	rendered := render.RenderAudit(material.RenderInput(marker), r.redactor())
	if rendered.Kind != render.RenderedPart {
		return RunMemoryAuditResult{
			Kind:     AuditRenderRefused,
			Reason:   rendered.Reason,
			Material: material,
			Rendered: rendered,
		}, nil
	}

	prompt := buildAuditInstruction(rendered.Part.Text)
	runRes, runErr := r.RunTurn(ctx, p, RunTurnRequest{
		ProjectID:       req.ProjectID,
		WorkspaceDir:    req.WorkspaceDir,
		ReadOnly:        true,
		Model:           req.Model,
		ResultContract:  provider.ResultContractRef{Requested: provider.SchemaNone},
		PermissionMode:  provider.PermissionDeny,
		Parts:           []provider.InputPart{{Kind: provider.InputInstruction, Text: prompt}},
		Memory:          MemoryOptions{Mode: MemoryModeNone},
		RecordProposals: false,
		OnEvent:         req.OnEvent,
	})
	out := RunMemoryAuditResult{
		Material: material,
		Rendered: rendered,
		Run:      runRes,
	}
	if runErr != nil {
		return out, runErr
	}
	if runRes.Dispatch.Kind != ResultDispatched || runRes.Dispatch.Dispatch.IntentState != domainexec.StateAccepted {
		out.Kind = AuditDispatchRefused
		out.Reason = runRes.Dispatch.Reason
		return out, nil
	}
	ext := DecidePostTurnExtraction(runRes.Report)
	if ext.Kind != ExtractionRun {
		out.Kind = AuditSkippedExtraction
		out.Reason = ext.Reason
		return out, nil
	}

	reviewer := req.Reviewer
	if reviewer == "" {
		reviewer = runRes.Capabilities.ProviderName
		if reviewer == "" {
			reviewer = "audit-agent"
		}
	}
	sugRes, sugErr := r.Audit.RecordSuggestions(ctx, audit.RecordRequest{
		Report:    runRes.Report.Text,
		ProjectID: req.ProjectID,
		Reviewer:  reviewer,
		Now:       r.now(),
	})
	out.Suggestions = sugRes
	if sugErr != nil {
		out.SuggestionsErr = sugErr
		return out, sugErr
	}
	out.Kind = AuditCompleted
	out.Reason = "audit completed and agent suggestions recorded for human review"
	return out, nil
}

func buildAuditInstruction(renderedBlock string) string {
	return "Review the project memory records below against the current read-only workspace. " +
		"Do not modify any files. Suggest archiving or deleting only records that are clearly outdated, " +
		"superseded, contradicted by the current codebase, or no longer useful. " +
		"A human will review and confirm every suggestion before anything changes.\n\n" +
		"End your reply with a single fenced code block tagged `conduit-memory-audit` containing JSON " +
		"of the exact shape:\n" +
		"```conduit-memory-audit\n" +
		"{\"suggestions\": [{\"record_id\": \"...\", \"version_id\": \"...\", \"content_hash\": \"sha256:...\", \"action\": \"archive\" | \"delete\", \"reason\": \"...\"}]}\n" +
		"```\n" +
		"If no records should be archived or deleted, return `{\"suggestions\": []}`.\n\n" +
		renderedBlock
}

func (r Runner) redactor() redaction.Redactor {
	if r.Redactor != nil {
		return r.Redactor
	}
	return redaction.Policy{}
}

func (r Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now().UTC()
}

func (r Runner) newID(prefix string) (string, error) {
	if r.NewID != nil {
		return r.NewID(prefix)
	}
	return id.New(prefix)
}

func (r Runner) newMarker() (render.Marker, error) {
	if r.NewMarker != nil {
		return r.NewMarker()
	}
	return render.NewMarker(rand.Reader)
}

func (r Runner) closeTimeout() time.Duration {
	if r.CloseTimeout > 0 {
		return r.CloseTimeout
	}
	return DefaultCloseTimeout
}
