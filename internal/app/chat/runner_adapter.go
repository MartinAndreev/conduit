package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// ErrSteerOutcomeUnknown signals that a mid-turn Steer had an uncertain
// delivery outcome; callers must not silently resend a duplicate turn.
var ErrSteerOutcomeUnknown = errors.New("steer delivery outcome uncertain")

// RunnerBotExecutor bridges Conduit's single-turn execution Runner and harness
// registry to chat.BotTurnExecutor for live daemon/CLI execution.
type RunnerBotExecutor struct {
	Runner          appexec.Runner
	LoadConfig      func(ctx context.Context) (configuration.Config, error)
	HomeWorkspace   string
	EnableMCP       bool
	PermissionMode  provider.PermissionMode
	CodexEphemeral  bool
}

var (
	_ BotTurnExecutor      = RunnerBotExecutor{}
	_ SteerableBotExecutor = RunnerBotExecutor{}
	_ BotSessionInspector  = RunnerBotExecutor{}
)

// TrySteerBotTurn attempts to steer a currently running, steerable warm session
// for (req.Conversation.ID, req.Bot.ID) without spawning a duplicate process.
func (e RunnerBotExecutor) TrySteerBotTurn(ctx context.Context, req BotTurnRequest) (bool, error) {
	if e.Runner.SessionPool == nil || len(req.Parts) == 0 {
		return false, nil
	}
	res, attempted, err := e.Runner.SessionPool.TrySteerActive(
		ctx,
		e.Runner.Dispatch,
		req.Conversation.ID,
		string(req.Bot.ID),
		req.Parts,
	)
	if !attempted {
		return false, nil
	}
	var settlement *dispatch.SettlementError
	if errors.As(err, &settlement) || res.Kind == appexec.ResultDeliveryUnknown ||
		res.Dispatch.Outcome.Outcome == domainexec.OutcomeUnknown {
		return false, ErrSteerOutcomeUnknown
	}
	if err != nil {
		return false, err
	}
	return res.Kind == appexec.ResultDispatched && res.Dispatch.IntentState == domainexec.StateAccepted, nil
}

// EvictConversationSessions closes any warm pooled sessions for conversationID.
func (e RunnerBotExecutor) EvictConversationSessions(conversationID string) {
	if e.Runner.SessionPool != nil {
		e.Runner.SessionPool.EvictConversation(conversationID)
	}
}

// EvictConversationBotSession closes warm pooled sessions strictly for (conversationID, botID).
func (e RunnerBotExecutor) EvictConversationBotSession(conversationID, botID string) int {
	if e.Runner.SessionPool != nil {
		return e.Runner.SessionPool.EvictConversationBot(conversationID, botID)
	}
	return 0
}

// HasConversationBotSession reports whether a warm session is active for (conversationID, botID).
func (e RunnerBotExecutor) HasConversationBotSession(conversationID, botID string) bool {
	if e.Runner.SessionPool != nil {
		return e.Runner.SessionPool.HasConversationBot(conversationID, botID)
	}
	return false
}

// EvictThreadSessions closes any warm pooled sessions for (projectID, threadID).
func (e RunnerBotExecutor) EvictThreadSessions(projectID, threadID string) {
	if e.Runner.SessionPool != nil {
		e.Runner.SessionPool.EvictThread(projectID, threadID)
	}
}

// EvictAllSessions closes all warm pooled sessions (used on pause-all / shutdown).
func (e RunnerBotExecutor) EvictAllSessions() {
	if e.Runner.SessionPool != nil {
		e.Runner.SessionPool.CloseAll()
	}
}

// turnIsReadOnly says whether the bot may change its workspace in this turn. In
// a project the role also decides, because assistants, reviewers and architects
// leave the code to others. In its own chat there are no others and no code of
// the user, so there only the bot's setting counts.
func turnIsReadOnly(req BotTurnRequest) bool {
	if req.ReadOnly || !req.Bot.WorkspaceWritable {
		return true
	}
	if req.ScopeKind == domainmcp.ScopeGlobalHome {
		return false
	}
	return req.Bot.Role == domainmcp.RoleAssistant ||
		req.Bot.Role == domainmcp.RoleReviewer ||
		req.Bot.Role == domainmcp.RoleArchitect
}

