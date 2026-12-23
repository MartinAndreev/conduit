package chat

import (
	"context"
	"fmt"
	"strings"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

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

var _ BotTurnExecutor = RunnerBotExecutor{}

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
	readOnly := !req.Bot.WorkspaceWritable || req.Bot.Role == domainmcp.RoleAssistant || req.ScopeKind == domainmcp.ScopeGlobalHome
	factory := registry.Factory{
		Options: registry.Options{
			ReadOnly:       readOnly && target.HarnessID == configuration.Codex,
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
	}

	var collapsible []domain.CollapsibleEntry
	var lastNativeError string
	toolNames := make(map[provider.NativeToolCallID]string)
	toolArgs := make(map[provider.NativeToolCallID]string)
	observe := func(ev provider.ProviderEvent) {
		switch body := ev.Body().(type) {
		case provider.ProtocolWarningEvent:
			if body.Code == "native_turn_error" && strings.TrimSpace(body.Detail.Text) != "" {
				lastNativeError = strings.TrimSpace(body.Detail.Text)
			}
		case provider.ReasoningSummaryEvent:
			if strings.TrimSpace(body.Update.Text) != "" {
				collapsible = append(collapsible, domain.CollapsibleEntry{
					Kind:      "reasoning",
					Label:     "Reasoning summary",
					Detail:    body.Update.Text,
					Collapsed: true,
				})
			}
		case provider.ToolStartedEvent:
			if strings.TrimSpace(body.ToolName) != "" {
				toolNames[body.ToolCallID] = body.ToolName
			}
			if args := strings.TrimSpace(body.Arguments.Text); args != "" {
				toolArgs[body.ToolCallID] = args
			}
		case provider.ToolCompletedEvent:
			name := toolNames[body.ToolCallID]
			if name == "" {
				name = string(body.ToolCallID)
			}
			kind := "tool_activity"
			if strings.HasPrefix(name, "conduit_") {
				kind = "mcp_tool_call"
			}
			args := toolArgs[body.ToolCallID]
			out := strings.TrimSpace(body.Output.Text)
			var detail string
			switch {
			case args != "" && out != "":
				detail = "Input:\n" + args + "\n\nOutput:\n" + out
			case out != "":
				detail = out
			case args != "":
				detail = "Input:\n" + args
			}
			collapsible = append(collapsible, domain.CollapsibleEntry{
				Kind:      kind,
				Label:     name,
				Detail:    detail,
				Status:    string(body.Outcome),
				Collapsed: true,
			})
		}
		if req.OnEvent != nil {
			req.OnEvent(ev)
		}
	}

	parts := make([]provider.InputPart, 0, len(req.Parts)+1)
	if strings.TrimSpace(req.HistoryContext) != "" {
		parts = append(parts, provider.InputPart{
			Kind: provider.InputInstruction,
			Text: req.HistoryContext,
		})
	}
	parts = append(parts, req.Parts...)

	memMode := appexec.MemoryModeCompose
	if req.ScopeKind == domainmcp.ScopeGlobalHome {
		memMode = appexec.MemoryModeNone
	}

	// Enforce Private DM isolation at the MCP lease layer: bots running inside a
	// Thread Private DM or Global Home Chat must never invoke conduit_ask_bot to
	// leak DM context into the shared thread group chat or wake sibling bots.
	var deniedCaps []domainmcp.Capability
	if req.Conversation.Mode.IsPrivateDM() {
		deniedCaps = append(deniedCaps, domainmcp.CapCollabAskBot)
	}

	runRes, runErr := e.Runner.RunTurn(ctx, prov, appexec.RunTurnRequest{
		ProjectID:          req.Conversation.ProjectID,
		WorkspaceDir:       workspaceDir,
		ReadOnly:           readOnly,
		Model:              provider.ModelSelection{ProviderID: target.ProviderID, ModelID: target.ModelID, Variant: target.Variant},
		PermissionMode:     e.PermissionMode,
		Parts:              parts,
		Memory:             appexec.MemoryOptions{Mode: memMode},
		BaseCommit:         req.BaseCommit,
		ThreadID:           req.Conversation.ThreadID,
		WorktreeID:         req.WorktreeID,
		BotID:              string(req.Bot.ID),
		Role:               req.Bot.Role,
		ScopeKind:          req.ScopeKind,
		BotSkills:          req.ActiveSkills,
		DeniedCapabilities: deniedCaps,
		EnableMCP:          e.EnableMCP,
		OnEvent:            observe,
	})
	if runErr != nil {
		return BotTurnResult{
			SessionID:    string(runRes.SessionID),
			RunID:        string(runRes.Assignment.RunID),
			Collapsible:  collapsible,
			Capabilities: runRes.Capabilities,
		}, runErr
	}
	if runRes.Dispatch.Kind != appexec.ResultDispatched {
		return BotTurnResult{
			SessionID:    string(runRes.SessionID),
			RunID:        string(runRes.Assignment.RunID),
			Collapsible:  collapsible,
			Capabilities: runRes.Capabilities,
		}, fmt.Errorf("bot turn dispatch %s: %s", runRes.Dispatch.Kind, runRes.Dispatch.Reason)
	}
	if !runRes.Report.Complete() {
		detail := runRes.Report.Reason
		if lastNativeError != "" {
			detail = fmt.Sprintf("%s (%s)", detail, lastNativeError)
		}
		return BotTurnResult{
			SessionID:    string(runRes.SessionID),
			RunID:        string(runRes.Assignment.RunID),
			Collapsible:  collapsible,
			Capabilities: runRes.Capabilities,
		}, fmt.Errorf("bot turn report %s: %s", runRes.Report.Kind, detail)
	}

	reply := strings.TrimSpace(runRes.Report.Text)
	if reply == "" {
		reply = fmt.Sprintf("(%s completed without text output)", req.Bot.Handle)
	}
	return BotTurnResult{
		ReplyText:    reply,
		SessionID:    string(runRes.SessionID),
		RunID:        string(runRes.Assignment.RunID),
		Collapsible:  collapsible,
		Capabilities: runRes.Capabilities,
	}, nil
}
