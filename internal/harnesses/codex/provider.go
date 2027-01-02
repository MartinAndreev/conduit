package codex

import (
	"runtime"

	"context"
	"encoding/json"
	"github.com/MartinAndreev/conduit/internal/harnesses/codex/rules"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/eventstream"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const adapterVersion = "codex-app-server/1"

// Adapter implements the harness provider contract using Codex App Server.
type Adapter struct {
	config Config
}

func New(config Config) *Adapter {
	return &Adapter{config: withDefaults(config)}
}

func (a *Adapter) Inspect(_ context.Context, request provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{
		ProviderName:    "codex",
		AdapterVersion:  adapterVersion,
		HarnessVersion:  "unknown (archived fixture baseline 0.155.1)",
		ProtocolVersion: "app-server-jsonrpc-v2",
		Capabilities:    codexCapabilities(request.Model, "", configuredLaunchConfigHash(a.config.Sandbox), a.config.Now()),
	}, nil
}

func (a *Adapter) OpenSession(ctx context.Context, request provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.OpenSessionResult{}, adaptererror.Delivery(provider.OperationOpenSession, request.RequestID, false, err)
	}
	if request.Workspace.Path == "" || request.Model.ModelID == "" {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, nil, "workspace path and explicit model ID are required")
	}
	knownMode := request.PermissionMode == provider.PermissionDeny || request.PermissionMode == provider.PermissionAsk
	if !knownMode || a.config.Approval != ApprovalNever {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "Codex adapter supports the deny and ask permission modes, and takes the approval policy from them")
	}
	access, profile, ok := permissionProfileFor(a.config.Sandbox, request.Workspace.Writable)
	if !ok {
		return provider.OpenSessionResult{}, permissionProfileError(profile)
	}
	actual, err := negotiateResultContract(request.ResultContract)
	if err != nil {
		return provider.OpenSessionResult{}, err
	}
	adapterSessionID, err := a.config.NewID("codex-session")
	if err != nil {
		return provider.OpenSessionResult{}, adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, err, "could not allocate adapter session ID")
	}
	mcpEnabled := len(request.MCPServers) > 0
	proc, err := a.config.Launcher.Start(processruntime.Spec{
		Path: a.config.ExecutablePath,
		Args: launchArgumentsWithMCP(access, request.MCPServers),
		Dir:  request.Workspace.Path,
		Env:  launchMCPEnv(request.MCPServers),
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
	hash := launchConfigHashFor(access, mcpEnabled)
	s := &session{
		config:     a.config,
		ref:        provider.SessionRef{AdapterSessionID: provider.AdapterSessionID(adapterSessionID)},
		assignment: request.Assignment,
		model:      request.Model,
		contract:   provider.ResultContractNegotiation{Contract: request.ResultContract, Actual: actual},
		workspace:  request.Workspace.Path,
		// A read-only session asks only about the user's own MCP servers.
		asksPermission: request.PermissionMode == provider.PermissionAsk && (access == projectRootsWrite || mcpEnabled),
		readOnly:       access != projectRootsWrite,
		launchHash:     hash,
		capabilities:   codexCapabilities(request.Model, "", hash, a.config.Now()),
		process:        proc,
		broker:         eventstream.New(a.config.EventBuffer),
		state:          provider.SessionOpening,
		exitDone:       make(chan struct{}),
		closeDone:      make(chan struct{}),
		textVersions:   make(map[string]uint64),
		textBytes:      make(map[string]uint64),
		warnedNative:   make(map[string]struct{}),
	}
	s.rpc = newRPCClient(proc)
	s.rpc.onClosed = s.handleTransportClosed
	s.rpc.maxLineBytes = a.config.MaxLineBytes
	s.rpc.start(s.handleNotification, s.handleServerRequest)
	go s.observeProcessExit()
	s.emit(provider.SessionStateEvent{Previous: provider.SessionStateUnknown, Current: provider.SessionOpening})

	if err := s.initialize(ctx, request); err != nil {
		return provider.OpenSessionResult{}, s.abortOpen(ctx, err)
	}
	return provider.OpenSessionResult{Session: s, Contract: s.contract}, nil
}

// permissionProfileError maps a refused permission profile decision to the
// public open error. Nothing was launched.
func permissionProfileError(decision rules.PermissionProfileDecision) error {
	code := provider.ErrorCapabilityUnsupported
	if decision.Kind == rules.PermissionProfileConflict {
		code = provider.ErrorProtocolViolation
	}
	return adaptererror.New(provider.OperationOpenSession, code, provider.RemoteEffectNotSent, nil, decision.Reason)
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
		return "", &provider.ProviderError{
			Code:         provider.ErrorProtocolViolation,
			Operation:    provider.OperationOpenSession,
			Retry:        provider.RetryNever,
			RemoteEffect: provider.RemoteEffectNotSent,
			Detail:       decision.Reason,
		}
	default:
		return "", &provider.ProviderError{
			Code:         provider.ErrorCapabilityUnsupported,
			Operation:    provider.OperationOpenSession,
			Retry:        provider.RetryNever,
			RemoteEffect: provider.RemoteEffectNotSent,
			Detail:       decision.Reason,
		}
	}
}