// RunBotTurn resolves the bot's local harness/model mapping, constructs the
// concrete provider adapter, and runs one bounded turn via appexec.Runner.
func (e RunnerBotExecutor) RunBotTurn(ctx context.Context, req BotTurnRequest) (BotTurnResult, error) {
	if req.Bot.Mapping.Kind != bots.MappingResolved {
		return BotTurnResult{}, fmt.Errorf("%w: bot %s has no configured local harness/model mapping", bots.ErrUnresolvedMapping, req.Bot.Handle)
	}
	var cfg configuration.Config
	if e.LoadConfig != nil {
		loaded, err := e.LoadConfig(ctx)
		if err != nil {
			return BotTurnResult{}, fmt.Errorf("load harness configuration: %w", err)
		}
		cfg = loaded
	}

	target := req.Bot.Mapping.Target
	readOnly := turnIsReadOnly(req)
	factory := registry.Factory{
		Options: registry.Options{
			ReadOnly:       readOnly && target.HarnessID != configuration.FX,
			Variant:        target.Variant,
			CodexEphemeral: e.CodexEphemeral,
		},
	}
	prov, err := factory.Resolve(target.HarnessID, cfg)
	if err != nil {
		return BotTurnResult{}, fmt.Errorf("resolve harness %q for %s: %w", target.HarnessID, req.Bot.Handle, err)
	}

	workspaceDir := strings.TrimSpace(req.WorkspaceDir)
	if req.ScopeKind == domainmcp.ScopeGlobalHome {
		workspaceDir = strings.TrimSpace(e.HomeWorkspace)
		if workspaceDir == "" {
			return BotTurnResult{}, fmt.Errorf("%w: dedicated isolated HomeWorkspace is required for global_home chat", domain.ErrInvalidRequest)
		}
		// Bots write there, so they must not share a folder.
		workspaceDir = filepath.Join(workspaceDir, string(req.Bot.ID))
		if err := os.MkdirAll(workspaceDir, 0o700); err != nil {
			return BotTurnResult{}, fmt.Errorf("create the home folder of %s: %w", req.Bot.Handle, err)
		}
	}

	collector := newCollapsibleCollector()
	var lastNativeError string
	observe := func(ev provider.ProviderEvent) {
		switch body := ev.Body().(type) {
		case provider.ProtocolWarningEvent:
			if body.Code == "native_turn_error" && strings.TrimSpace(body.Detail.Text) != "" {
				lastNativeError = strings.TrimSpace(body.Detail.Text)
			}
		case provider.ReasoningSummaryEvent:
			collector.AddReasoning(body.Update)
		case provider.ToolStartedEvent:
			collector.AddToolStarted(body)
		case provider.ToolCompletedEvent:
			collector.AddToolCompleted(body)
		}
		if req.OnEvent != nil {
			req.OnEvent(ev)
		}
	}

	// Enforce per-bot capability denials and Private DM isolation at the MCP
	// lease layer: bots running inside a Thread Private DM or Global Home Chat
	// must never invoke conduit_ask_bot to leak DM context or wake sibling bots.
	deniedCaps := append([]domainmcp.Capability(nil), req.Bot.DeniedCapabilities...)
	if req.Conversation.Mode.IsPrivateDM() {
		deniedCaps = append(deniedCaps, domainmcp.CapCollabAskBot)
	}
	deniedKeyParts := make([]string, 0, len(deniedCaps))
	for _, c := range deniedCaps {
		deniedKeyParts = append(deniedKeyParts, string(c))
	}
	slices.Sort(deniedKeyParts)
	deniedKeyParts = slices.Compact(deniedKeyParts)

	poolKey := appexec.SessionPoolKey{
		ConversationID:      req.Conversation.ID,
		ProjectID:           req.Conversation.ProjectID,
		ThreadID:            BaseThreadID(req.Conversation.ThreadID),
		BotID:               string(req.Bot.ID),
		WorkspaceDir:        workspaceDir,
		HarnessID:           string(target.HarnessID),
		ProviderID:          target.ProviderID,
		ModelID:             target.ModelID,
		Variant:             target.Variant,
		SpeedMode:           target.SpeedMode,
		ContextWindowTokens: target.ContextWindowTokens,
		ReadOnly:            readOnly,
		ScopeKind:           string(req.ScopeKind),
		DeniedCapsKey:       strings.Join(deniedKeyParts, ","),
	}
	var poolKeyPtr *appexec.SessionPoolKey
	warmReady := false
	if !req.DisablePooling {
		poolKeyPtr = &poolKey
		warmReady = e.Runner.SessionPool != nil && e.Runner.SessionPool.HasIdle(poolKey)
	}

	parts := make([]provider.InputPart, 0, len(req.Parts)+1)
	if (!warmReady || req.ForceHistoryContext) && strings.TrimSpace(req.HistoryContext) != "" {
		parts = append(parts, provider.InputPart{
			Kind: provider.InputInstruction,
			Text: req.HistoryContext,
		})
	} else if warmReady && strings.TrimSpace(req.DeltaHistoryContext) != "" {
		// Even on a warm session, inject any messages posted by other participants
		// since this bot's previous turn so it never misses peer context (B3).
		parts = append(parts, provider.InputPart{
			Kind: provider.InputInstruction,
			Text: req.DeltaHistoryContext,
		})
	}
	parts = append(parts, req.Parts...)

	memMode := appexec.MemoryModeCompose
	if req.DisableMemory || req.ScopeKind == domainmcp.ScopeGlobalHome {
		memMode = appexec.MemoryModeNone
	}
	enableMCP := e.EnableMCP && !req.DisableMCP
	recordProposals := !req.DisableMemory && req.ScopeKind != domainmcp.ScopeGlobalHome && strings.TrimSpace(req.Conversation.ProjectID) != ""

	runRes, runErr := e.Runner.RunTurn(ctx, prov, appexec.RunTurnRequest{
		ProjectID:          req.Conversation.ProjectID,
		WorkspaceDir:       workspaceDir,
		ReadOnly:           readOnly,
		Model: provider.ModelSelection{
			ProviderID:          target.ProviderID,
			ModelID:             target.ModelID,
			Variant:             target.Variant,
			SpeedMode:           target.SpeedMode,
			ContextWindowTokens: target.ContextWindowTokens,
		},
		PermissionMode:     e.PermissionMode,
		ConversationID:     req.Conversation.ID,
		Unattended:         req.Unattended,
		Parts:              parts,
		Memory:             appexec.MemoryOptions{Mode: memMode},
		RecordProposals:    recordProposals,
		BaseCommit:         req.BaseCommit,
		ThreadID:           BaseThreadID(req.Conversation.ThreadID),
		WorktreeID:         req.WorktreeID,
		BotID:              string(req.Bot.ID),
		Role:               req.Bot.Role,
		ScopeKind:          req.ScopeKind,
		BotSkills:          req.ActiveSkills,
		DeniedCapabilities: deniedCaps,
		EnableMCP:          enableMCP,
		PoolKey:            poolKeyPtr,
		OnEvent:            observe,
	})
	collapsible := collector.Entries()
	if runErr != nil {
		return BotTurnResult{
			SessionID:         string(runRes.SessionID),
			RunID:             string(runRes.Assignment.RunID),
			Collapsible:       collapsible,
			Capabilities:      runRes.Capabilities,
			ReusedWarmSession: runRes.ReusedWarmSession,
			RateLimit:         runRes.RateLimit,
			DeniedPermissions: runRes.DeniedPermissions,
		}, runErr
	}
	if runRes.Dispatch.Kind != appexec.ResultDispatched {
		return BotTurnResult{
			SessionID:         string(runRes.SessionID),
			RunID:             string(runRes.Assignment.RunID),
			Collapsible:       collapsible,
			Capabilities:      runRes.Capabilities,
			ReusedWarmSession: runRes.ReusedWarmSession,
			RateLimit:         runRes.RateLimit,
			DeniedPermissions: runRes.DeniedPermissions,
		}, fmt.Errorf("bot turn dispatch %s: %s", runRes.Dispatch.Kind, runRes.Dispatch.Reason)
	}
	if !runRes.Report.HasReply() {
		detail := runRes.Report.Reason
		if lastNativeError != "" {
			// The harness knows the cause, so its words come first.
			detail = fmt.Sprintf("%s (%s)", lastNativeError, detail)
		}
		return BotTurnResult{
			SessionID:         string(runRes.SessionID),
			RunID:             string(runRes.Assignment.RunID),
			Collapsible:       collapsible,
			Capabilities:      runRes.Capabilities,
			ReusedWarmSession: runRes.ReusedWarmSession,
			RateLimit:         runRes.RateLimit,
			DeniedPermissions: runRes.DeniedPermissions,
		}, fmt.Errorf("bot turn report %s: %s", runRes.Report.Kind, detail)
	}

	reply := strings.TrimSpace(runRes.Report.Text)
	if reply == "" {
		reply = fmt.Sprintf("(%s completed without text output)", req.Bot.Handle)
	}
	turnUsage := domain.TurnTokenUsage{
		InputTokens:         runRes.Usage.InputTokens,
		OutputTokens:        runRes.Usage.OutputTokens,
		CacheReadTokens:     runRes.Usage.CacheReadTokens,
		CacheWriteTokens:    runRes.Usage.CacheWriteTokens,
		ContextTokens:       runRes.Usage.ContextOccupancyTokens,
		ContextWindowTokens: runRes.Usage.ContextWindowTokens,
	}
	turnUsage.ContextTokens = domain.ComputeContextOccupancyTokens(target.HarnessID, turnUsage)
	if runRes.ContextReport != nil && runRes.ContextReport.WindowTokens > 0 {
		turnUsage.ContextWindowTokens = runRes.ContextReport.WindowTokens
	}
	return BotTurnResult{
		ReplyText:         reply,
		SessionID:         string(runRes.SessionID),
		RunID:             string(runRes.Assignment.RunID),
		Collapsible:       collapsible,
		Capabilities:      runRes.Capabilities,
		ReusedWarmSession: runRes.ReusedWarmSession,
		Usage:             turnUsage,
		ContextReport:     runRes.ContextReport,
		DeniedPermissions: runRes.DeniedPermissions,
	}, nil
}

