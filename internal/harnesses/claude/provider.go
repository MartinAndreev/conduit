package claude

import (
	"runtime"

	"context"
	"encoding/json"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/claude/rules"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	adapterVersion  = "claude-code-stream-json/1"
	protocolVersion = "claude-p-stream-json"
	providerName    = "claude"
)

// Adapter implements the harness provider contract by driving the user's own
// `claude` executable in headless stream-json mode.
type Adapter struct {
	config Config
}

func New(config Config) *Adapter {
	return &Adapter{config: withDefaults(config)}
}

// Inspect reports declared and fixture evidence without launching claude.
func (a *Adapter) Inspect(_ context.Context, request provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{
		ProviderName:    providerName,
		AdapterVersion:  adapterVersion,
		HarnessVersion:  "unknown (live evidence baseline 2.1.316)",
		ProtocolVersion: protocolVersion,
		Capabilities:    claudeCapabilities(request.Model, "", a.config.Now()),
	}, nil
}

// OpenSession launches one long-lived `claude -p` process, initializes its
// control protocol, and refuses a missing login. Every failure after launch
// kills and reaps the owned process before returning.
func (a *Adapter) OpenSession(ctx context.Context, request provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.OpenSessionResult{}, adaptererror.Delivery(provider.OperationOpenSession, request.RequestID, false, err)
	}
	if request.Workspace.Path == "" || request.Model.ModelID == "" {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, nil, "workspace path and explicit model ID are required")
	}
	if request.PermissionMode != provider.PermissionDeny && request.PermissionMode != provider.PermissionAsk {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "Claude adapter supports deny and ask permission modes only")
	}
	actual, err := negotiateResultContract(request.ResultContract)
	if err != nil {
		return provider.OpenSessionResult{}, err
	}
	adapterSessionID, err := a.config.NewID("claude-session")
	if err != nil {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, err, "could not allocate adapter session ID")
	}
	nativeSessionID, err := a.config.NewUUID()
	if err != nil {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, err, "could not allocate native session ID")
	}
	var schema json.RawMessage
	if actual == provider.SchemaNative {
		schema = request.ResultContract.Schema
	}
	for _, srv := range request.MCPServers {
		if srv.ConfigFilePath == "" {
			return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, nil, "Claude MCP injection requires a lease-owned ConfigFilePath (never inline token secrets in argv)")
		}
	}
	mcpEnabled := len(request.MCPServers) > 0
	writable := request.Workspace.Writable
	// A read-only session asks only about MCP tools: a card must not give it
	// rights over the workspace that it was opened without.
	asksPermission := request.PermissionMode == provider.PermissionAsk && (writable || mcpEnabled)
	environment := a.config.Environ()
	var own userMCP
	if mcpEnabled {
		own = findUserMCP(environment, request.Workspace.Path, request.MCPServers)
	}
	proc, err := a.config.Launcher.Start(processruntime.Spec{
		Path: a.config.ExecutablePath,
		Args: launchArgumentsForSession(
			nativeSessionID,
			request.Model.ModelID,
			request.Model.Variant,
			request.Model.SpeedMode,
			request.Model.ContextWindowTokens,
			schema,
			request.MCPServers,
			own,
			writable,
			asksPermission,
			request.Workspace.Path,
		),
		Dir:        request.Workspace.Path,
		Env:        launchEnvironment(environment),
		ReplaceEnv: true,
	})
	if err != nil {
		return provider.OpenSessionResult{}, &provider.ProviderError{
			Code: provider.ErrorExecutableMissing, Operation: provider.OperationOpenSession,
			RequestID: provider.Some(request.RequestID), Retry: provider.RetryNever,
			RemoteEffect: provider.RemoteEffectNotSent, Cause: err,
		}
	}
	if request.OnProcessStarted != nil {
		request.OnProcessStarted(proc.PID())
	}
	s := newSession(a.config, sessionBinding{
		ref:            provider.SessionRef{AdapterSessionID: provider.AdapterSessionID(adapterSessionID)},
		nativeSession:  nativeSessionID,
		workspace:      request.Workspace.Path,
		writable:       writable,
		assignment:     request.Assignment,
		model:          request.Model,
		contract:       provider.ResultContractNegotiation{Contract: request.ResultContract, Actual: actual},
		mcpEnabled:     mcpEnabled,
		asksPermission: asksPermission,
	}, proc)
	s.start()

	if err := s.initialize(ctx, request); err != nil {
		return provider.OpenSessionResult{}, s.abortOpen(ctx, err)
	}
	return provider.OpenSessionResult{Session: s, Contract: s.contract}, nil
}

