package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/protocol"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/plugins"
	pluginrules "github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// PluginToolsPort is the consumer-side port for the tools of running plugins,
// satisfied by internal/app/plugins.Service.
type PluginToolsPort interface {
	AgentTools() []plugins.AgentTool
	CallAgentTool(ctx context.Context, call plugins.AgentToolCall) (plugins.AgentToolAnswer, error)
}

func pluginTools(ports Ports) []ToolEntry {
	if ports.Plugins == nil {
		return nil
	}
	tools := ports.Plugins.AgentTools()
	out := make([]ToolEntry, 0, len(tools))
	for _, tool := range tools {
		if pluginrules.IsAgentToolName(tool.Name) {
			out = append(out, pluginToolEntry(ports, tool))
		}
	}
	return out
}

func pluginTool(ports Ports, name mcp.ToolName) (ToolEntry, bool) {
	if !pluginrules.IsAgentToolName(string(name)) {
		return ToolEntry{}, false
	}
	for _, entry := range pluginTools(ports) {
		if entry.Spec.Name == name {
			return entry, true
		}
	}
	return ToolEntry{}, false
}

func pluginToolEntry(ports Ports, tool plugins.AgentTool) ToolEntry {
	entry := ToolEntry{
		Spec: mcp.ToolSpec{
			Name:               mcp.ToolName(tool.Name),
			Description:        tool.Description,
			RequiredCapability: mcp.CapPluginRead,
			Scope:              mcp.ToolScopeProject,
			InputSchema:        tool.InputSchema,
		},
		ForeignArgs: true,
		Execute: func(ctx context.Context, ports Ports, _ mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
			if ports.Plugins == nil {
				return nil, mcp.ErrServiceUnavailable
			}
			// Only reading: a tool that writes runs from its approved card.
			answer, err := ports.Plugins.CallAgentTool(ctx, plugins.AgentToolCall{Name: tool.Name, Arguments: rawArgs, Access: plugins.AccessRead})
			if err != nil {
				return nil, mapPluginErr(tool, err)
			}
			images := make([]protocol.ContentItem, 0, len(answer.Images))
			for _, image := range answer.Images {
				images = append(images, protocol.ContentItem{Type: "image", Data: image.Data, MimeType: image.MimeType})
			}
			return RichResult{Metadata: answer, Content: images}, nil
		},
	}
	if tool.Access == plugins.AccessRead {
		return entry
	}
	red := ports.redactor()
	entry.Spec.RequiredCapability = mcp.CapPluginWrite
	entry.Spec.RequiresApproval = true
	entry.Spec.Description += " It can change data, so a person has to approve every call."
	entry.ApprovalSummary = func(args json.RawMessage) string {
		return fmt.Sprintf("Plugin %q (%s): run %q%s, which can change data", tool.PluginName, tool.PluginID, tool.Tool, onConnections(tool, args))
	}
	entry.ValidateApprovalArgs = func(rawArgs json.RawMessage) (json.RawMessage, string, error) {
		return checkShownArgs(rawArgs, red)
	}
	return entry
}

// onConnections names the connections whose ids are in the arguments. An id says
// nothing to the person who approves.
func onConnections(tool plugins.AgentTool, rawArgs json.RawMessage) string {
	var args map[string]any
	_ = json.Unmarshal(rawArgs, &args)
	var names []string
	for _, key := range slices.Sorted(maps.Keys(args)) {
		if id, ok := args[key].(string); ok && tool.Connections[id] != "" {
			names = append(names, fmt.Sprintf("%q", tool.Connections[id]))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " on " + strings.Join(names, ", ")
}

type keepAll struct{}

func (keepAll) Redact(text string) redaction.Result { return redaction.Result{Text: text} }

// checkShownArgs refuses arguments that the approval card cannot show exactly as
// they would run.
func checkShownArgs(rawArgs json.RawMessage, red redaction.Redactor) (json.RawMessage, string, error) {
	exact, err := canonicalRedactedJSON(rawArgs, keepAll{})
	if err != nil {
		return nil, "", err
	}
	if !strings.HasPrefix(exact, "{") {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "arguments must be an object"}
	}
	shown, err := canonicalRedactedJSON(rawArgs, red)
	if err != nil {
		return nil, "", err
	}
	if shown != exact {
		return nil, "", &ToolError{
			Code:    "arguments_not_shown",
			Message: "the arguments have something that looks like a password or a key, so a person cannot see them in full before approving; leave it out",
		}
	}
	if hasInvisible(rawArgs) {
		return nil, "", &ToolError{
			Code:    "arguments_not_shown",
			Message: "the arguments have invisible characters, so a person cannot see them in full before approving; leave them out",
		}
	}
	return json.RawMessage(exact), "", nil
}

// blankRunes are letters, symbols and marks that fonts draw as nothing.
const blankRunes = "\u034f\u115f\u1160\u17b4\u17b5\u2800\u3164\uffa0"

func hasInvisible(rawArgs json.RawMessage) bool {
	var value any
	_ = json.Unmarshal(rawArgs, &value)
	return invisibleIn(value)
}

func invisibleIn(value any) bool {
	switch v := value.(type) {
	case string:
		return strings.ContainsFunc(v, func(r rune) bool {
			return !strings.ContainsRune("\n\r\t", r) && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || strings.ContainsRune(blankRunes, r))
		})
	case []any:
		for _, item := range v {
			if invisibleIn(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			if invisibleIn(key) || invisibleIn(item) {
				return true
			}
		}
	}
	return false
}

func mapPluginErr(tool plugins.AgentTool, err error) error {
	code := "plugin_error"
	var call *plugins.CallError
	if errors.As(err, &call) {
		code = string(call.Code)
	}
	return &ToolError{Code: code, Message: fmt.Sprintf("plugin %s: %s", tool.PluginID, err)}
}