type collapsibleCollector struct {
	entries         []domain.CollapsibleEntry
	reasoningByKey  map[string]int
	openReasoningIx int
	toolNames       map[provider.NativeToolCallID]string
	toolArgs        map[provider.NativeToolCallID]string
}

func newCollapsibleCollector() *collapsibleCollector {
	return &collapsibleCollector{
		reasoningByKey:  make(map[string]int),
		openReasoningIx: -1,
		toolNames:       make(map[provider.NativeToolCallID]string),
		toolArgs:        make(map[provider.NativeToolCallID]string),
	}
}

func (c *collapsibleCollector) AddReasoning(upd provider.TextSegmentUpdate) {
	if upd.Text == "" {
		return
	}
	key := ""
	if upd.ItemID != "" || upd.SegmentID != "" {
		key = string(upd.ItemID) + "\x00" + string(upd.SegmentID)
	}

	if key != "" {
		if idx, ok := c.reasoningByKey[key]; ok {
			if upd.Mode == provider.UpdateSnapshot {
				c.entries[idx].Detail = upd.Text
			} else {
				c.entries[idx].Detail += upd.Text
			}
			c.openReasoningIx = idx
			return
		}
	}

	// Merge streaming deltas or trailing complete snapshots into the open
	// contiguous reasoning entry rather than emitting one card per token.
	if c.openReasoningIx >= 0 && c.openReasoningIx == len(c.entries)-1 {
		if upd.Mode == provider.UpdateSnapshot {
			existing := strings.TrimSpace(c.entries[c.openReasoningIx].Detail)
			next := strings.TrimSpace(upd.Text)
			if existing == "" || existing == next || strings.HasPrefix(next, existing) {
				c.entries[c.openReasoningIx].Detail = upd.Text
				if key != "" {
					c.reasoningByKey[key] = c.openReasoningIx
				}
				return
			}
		} else {
			c.entries[c.openReasoningIx].Detail += upd.Text
			if key != "" {
				c.reasoningByKey[key] = c.openReasoningIx
			}
			return
		}
	}

	idx := len(c.entries)
	c.entries = append(c.entries, domain.CollapsibleEntry{
		Kind:      "reasoning",
		Label:     "Reasoning summary",
		Detail:    upd.Text,
		Collapsed: true,
	})
	c.openReasoningIx = idx
	if key != "" {
		c.reasoningByKey[key] = idx
	}
}