func negotiateResultContract(contract provider.ResultContractRef) (provider.SchemaEnforcement, error) {
	decision := rules.DecideResultEnforcement(rules.ResultEnforcementFacts{
		SchemaPresent: len(contract.Schema) != 0,
		NativeAllowed: contract.Allows(provider.SchemaNative),
		SchemaValid:   json.Valid(contract.Schema),
		NoneAllowed:   contract.Allows(provider.SchemaNone),
	})
	switch decision.Kind {
	case rules.ResultEnforcementNative:
		return provider.SchemaNative, nil
	case rules.ResultEnforcementNone:
		return provider.SchemaNone, nil
	case rules.ResultEnforcementInvalidSchema:
		return "", adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, nil, decision.Reason)
	default:
		return "", adaptererror.New(provider.OperationOpenSession, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, decision.Reason)
	}
}

// claudeCapabilities reports evidence honestly. The 2026-11-07 live recording
// (claude 2.1.316, no login) proves only the control protocol, delivery echo,
// interrupt receipt and result shapes. Model output, tools, steer during an
// active turn, structured_output and sandbox behaviour are fixture-only.
func claudeCapabilities(model provider.ModelSelection, harnessVersion string, observedAt time.Time) provider.CapabilitySnapshot {
	return claudeCapabilitiesForLaunch(model, harnessVersion, observedAt, false)
}

func claudeCapabilitiesForLaunch(model provider.ModelSelection, harnessVersion string, observedAt time.Time, mcpEnabled bool) provider.CapabilitySnapshot {
	return claudeCapabilitiesForSession(model, harnessVersion, observedAt, mcpEnabled, true, false)
}

func claudeCapabilitiesForSession(model provider.ModelSelection, harnessVersion string, observedAt time.Time, mcpEnabled, writable, asksPermission bool) provider.CapabilitySnapshot {
	const fixtureOnly = "synthesized fixture shapes; not observed live with a logged-in claude"
	items := []provider.CapabilityObservation{
		{Capability: provider.CapabilityEventText, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: fixtureOnly},
		{Capability: provider.CapabilityEventTool, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: fixtureOnly},
		{Capability: provider.CapabilityEventCommand, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: fixtureOnly},
		{Capability: provider.CapabilityEventFile, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: fixtureOnly},
		{Capability: provider.CapabilityEventReasoning, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: fixtureOnly + "; thinking text is not a proven summary"},
		{Capability: provider.CapabilitySteerActiveTurn, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Targeting: provider.TargetSessionLease, Detail: "priority now message; steer during an active turn was not observed live"},
		{Capability: provider.CapabilitySteerNextBoundary, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityTurnInterrupt, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Targeting: provider.TargetSessionLease, Detail: "interrupt control response is a receipt; only a later result proves the stop"},
		{Capability: provider.CapabilitySessionResume, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilitySessionObserveState, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "adapter-local partial observation"},
		{Capability: provider.CapabilityPermissionRoundTrip, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "can_use_tool; forwarded in ask mode. Equivalence of acceptEdits, sandboxed Bash and disallowed web tools to deny mode is unverified"},
		{Capability: provider.CapabilityQuestionRoundTrip, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityResultNativeSchema, Support: provider.SupportUnknown, Evidence: provider.EvidenceFixtureVerified, Detail: "--json-schema structured_output was not observed live"},
		{Capability: provider.CapabilityEventsNativeReplay, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityInputImage, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "claude stream-json encodes supported image/* InputArtifactRef parts as Anthropic base64 image content blocks"},
	}
	return provider.CapabilitySnapshot{
		ProviderName: providerName, AdapterVersion: adapterVersion, HarnessVersion: harnessVersion,
		ProtocolVersion: protocolVersion, Model: model, ObservedAt: observedAt, Items: items,
		NativeContext: nativeContextReportForSession(harnessVersion, runtime.GOOS, mcpEnabled, writable, asksPermission),
	}
}

// nativeContextReport derives the snapshot's native context state from the
// adapter's evidence for the real harness version and launch configuration. An
// empty version, as in Inspect or before initialize, matches no evidence.
// platform is the host GOOS; protected paths evidence binds to it.
func nativeContextReport(harnessVersion, platform string) provider.NativeContextReport {
	return nativeContextReportForSession(harnessVersion, platform, false, true, false)
}

func nativeContextReportForLaunch(harnessVersion, platform string, mcpEnabled bool) provider.NativeContextReport {
	return nativeContextReportForSession(harnessVersion, platform, mcpEnabled, true, false)
}

func nativeContextReportForSession(harnessVersion, platform string, mcpEnabled, writable, asksPermission bool) provider.NativeContextReport {
	configHash := launchConfigHashForSession(mcpEnabled, writable, asksPermission)
	evidence := rules.NativeContextEvidence()
	return provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			return rules.DecideNativeContextPolicy(provider.NativeContextFacts{
				Source: source, HarnessVersion: harnessVersion, LaunchConfigHash: configHash, Evidence: evidence.Sources,
			})
		},
		rules.DecideProtectedPathsPolicy(provider.ProtectedPathsFacts{
			HarnessVersion: harnessVersion, LaunchConfigHash: configHash, Platform: platform, Evidence: evidence.ProtectedPaths,
		}),
	)
}

var _ provider.Provider = (*Adapter)(nil)
