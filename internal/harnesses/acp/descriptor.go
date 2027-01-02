package acp

import (
	"runtime"

	"encoding/json"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/acp/rules"
	internalid "github.com/MartinAndreev/conduit/internal/id"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// ProtocolVersion is the only ACP protocol version this client speaks.
const ProtocolVersion = 1

const protocolName = "acp/1"

// Descriptor is the hook through which a harness package composes the shared
// ACP client. ACP semantics stay in this package; harness-specific launch
// details and extension knowledge stay with the harness owner.
type Descriptor struct {
	// ProviderName and AdapterVersion identify the harness adapter.
	ProviderName   string
	AdapterVersion string
	// Executable is the default command; Config.ExecutablePath overrides it.
	Executable string
	// Args start the agent in ACP stdio mode.
	Args []string
	// Env holds extra KEY=VALUE entries appended to the inherited environment.
	Env []string
	// ParseVersion normalizes a native version string (initialize
	// agentInfo.version) into HarnessVersion. An empty result means unknown.
	ParseVersion func(string) string
	// RecognizedNotifications lists native extension notification methods the
	// harness owner classified as administrative. They are ignored silently;
	// any other unknown notification is warned once per method.
	RecognizedNotifications []string
	// ProviderConfigID names the session config option that carries a
	// non-empty ModelSelection.ProviderID; empty means the harness cannot
	// select a provider. VariantConfigID does the same for
	// ModelSelection.Variant, which means reasoning effort for every harness.
	ProviderConfigID string
	VariantConfigID  string
	// VariantSubstitutes lists, per requested effort, the values to use when
	// the selected model does not offer it, best first.
	VariantSubstitutes map[string][]string
	// VariantOptional is true when some models of the agent have no effort
	// option; a requested effort is then left out for them.
	VariantOptional bool
	// MCPCallOf returns the MCP call that a native tool call carries, for an
	// agent that calls every MCP server through one tool of its own. name is
	// the tool the agent runs, not a title the model writes. A call without
	// MCP gives a zero value. Nil means the agent has no such tool.
	MCPCallOf func(name string, rawInput json.RawMessage) MCPCall
	// RefusalEndsTurn is true when the agent ends the turn on a refused
	// permission without telling the model, which then never answers.
	RefusalEndsTurn bool
	// SessionSettings are session config values the harness requires. They
	// are applied after session/new and model selection; a setting the agent
	// cannot honour fails OpenSession.
	SessionSettings []ConfigSetting
	// ReadOnlySessionSettings are session config values applied instead of
	// SessionSettings when OpenSession is requested with a read-only workspace
	// (Workspace.Writable == false). Empty means read-only mode is unsupported.
	ReadOnlySessionSettings []ConfigSetting
	// CapabilityOverrides replaces baseline observations by capability. It
	// receives the agent's initialize facts, or zero facts during Inspect.
	CapabilityOverrides func(AgentFacts) []provider.CapabilityObservation
	// NativeContextEvidence holds this agent's recorded native context proof.
	// It lives on the descriptor because ACP agents share a client but not their
	// behaviour: one agent's recording says nothing about another at any version.
	NativeContextEvidence provider.NativeContextEvidenceSet
	// PlanLaunch builds the subprocess invocation and launch-bound evidence
	// metadata (such as an OS sandbox wrapper and placeholder-normalized launch
	// hash) for one session. When nil, Adapter starts Config.ExecutablePath
	// directly with Descriptor.Args and Descriptor.Env and an empty hash.
	PlanLaunch func(executable, workspaceDir string) LaunchPlan
}

// MCPCall names one call of an MCP tool.
type MCPCall struct {
	Server    string
	Tool      string
	Arguments json.RawMessage
}

// LaunchPlan is the planned subprocess invocation of one ACP agent together
// with the launch-bound metadata used to evaluate native context evidence.
type LaunchPlan struct {
	Spec processruntime.Spec
	// ConfigHash identifies the launch configuration evidence is bound to
	// (with host-specific paths replaced by placeholders). Empty matches no
	// evidence.
	ConfigHash string
	// Platform is the host OS name bound to protected_paths evidence. Empty
	// defaults to runtime.GOOS.
	Platform string
	// SandboxApplied reports whether an OS sandbox protecting Conduit's
	// directories was applied to Spec. When false, protected_paths stays
	// unknown with SandboxRefusal as its reason regardless of evidence.
	SandboxApplied bool
	SandboxRefusal string
}

// ConfigSetting is one required ACP session config option value.
type ConfigSetting struct {
	ConfigID string
	Value    string
	// AskFallback is the value for an agent that does not offer Value, and only
	// in a session where a human answers what the agent then asks about.
	AskFallback string
}

// AgentFacts are the native observations from the initialize response that a
// descriptor may interpret. Meta is agentCapabilities._meta, unparsed.
type AgentFacts struct {
	Observed              bool
	ProtocolVersion       int
	AgentName             string
	AgentVersion          string
	LoadSession           bool
	CloseSupported        bool
	PromptImage           bool
	PromptEmbeddedContext bool
	Meta                  json.RawMessage
}

// Config contains launch and bounding policy common to ACP harnesses.
// Credentials stay in the inherited process environment.
type Config struct {
	ExecutablePath string
	EventBuffer    int
	// MaxLineBytes bounds one native JSON-RPC line. A longer line stops the
	// transport and loses the session. Nonpositive selects 128 MiB.
	MaxLineBytes int
	// MaxTextBytes bounds text copied from one native field into one event.
	MaxTextBytes int
	// StopGrace bounds each close phase: session/close, exit after stdin
	// close, and reaping after the group kill.
	StopGrace time.Duration
	Launcher  processruntime.Launcher
	Now       func() time.Time
	NewID     func(prefix string) (string, error)
}

const (
	defaultMaxLineBytes = 128 * 1024 * 1024
	defaultMaxTextBytes = 64 * 1024
	// maxNativeErrorBytes bounds native error and warning text in one event.
	maxNativeErrorBytes = 4 * 1024
)

func withDefaults(descriptor Descriptor, config Config) Config {
	if config.ExecutablePath == "" {
		config.ExecutablePath = descriptor.Executable
	}
	if config.EventBuffer < 1 {
		config.EventBuffer = 256
	}
	if config.MaxLineBytes < 1 {
		config.MaxLineBytes = defaultMaxLineBytes
	}
	if config.MaxTextBytes < 1 {
		config.MaxTextBytes = defaultMaxTextBytes
	}
	if config.StopGrace <= 0 {
		config.StopGrace = 2 * time.Second
	}
	if config.Launcher == nil {
		config.Launcher = processruntime.ExecLauncher{}
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.NewID == nil {
		config.NewID = internalid.New
	}
	return config
}

// baselineCapabilities are the ACP observations shared by every harness.
// Evidence names the sanitized protocol fixtures in testdata.
func baselineCapabilities() []provider.CapabilityObservation {
	const fixture = "sanitized ACP JSON-RPC fixtures; configured executable not inspected"
	return []provider.CapabilityObservation{
		{Capability: provider.CapabilityEventText, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: fixture},
		{Capability: provider.CapabilityEventTool, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: fixture},
		{Capability: provider.CapabilityEventCommand, Support: provider.SupportSupported, Evidence: provider.EvidenceDeclared, Detail: "ACP execute tool kind; command output and exit code are not standardized"},
		{Capability: provider.CapabilityEventFile, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: fixture + "; file activity is the agent's own report"},
		{Capability: provider.CapabilityEventReasoning, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: "agent thought text exists but is not a proven summary"},
		{Capability: provider.CapabilitySteerActiveTurn, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared, Detail: "base ACP has no steering"},
		{Capability: provider.CapabilitySteerNextBoundary, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared, Detail: "base ACP has no steering"},
		{Capability: provider.CapabilityTurnInterrupt, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Targeting: provider.TargetSessionLease, Detail: "session/cancel notification; receipt only"},
		{Capability: provider.CapabilitySessionResume, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilitySessionObserveState, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "adapter-local partial observation"},
		{Capability: provider.CapabilityPermissionRoundTrip, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "session/request_permission; forwarded in ask mode, answered reject_once in deny mode"},
		{Capability: provider.CapabilityQuestionRoundTrip, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared, Detail: "elicitation requests are declined automatically"},
		{Capability: provider.CapabilityResultNativeSchema, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared, Detail: "ACP has no native result schema"},
		{Capability: provider.CapabilityEventsNativeReplay, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityInputImage, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "ACP resource_link carries image URI and mimeType"},
	}
}

func (a *Adapter) capabilities(model provider.ModelSelection, facts AgentFacts, launch LaunchPlan, observedAt time.Time) provider.CapabilitySnapshot {
	items := baselineCapabilities()
	if a.descriptor.CapabilityOverrides != nil {
		for _, override := range a.descriptor.CapabilityOverrides(facts) {
			replaced := false
			for index := range items {
				if items[index].Capability == override.Capability {
					items[index] = override
					replaced = true
				}
			}
			if !replaced {
				items = append(items, override)
			}
		}
	}
	harnessVersion := ""
	if facts.Observed && a.descriptor.ParseVersion != nil {
		harnessVersion = a.descriptor.ParseVersion(facts.AgentVersion)
	}
	// Evidence is matched before the display fallback below, so the literal
	// "unknown" can never be treated as a version that was recorded.
	nativeContext := a.nativeContextReport(harnessVersion, launch)
	if harnessVersion == "" {
		harnessVersion = "unknown"
	}
	return provider.CapabilitySnapshot{
		ProviderName: a.descriptor.ProviderName, AdapterVersion: a.descriptor.AdapterVersion,
		HarnessVersion: harnessVersion, ProtocolVersion: protocolName,
		Model: model, ObservedAt: observedAt, Items: items, NativeContext: nativeContext,
	}
}

// nativeContextReport derives the snapshot's native context state from the
// descriptor's evidence and the session's planned launch. session/new sends
// mcpServers:[], which only declares that Conduit adds none; the agent may
// still load its own, so it proves nothing. An empty launchConfigHash (such as
// during Inspect or without PlanLaunch) matches no evidence, so isolation
// stays unclaimed.
func (a *Adapter) nativeContextReport(harnessVersion string, launch LaunchPlan) provider.NativeContextReport {
	platform := launch.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	evidence := a.descriptor.NativeContextEvidence
	sandboxPlanned := a.descriptor.PlanLaunch != nil && (launch.ConfigHash != "" || launch.SandboxRefusal != "")
	return provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			return rules.DecideNativeContextPolicy(provider.NativeContextFacts{
				Source: source, HarnessVersion: harnessVersion, LaunchConfigHash: launch.ConfigHash, Evidence: evidence.Sources,
			})
		},
		rules.DecideLaunchProtectedPaths(sandboxPlanned, launch.SandboxApplied, launch.SandboxRefusal, provider.ProtectedPathsFacts{
			HarnessVersion: harnessVersion, LaunchConfigHash: launch.ConfigHash, Platform: platform, Evidence: evidence.ProtectedPaths,
		}),
	)
}
