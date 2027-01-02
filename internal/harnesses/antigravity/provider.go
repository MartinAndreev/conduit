// Package antigravity composes the shared ACP client for the Antigravity
// harness (`agy acp`). It owns only Antigravity launch details and extension
// knowledge; ACP semantics stay in the acp package.
package antigravity

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/harnesses/acp"
	"github.com/MartinAndreev/conduit/internal/harnesses/antigravity/rules"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	providerName   = "antigravity"
	adapterVersion = "antigravity-acp/1"
	executable     = "agy"
)

// Provider is the Antigravity harness adapter.
type Provider struct {
	adapter *acp.Adapter
}

// New returns the Antigravity adapter. Config.ExecutablePath overrides "agy".
func New(config acp.Config) *Provider {
	return &Provider{adapter: acp.New(Descriptor(), config)}
}

func (p *Provider) Inspect(ctx context.Context, request provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return p.adapter.Inspect(ctx, request)
}

func (p *Provider) OpenSession(ctx context.Context, request provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	request.Model.ProviderID, request.Model.ModelID = configuration.CanonicalModel(
		configuration.Antigravity, request.Model.ProviderID, request.Model.ModelID)
	return p.adapter.OpenSession(ctx, request)
}

// Descriptor is the Antigravity hook for the shared ACP client. Antigravity
// inherits its credentials and cached CLI login from the environment, so no
// environment entries are added. An agent that cannot switch to mode "auto"
// fails OpenSession. Sessions start `agy acp --sandbox
// --include-default-customizations=false` with a launch hash bound to evidence.
func Descriptor() acp.Descriptor {
	return acp.Descriptor{
		ProviderName:   providerName,
		AdapterVersion: adapterVersion,
		Executable:     executable,
		Args:           append([]string(nil), acpArguments...),
		ParseVersion:   ParseVersion,
		// Recorded live against agy 1.5.13 (2026-11-21): Antigravity exposes no
		// provider selector (ProviderConfigID stays empty) and carries
		// reasoning effort through the "thought_level" config option (values
		// are model-dependent, e.g. low/medium/high/xhigh).
		VariantConfigID: "thought_level",
		// Recorded against agy 1.6.7 (2026-12-31): Gemini Carbon and the
		// Claude models stop at high, no model offers none or max, and the
		// orchestrator models have no thought_level at all. Conduit offered
		// those efforts for every model, so saved bots carry them.
		VariantSubstitutes: map[string][]string{
			"none":       {"low"},
			"minimal":    {"low"},
			"xhigh":      {"high"},
			"max":        {"xhigh", "high"},
			"ultra":      {"xhigh", "high"},
			"persistent": {"xhigh", "high"},
		},
		VariantOptional: true,
		MCPCallOf:       mcpCallOf,
		// Recorded against agy 1.6.7 (2026-12-31): after "deny" the tool call
		// fails, the prompt ends with end_turn, and the model is not asked again.
		RefusalEndsTurn: true,
		// Martin, 2026-11-21: Antigravity sessions require mode "auto"
		// (workspace edits and safe commands approved automatically; default
		// mode would turn edits and commands into auto-rejected permission
		// requests).
		// Recorded against agy 1.6.7 (2027-01-02): "auto" is not offered without
		// the OS terminal sandbox, or to every account. "accept-edits" edits the
		// workspace freely too, and asks about each command.
		SessionSettings: []acp.ConfigSetting{{ConfigID: "mode", Value: "auto", AskFallback: "accept-edits"}},
		// Recorded against agy 1.6.7 (2027-01-02): "default" asks about every
		// edit and command, and Conduit refuses them. "plan" asks about the same
		// and protects nothing more, but makes the model write a plan and wait
		// for the user instead of doing what it was asked.
		ReadOnlySessionSettings: []acp.ConfigSetting{{ConfigID: "mode", Value: "default"}},
		CapabilityOverrides:     capabilityOverrides,
		NativeContextEvidence:   rules.NativeContextEvidence(),
		PlanLaunch: func(execPath, workspaceDir string) acp.LaunchPlan {
			return planLaunch(execPath, workspaceDir, "")
		},
	}
}

// mcpCallOf reads `call_mcp_tool`, through which agy calls the MCP servers of
// the client (recorded on 1.6.7). Its kind is "execute", like a shell command.
// agy itself writes the name and accepts no other keys; keys are matched
// exactly, because encoding/json would also take "servername".
func mcpCallOf(name string, rawInput json.RawMessage) acp.MCPCall {
	if name != "call_mcp_tool" {
		return acp.MCPCall{}
	}
	var input map[string]json.RawMessage
	var call acp.MCPCall
	if json.Unmarshal(rawInput, &input) != nil || json.Unmarshal(input["ServerName"], &call.Server) != nil ||
		json.Unmarshal(input["ToolName"], &call.Tool) != nil {
		return acp.MCPCall{}
	}
	call.Arguments = input["Arguments"]
	return call
}

// VersionCommand is the probe a discovery owner may run.
func VersionCommand() (string, []string) {
	return executable, []string{"--version"}
}

var semanticVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?$`)

// ParseVersion normalizes an Antigravity version. Both `agy --version` and
// initialize `agentInfo.version` were recorded live on 1.5.13 as a bare
// semantic version ("1.5.13"); one optional "agy " or "v" prefix is also
// accepted. Anything else is unknown ("").
func ParseVersion(value string) string {
	value = strings.TrimSpace(value)
	if trimmed, ok := strings.CutPrefix(value, "agy "); ok {
		value = trimmed
	} else {
		value = strings.TrimPrefix(value, "v")
	}
	if !semanticVersion.MatchString(value) {
		return ""
	}
	return value
}

// capabilityOverrides keeps active-turn steering unsupported until a steering
// wire contract is recorded and supported by the shared ACP client.
func capabilityOverrides(_ acp.AgentFacts) []provider.CapabilityObservation {
	return []provider.CapabilityObservation{
		{
			Capability: provider.CapabilitySteerActiveTurn,
			Support:    provider.SupportUnsupported,
			Evidence:   provider.EvidenceDeclared,
			Detail:     "antigravity steering wire shape is not recorded; base ACP has no steering",
		},
	}
}

var _ provider.Provider = (*Provider)(nil)