// codexCapabilities builds the snapshot. harnessVersion is the bare Codex
// version read from initialize ("0.155.1"), or empty before initialize.
func codexCapabilities(model provider.ModelSelection, harnessVersion, launchHash string, observedAt time.Time) provider.CapabilitySnapshot {
	fixture := "archived live fixture: Codex CLI 0.155.1 with gpt-5.6-luna; configured executable/model not inspected"
	items := []provider.CapabilityObservation{
		{Capability: provider.CapabilityEventText, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Detail: fixture},
		{Capability: provider.CapabilityEventCommand, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Detail: fixture},
		{Capability: provider.CapabilityEventFile, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Detail: fixture},
		{Capability: provider.CapabilityEventTool, Support: provider.SupportUnknown, Evidence: provider.EvidenceDeclared, Detail: "generic tool events were not exercised by the archived fixture"},
		{Capability: provider.CapabilityEventReasoning, Support: provider.SupportUnknown, Evidence: provider.EvidenceLiveObserved, Detail: fixture + "; reasoning lifecycle was observed but summary text was unavailable"},
		{Capability: provider.CapabilitySteerActiveTurn, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Targeting: provider.TargetNativeTurnID, Detail: fixture},
		{Capability: provider.CapabilitySteerNextBoundary, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityTurnInterrupt, Support: provider.SupportSupported, Evidence: provider.EvidenceDeclared, Targeting: provider.TargetNativeTurnID},
		{Capability: provider.CapabilitySessionResume, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilitySessionObserveState, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "adapter-local partial observation"},
		{Capability: provider.CapabilityPermissionRoundTrip, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "App Server approval requests; forwarded in ask mode, never sent by Codex in deny mode"},
		{Capability: provider.CapabilityQuestionRoundTrip, Support: provider.SupportUnknown, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityResultNativeSchema, Support: provider.SupportSupported, Evidence: provider.EvidenceLiveObserved, Detail: fixture},
		{Capability: provider.CapabilityEventsNativeReplay, Support: provider.SupportUnsupported, Evidence: provider.EvidenceDeclared},
		{Capability: provider.CapabilityInputImage, Support: provider.SupportSupported, Evidence: provider.EvidenceFixtureVerified, Detail: "codex turn/start encodes local image/* InputArtifactRef parts as localImage input items"},
	}
	return provider.CapabilitySnapshot{
		ProviderName: "codex", AdapterVersion: adapterVersion, HarnessVersion: harnessVersion,
		ProtocolVersion: "app-server-jsonrpc-v2", Model: model,
		ObservedAt: observedAt, Items: items,
		NativeContext: nativeContextReport(harnessVersion, launchHash, runtime.GOOS),
	}
}

// nativeContextReport derives the snapshot's native context state from the
// adapter's evidence for this harness version and launch hash. An empty
// version (Inspect, or before initialize) matches no evidence. platform is the
// host GOOS; protected paths evidence binds to it.
func nativeContextReport(harnessVersion, launchConfigHash, platform string) provider.NativeContextReport {
	return nativeContextReportFrom(rules.NativeContextEvidence(), harnessVersion, launchConfigHash, platform)
}

// nativeContextReportFrom evaluates the rules against the given evidence, so
// tests can exercise the binding without a recorded entry.
func nativeContextReportFrom(evidence provider.NativeContextEvidenceSet, harnessVersion, launchConfigHash, platform string) provider.NativeContextReport {
	return provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			return rules.DecideNativeContextPolicy(provider.NativeContextFacts{
				Source: source, HarnessVersion: harnessVersion, LaunchConfigHash: launchConfigHash, Evidence: evidence.Sources,
			})
		},
		rules.DecideProtectedPathsPolicy(provider.ProtectedPathsFacts{
			HarnessVersion: harnessVersion, LaunchConfigHash: launchConfigHash, Platform: platform, Evidence: evidence.ProtectedPaths,
		}),
	)
}

var _ provider.Provider = (*Adapter)(nil)
