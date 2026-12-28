package rules

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

var (
	pluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	semverRe   = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
	envVarRe   = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{1,63}$`)

	validCapabilities = map[plugins.ProviderCapability]bool{
		plugins.CapabilityPM:      true,
		plugins.CapabilityGitHost: true,
	}
	validSlots = map[plugins.UISlot]bool{
		plugins.UISlotStoryViewer:   true,
		plugins.UISlotCommentThread: true,
		plugins.UISlotKanbanCard:    true,
		plugins.UISlotPRPanel:       true,
		plugins.UISlotSettingsBadge: true,
	}
)

// ValidateManifest enforces schema, 3-layer structure, and path/CSP safety rules
// on a parsed `plugin.json` manifest without mutating its input.
func ValidateManifest(m plugins.Manifest) error {
	schemaVer := m.SchemaVersion
	if schemaVer == 0 {
		schemaVer = plugins.CurrentManifestSchemaVersion
	}
	if schemaVer != plugins.CurrentManifestSchemaVersion {
		return fmt.Errorf("unsupported plugin schema_version %d (expected %d)", schemaVer, plugins.CurrentManifestSchemaVersion)
	}
	if !pluginIDRe.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q: must match %s", m.ID, pluginIDRe.String())
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("plugin name is required")
	}
	if !semverRe.MatchString(strings.TrimSpace(m.Version)) {
		return fmt.Errorf("invalid plugin version %q: must be semver (e.g. 1.0.0)", m.Version)
	}
	if m.Backend == nil && m.UI == nil && m.Editor == nil {
		return errors.New("plugin manifest must declare at least one layer (backend, ui, or editor)")
	}

	if m.Backend != nil {
		if err := validateBackendLayer(m.Backend); err != nil {
			return fmt.Errorf("backend layer: %w", err)
		}
	}
	if m.UI != nil {
		if err := validateUILayer(m.UI); err != nil {
			return fmt.Errorf("ui layer: %w", err)
		}
	}
	if m.Editor != nil {
		if err := validateEditorLayer(m.Editor); err != nil {
			return fmt.Errorf("editor layer: %w", err)
		}
	}
	return nil
}

func validateBackendLayer(b *plugins.BackendLayerSpec) error {
	switch b.Transport {
	case plugins.TransportStdioJSONRPC, plugins.TransportMCPStdio:
		cmd := strings.TrimSpace(b.Command)
		if cmd == "" {
			return errors.New("command is required for out-of-process transport")
		}
		if hasPathTraversal(cmd) {
			return fmt.Errorf("command %q must not contain path traversal segments", cmd)
		}
	case plugins.TransportBuiltin:
		// Built-in providers run in-process or via local descriptors.
	default:
		return fmt.Errorf("unsupported backend transport %q", b.Transport)
	}
	for _, capName := range b.Capabilities {
		if !validCapabilities[capName] {
			return fmt.Errorf("unsupported provider capability %q", capName)
		}
	}
	if b.CredentialEnvVar != "" && !envVarRe.MatchString(b.CredentialEnvVar) {
		return fmt.Errorf("invalid credential_env_var %q", b.CredentialEnvVar)
	}
	for _, key := range b.EnvPassthrough {
		if !envVarRe.MatchString(key) {
			return fmt.Errorf("invalid env_passthrough key %q", key)
		}
		upper := strings.ToUpper(key)
		if strings.Contains(upper, "SECRET") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "KEY") {
			return fmt.Errorf("env_passthrough must not forward sensitive host variable %q (use OS Keychain credential_provider instead)", key)
		}
	}
	if b.MaxRestarts < 0 || b.MaxRestarts > 20 {
		return fmt.Errorf("max_restarts %d out of bounds (0..20)", b.MaxRestarts)
	}
	return nil
}

func validateUILayer(u *plugins.UILayerSpec) error {
	for _, slot := range u.Slots {
		if !validSlots[slot] {
			return fmt.Errorf("unsupported ui slot %q", slot)
		}
	}
	seen := make(map[string]bool, len(u.SandboxedPanels))
	for _, panel := range u.SandboxedPanels {
		if !pluginIDRe.MatchString(panel.ID) {
			return fmt.Errorf("invalid sandboxed panel id %q", panel.ID)
		}
		if seen[panel.ID] {
			return fmt.Errorf("duplicate sandboxed panel id %q", panel.ID)
		}
		seen[panel.ID] = true
		if strings.TrimSpace(panel.Title) == "" {
			return fmt.Errorf("sandboxed panel %q requires title", panel.ID)
		}
		entry := strings.TrimSpace(panel.Entry)
		if entry == "" || hasPathTraversal(entry) || filepath.IsAbs(entry) {
			return fmt.Errorf("sandboxed panel %q has unsafe entry %q", panel.ID, panel.Entry)
		}
		if strings.Contains(strings.ToLower(panel.CSP), "unsafe-eval") {
			return fmt.Errorf("sandboxed panel %q CSP must not allow unsafe-eval", panel.ID)
		}
	}
	return nil
}

func validateEditorLayer(e *plugins.EditorLayerSpec) error {
	for _, prof := range e.LSPProfiles {
		if strings.TrimSpace(prof.LanguageID) == "" {
			return errors.New("lsp profile requires language_id")
		}
		if strings.TrimSpace(prof.Command) == "" || hasPathTraversal(prof.Command) {
			return fmt.Errorf("lsp profile %q has invalid command %q", prof.LanguageID, prof.Command)
		}
	}
	return nil
}

func hasPathTraversal(p string) bool {
	cleaned := strings.ReplaceAll(p, `\`, `/`)
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// MergeDecisionKind classifies the pure human-only merge authorization rule outcome.
type MergeDecisionKind string

const (
	MergeAllowed MergeDecisionKind = "allowed"
	MergeDenied  MergeDecisionKind = "denied"
)

// MergeDecision is the typed policy outcome for PR/MR merge authorization.
type MergeDecision struct {
	Kind   MergeDecisionKind
	Reason string
	Err    error
}

// EvaluateMergeAuthorization enforces Spec 020's hard invariant as a pure
// typed Kind/Reason decision: neither bots nor automations may ever merge a PR/MR.
func EvaluateMergeAuthorization(req plugins.MergePullRequestRequest) MergeDecision {
	if req.Actor != plugins.ActorHuman {
		return MergeDecision{
			Kind:   MergeDenied,
			Reason: fmt.Sprintf("actor %q is not human", req.Actor),
			Err:    fmt.Errorf("%w: actor=%q", plugins.ErrHumanMergeRequired, req.Actor),
		}
	}
	if strings.TrimSpace(req.Repo) == "" || req.Number <= 0 {
		err := errors.New("merge request requires valid repo and pull request number")
		return MergeDecision{Kind: MergeDenied, Reason: err.Error(), Err: err}
	}
	switch strings.ToLower(strings.TrimSpace(req.Method)) {
	case "", "merge", "squash", "rebase":
		return MergeDecision{Kind: MergeAllowed, Reason: "explicit human merge authorized"}
	default:
		err := fmt.Errorf("unsupported merge method %q", req.Method)
		return MergeDecision{Kind: MergeDenied, Reason: err.Error(), Err: err}
	}
}

// DecideMergeAuthorization maps EvaluateMergeAuthorization to an error for
// procedure-boundary callers.
func DecideMergeAuthorization(req plugins.MergePullRequestRequest) error {
	dec := EvaluateMergeAuthorization(req)
	if dec.Kind != MergeAllowed {
		return dec.Err
	}
	return nil
}

// SummarizeLayers returns which of the 3 plugin layers are active in manifest m.
func SummarizeLayers(m plugins.Manifest) plugins.LayerSummary {
	return plugins.LayerSummary{
		Backend: m.Backend != nil,
		UI:      m.UI != nil && (len(m.UI.Slots) > 0 || len(m.UI.SandboxedPanels) > 0),
		Editor:  m.Editor != nil && (len(m.Editor.LSPProfiles) > 0 || len(m.Editor.CodeMirrorExtensions) > 0),
	}
}