func (c *collapsibleCollector) AddToolStarted(ev provider.ToolStartedEvent) {
	if strings.TrimSpace(ev.ToolName) != "" {
		c.toolNames[ev.ToolCallID] = ev.ToolName
	}
	if args := strings.TrimSpace(ev.Arguments.Text); args != "" {
		c.toolArgs[ev.ToolCallID] = args
	}
}

func (c *collapsibleCollector) AddToolCompleted(ev provider.ToolCompletedEvent) {
	c.openReasoningIx = -1
	name := c.toolNames[ev.ToolCallID]
	if name == "" {
		name = string(ev.ToolCallID)
	}
	kind := "tool_activity"
	if strings.HasPrefix(name, "conduit_") {
		kind = "mcp_tool_call"
	}
	args := c.toolArgs[ev.ToolCallID]
	out := strings.TrimSpace(ev.Output.Text)
	var detail string
	switch {
	case args != "" && out != "":
		detail = "Input:\n" + args + "\n\nOutput:\n" + out
	case out != "":
		detail = out
	case args != "":
		detail = "Input:\n" + args
	}
	c.entries = append(c.entries, domain.CollapsibleEntry{
		Kind:      kind,
		Label:     name,
		Detail:    detail,
		Status:    string(ev.Outcome),
		Collapsed: true,
	})
}

func (c *collapsibleCollector) Entries() []domain.CollapsibleEntry {
	out := make([]domain.CollapsibleEntry, 0, len(c.entries))
	for _, entry := range c.entries {
		if entry.Kind == "reasoning" {
			entry.Detail = strings.TrimSpace(entry.Detail)
			if entry.Detail == "" {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}
