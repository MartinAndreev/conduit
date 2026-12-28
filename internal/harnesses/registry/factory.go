// Package registry resolves configured Conduit harness IDs to their concrete
// provider.Provider implementations. Supported IDs remain owned by
// internal/configuration; this package maps every supported ID through one
// descriptor table so callers never branch on concrete harness adapters.
package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/harnesses/acp"
	"github.com/MartinAndreev/conduit/internal/harnesses/antigravity"
	"github.com/MartinAndreev/conduit/internal/harnesses/claude"
	"github.com/MartinAndreev/conduit/internal/harnesses/codex"
	"github.com/MartinAndreev/conduit/internal/harnesses/fx"
	"github.com/MartinAndreev/conduit/internal/harnesses/opencode"
	"github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

var (
	// ErrUnsupportedHarness reports a harness ID outside configuration.Supported().
	ErrUnsupportedHarness = errors.New("unsupported harness")
	// ErrReadOnlyUnsupported reports a read-only request for a harness adapter
	// that does not yet enforce a read-only workspace sandbox (currently only
	// codex supports read-only).
	ErrReadOnlyUnsupported = errors.New("harness does not support read-only workspace mode")
)

// Options customize constructed adapters. Zero values select adapter defaults.
type Options struct {
	Launcher process.Launcher
	// ReadOnly requires read-only workspace isolation (e.g. for memory audit
	// turns). Resolve fails closed with ErrReadOnlyUnsupported for harnesses
	// that cannot enforce read-only mode.
	ReadOnly bool
	// Variant forwards optional reasoning effort to adapters that take it in
	// adapter config (such as Codex ReasoningEffort: low, medium, high).
	Variant string
	// CodexEphemeral runs Codex threads without persisting native thread files.
	CodexEphemeral bool
}

// Factory builds concrete provider.Provider instances for configured harnesses.
type Factory struct {
	Options Options
}

type descriptor struct {
	supportsReadOnly bool
	// asksPermission marks adapters that forward native permission requests and
	// deliver the answer. The others accept only provider.PermissionDeny.
	asksPermission bool
	build          func(executable string, opts Options) provider.Provider
}

var descriptors = map[configuration.HarnessID]descriptor{
	configuration.Codex: {
		supportsReadOnly: true,
		build: func(executable string, opts Options) provider.Provider {
			sandbox := codex.SandboxWorkspaceWrite
			if opts.ReadOnly {
				sandbox = codex.SandboxReadOnly
			}
			return codex.New(codex.Config{
				ExecutablePath: executable,
				Launcher:       opts.Launcher,
				Sandbox:        sandbox,
				Approval:       codex.ApprovalNever,
				Reasoning:      codexReasoning(opts.Variant),
				Ephemeral:      opts.CodexEphemeral,
			})
		},
	},
	configuration.OpenCode: {
		supportsReadOnly: true,
		build: func(executable string, opts Options) provider.Provider {
			return opencode.New(opencode.Config{
				ExecutablePath: executable,
				Launcher:       opts.Launcher,
			})
		},
	},
	configuration.Claude: {
		supportsReadOnly: true,
		build: func(executable string, opts Options) provider.Provider {
			return claude.New(claude.Config{
				ExecutablePath: executable,
				Launcher:       opts.Launcher,
			})
		},
	},
	configuration.FX: {
		supportsReadOnly: false,
		asksPermission:   true,
		build: func(executable string, opts Options) provider.Provider {
			return fx.New(acp.Config{
				ExecutablePath: executable,
				Launcher:       opts.Launcher,
			})
		},
	},
	configuration.Antigravity: {
		supportsReadOnly: true,
		asksPermission:   true,
		build: func(executable string, opts Options) provider.Provider {
			return antigravity.New(acp.Config{
				ExecutablePath: executable,
				Launcher:       opts.Launcher,
			})
		},
	},
}

// Resolve returns the concrete adapter for id using executable overrides from
// cfg (explicit Harness.Executable first, then a found InitialDiscovery.Path,
// otherwise the adapter's default binary name). Unknown IDs fail closed with
// ErrUnsupportedHarness; read-only requests on adapters without read-only
// sandbox enforcement fail closed with ErrReadOnlyUnsupported.
func (f Factory) Resolve(id configuration.HarnessID, cfg configuration.Config) (provider.Provider, error) {
	if !slices.Contains(configuration.Supported(), id) {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedHarness, id)
	}
	desc, ok := descriptors[id]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedHarness, id)
	}
	if f.Options.ReadOnly && !desc.supportsReadOnly {
		return nil, fmt.Errorf("%w: %s (supported: codex, claude, opencode, antigravity)", ErrReadOnlyUnsupported, id)
	}
	return desc.build(configuredExecutable(cfg, id), f.Options), nil
}

// BaselineCapabilities returns the adapter-owned CapabilitySnapshot for id
// without launching an external harness process, keeping one owner for harness
// capability declarations (including provider.CapabilityInputImage).
// PermissionMode narrows the requested mode to what the harness adapter supports.
func PermissionMode(id configuration.HarnessID, requested provider.PermissionMode) provider.PermissionMode {
	if requested == provider.PermissionAsk && !descriptors[id].asksPermission {
		return provider.PermissionDeny
	}
	return requested
}

func (f Factory) BaselineCapabilities(ctx context.Context, id configuration.HarnessID, cfg configuration.Config) (provider.CapabilitySnapshot, error) {
	prov, err := f.Resolve(id, cfg)
	if err != nil {
		return provider.CapabilitySnapshot{}, err
	}
	desc, err := prov.Inspect(ctx, provider.InspectRequest{ExecutablePath: configuredExecutable(cfg, id)})
	if err != nil {
		return provider.CapabilitySnapshot{}, err
	}
	return desc.Capabilities, nil
}

func codexReasoning(variant string) codex.ReasoningEffort {
	switch codex.ReasoningEffort(variant) {
	case codex.ReasoningMinimal,
		codex.ReasoningLow,
		codex.ReasoningMedium,
		codex.ReasoningHigh,
		codex.ReasoningXHigh,
		codex.ReasoningMax,
		codex.ReasoningUltra,
		codex.ReasoningPersistent:
		return codex.ReasoningEffort(variant)
	default:
		return ""
	}
}

func configuredExecutable(cfg configuration.Config, id configuration.HarnessID) string {
	h, ok := cfg.Harnesses[id]
	if !ok {
		return ""
	}
	if h.Executable != "" {
		return h.Executable
	}
	if h.InitialDiscovery != nil && h.InitialDiscovery.Kind == configuration.Found && h.InitialDiscovery.Path != "" {
		return h.InitialDiscovery.Path
	}
	return ""
}
