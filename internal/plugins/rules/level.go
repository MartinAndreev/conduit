package rules

import (
	"fmt"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

type LevelKind string

const (
	LevelEnough LevelKind = "enough"
	LevelTooLow LevelKind = "too_low"
)

type LevelDecision struct {
	Kind     LevelKind
	Required plugins.ExecutionLevel
	Reason   string
}

// DecideLevel checks the level that a manifest declares against what it needs.
func DecideLevel(m plugins.Manifest) LevelDecision {
	required, reason := requiredLevel(m)
	if m.Execution.Rank() < required.Rank() {
		return LevelDecision{Kind: LevelTooLow, Required: required, Reason: fmt.Sprintf("%s needs execution %q, the manifest declares %q", reason, required, m.Execution)}
	}
	return LevelDecision{Kind: LevelEnough, Required: required, Reason: reason}
}

func requiredLevel(m plugins.Manifest) (plugins.ExecutionLevel, string) {
	level, reason := plugins.LevelData, "content without code"
	raise := func(to plugins.ExecutionLevel, why string) {
		if to.Rank() > level.Rank() {
			level, reason = to, why
		}
	}
	for _, server := range m.Contributes.LanguageServers {
		raise(commandLevel(server.Command), fmt.Sprintf("the language server %q", server.Command))
	}
	if len(m.Contributes.Panels) > 0 {
		raise(plugins.LevelSandboxedUI, "a panel")
	}
	if len(m.Contributes.Renderers) > 0 {
		raise(plugins.LevelSandboxedUI, "a renderer")
	}
	if m.Backend != nil {
		switch m.Backend.Transport {
		case plugins.TransportMCPStdio:
			raise(commandLevel(m.Backend.Command), fmt.Sprintf("the MCP server %q", m.Backend.Command))
		default:
			raise(plugins.LevelTrustedProcess, "a backend process")
		}
	}
	return level, reason
}

func commandLevel(command string) plugins.ExecutionLevel {
	if ClassifyCommand(command).Kind == CommandOnPath {
		return plugins.LevelDeclarative
	}
	return plugins.LevelTrustedProcess
}
