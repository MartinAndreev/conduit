package rules

import (
	"fmt"
	"slices"
	"strings"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

// SlashDecisionKind classifies the outcome of DecideSlashCommand.
type SlashDecisionKind string

const (
	// SlashNone indicates the message does not begin with a `/` command.
	SlashNone SlashDecisionKind = "none"
	// SlashExecuteBuiltin indicates a built-in Conduit chat command.
	SlashExecuteBuiltin SlashDecisionKind = "execute_builtin"
	// SlashActivateSkill indicates a SKILL.md skill should be injected for this turn.
	SlashActivateSkill SlashDecisionKind = "activate_skill"
	// SlashInvokeMCPShortcut indicates an MCP tool shortcut (/schedule, /browser, /pr-review).
	SlashInvokeMCPShortcut SlashDecisionKind = "invoke_mcp_shortcut"
	// SlashInvalidMode indicates the command is not permitted in the current conversation mode.
	SlashInvalidMode SlashDecisionKind = "invalid_mode"
	// SlashUnknown indicates a leading `/` command that matched no built-in, skill, or MCP shortcut.
	SlashUnknown SlashDecisionKind = "unknown"
)

// SlashSkillFact describes one available SKILL.md skill for palette/resolution.
type SlashSkillFact struct {
	SkillID      botsrules.SkillID
	SlashCommand string
	Name         string
	Description  string
}

// SlashCommandItem is one autocomplete entry rendered by the `/` palette.
type SlashCommandItem struct {
	Command        string               `json:"command"`
	Category       SlashCommandCategory `json:"category"`
	Name           string               `json:"name"`
	Description    string               `json:"description"`
	SkillID        botsrules.SkillID    `json:"skill_id,omitempty"`
	MCPToolHint    string               `json:"mcp_tool_hint,omitempty"`
	Available      bool                 `json:"available"`
	ProjectOnly    bool                 `json:"project_only,omitempty"`
	UnavailableMsg string               `json:"unavailable_reason,omitempty"`
}

// SlashCommandFacts supplies all inputs for DecideSlashCommand.
type SlashCommandFacts struct {
	Mode              ConversationMode
	Input             string
	Skills            []SlashSkillFact
	AvailableMCPTools map[string]bool
}

// SlashCommandDecision is the deterministic result of DecideSlashCommand.
type SlashCommandDecision struct {
	Kind        SlashDecisionKind `json:"kind"`
	Reason      string            `json:"reason"`
	Command     string            `json:"command,omitempty"`
	Args        string            `json:"args,omitempty"`
	Item        SlashCommandItem  `json:"item,omitempty"`
	Suggestions []string          `json:"suggestions,omitempty"`
}

// BuiltinSlashCatalog returns the canonical built-in and MCP shortcut commands
// defined by spec 016. Skills from SKILL.md are merged dynamically via BuildSlashPalette.
func BuiltinSlashCatalog(availableMCP map[string]bool) []SlashCommandItem {
	has := func(prefix string) bool {
		if availableMCP == nil {
			return false
		}
		return availableMCP[prefix]
	}
	return []SlashCommandItem{
		{
			Command:     "/compact",
			Category:    SlashCategoryBuiltin,
			Name:        "Compact Context",
			Description: "Create a durable summary checkpoint of older messages while keeping full history in storage.",
			Available:   true,
		},
		{
			Command:     "/pause",
			Category:    SlashCategoryBuiltin,
			Name:        "Pause Thread",
			Description: "Pause bot-to-bot hops and auto-triggers in the current thread.",
			Available:   true,
			ProjectOnly: true,
		},
		{
			Command:     "/resume",
			Category:    SlashCategoryBuiltin,
			Name:        "Resume Thread",
			Description: "Resume a paused thread and reset the consecutive bot hop counter.",
			Available:   true,
			ProjectOnly: true,
		},
		{
			Command:     "/stop",
			Category:    SlashCategoryBuiltin,
			Name:        "Stop Active Bots",
			Description: "Immediately cancel running bot turns and pause the current conversation.",
			Available:   true,
		},
		{
			Command:     "/audit-memory",
			Category:    SlashCategoryBuiltin,
			Name:        "Audit Project Memory",
			Description: "Run a read-only audit of active project memory records.",
			Available:   true,
			ProjectOnly: true,
		},
		{
			Command:     "/extract-memory",
			Category:    SlashCategoryBuiltin,
			Name:        "Extract Thread Memories",
			Description: "Distill durable decisions, conventions, constraints, facts, and gotchas from this thread into Project Memory proposals.",
			Available:   true,
			ProjectOnly: true,
		},
		{
			Command:        "/schedule",
			Category:       SlashCategoryMCP,
			Name:           "Schedule Task",
			Description:    "Create or inspect Conduit scheduled tasks via MCP.",
			MCPToolHint:    "conduit_schedule_*",
			Available:      has("conduit_schedule_"),
			UnavailableMsg: "Scheduled task MCP tools are not enabled in this daemon build yet (CON-19).",
		},
		{
			Command:        "/browser",
			Category:       SlashCategoryMCP,
			Name:           "Embedded Browser",
			Description:    "Open or inspect a page with the embedded Conduit browser MCP tools.",
			MCPToolHint:    "conduit_browser_*",
			Available:      has("conduit_browser_"),
			UnavailableMsg: "Embedded browser MCP tools are not enabled in this daemon build yet (CON-11/CON-12).",
		},
		{
			Command:        "/pr-review",
			Category:       SlashCategoryMCP,
			Name:           "Pull Request Review",
			Description:    "Inspect or comment on a pull request via Conduit PR MCP tools.",
			MCPToolHint:    "conduit_pr_*",
			Available:      has("conduit_pr_"),
			ProjectOnly:    true,
			UnavailableMsg: "Pull request MCP tools are not enabled in this daemon build yet (CON-15/CON-17).",
		},
	}
}

// BuildSlashPalette produces the sorted, deduplicated `/` autocomplete catalog
// merging built-ins, active SKILL.md skills, and MCP tool shortcuts.
// If prefix is non-empty, items are filtered by case-insensitive prefix match.
func BuildSlashPalette(mode ConversationMode, skills []SlashSkillFact, availableMCP map[string]bool, prefix string) []SlashCommandItem {
	byCmd := make(map[string]SlashCommandItem)
	for _, item := range BuiltinSlashCatalog(availableMCP) {
		byCmd[item.Command] = item
	}
	for _, sk := range skills {
		rawCmd := strings.TrimSpace(sk.SlashCommand)
		if rawCmd == "" && sk.SkillID != "" {
			rawCmd = "/" + string(sk.SkillID)
		}
		cmd, ok := NormalizeSlashCommand(rawCmd)
		if !ok {
			continue
		}
		// Never allow a skill to hijack core built-in control commands.
		if existing, exists := byCmd[cmd]; exists && existing.Category == SlashCategoryBuiltin {
			continue
		}
		name := strings.TrimSpace(sk.Name)
		if name == "" {
			name = string(sk.SkillID)
		}
		byCmd[cmd] = SlashCommandItem{
			Command:     cmd,
			Category:    SlashCategorySkill,
			Name:        name,
			Description: strings.TrimSpace(sk.Description),
			SkillID:     sk.SkillID,
			Available:   true,
		}
	}

	normPrefix := strings.ToLower(strings.TrimSpace(prefix))
	if normPrefix != "" && !strings.HasPrefix(normPrefix, "/") {
		normPrefix = "/" + normPrefix
	}

	out := make([]SlashCommandItem, 0, len(byCmd))
	for _, item := range byCmd {
		if mode == ModeGlobalHome && item.ProjectOnly {
			continue
		}
		if normPrefix != "" && !strings.HasPrefix(item.Command, normPrefix) {
			continue
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b SlashCommandItem) int {
		return strings.Compare(a.Command, b.Command)
	})
	return out
}

// DecideSlashCommand parses a leading `/command [args]` from user input and
// resolves it deterministically against built-ins, SKILL.md skills, and MCP shortcuts.
func DecideSlashCommand(f SlashCommandFacts) SlashCommandDecision {
	trimmed := strings.TrimSpace(f.Input)
	if !strings.HasPrefix(trimmed, "/") {
		return SlashCommandDecision{
			Kind:   SlashNone,
			Reason: "input does not start with '/'",
		}
	}

	// Split first whitespace-delimited token from trailing arguments.
	var rawCmd, args string
	if idx := strings.IndexAny(trimmed, " \t\r\n"); idx >= 0 {
		rawCmd = trimmed[:idx]
		args = strings.TrimSpace(trimmed[idx+1:])
	} else {
		rawCmd = trimmed
	}

	cmd, ok := NormalizeSlashCommand(rawCmd)
	if !ok {
		return SlashCommandDecision{
			Kind:    SlashUnknown,
			Reason:  fmt.Sprintf("invalid slash command syntax %q", rawCmd),
			Command: rawCmd,
		}
	}

	// Build full palette (ignoring mode filter first so we can distinguish
	// SlashInvalidMode from SlashUnknown cleanly).
	fullPalette := BuildSlashPalette(ModeGroup, f.Skills, f.AvailableMCPTools, "")
	for _, item := range fullPalette {
		if item.Command != cmd {
			continue
		}
		if f.Mode == ModeGlobalHome && item.ProjectOnly {
			return SlashCommandDecision{
				Kind:    SlashInvalidMode,
				Reason:  fmt.Sprintf("command %s requires a project thread and is unavailable in global_home chat", cmd),
				Command: cmd,
				Args:    args,
				Item:    item,
			}
		}
		switch item.Category {
		case SlashCategoryBuiltin:
			return SlashCommandDecision{
				Kind:    SlashExecuteBuiltin,
				Reason:  fmt.Sprintf("resolved built-in command %s", cmd),
				Command: cmd,
				Args:    args,
				Item:    item,
			}
		case SlashCategorySkill:
			return SlashCommandDecision{
				Kind:    SlashActivateSkill,
				Reason:  fmt.Sprintf("resolved skill %q via %s", item.SkillID, cmd),
				Command: cmd,
				Args:    args,
				Item:    item,
			}
		case SlashCategoryMCP:
			return SlashCommandDecision{
				Kind:    SlashInvokeMCPShortcut,
				Reason:  fmt.Sprintf("resolved MCP tool shortcut %s (%s)", cmd, item.MCPToolHint),
				Command: cmd,
				Args:    args,
				Item:    item,
			}
		}
	}

	// Collect prefix suggestions for helpful user feedback.
	var suggestions []string
	modePalette := BuildSlashPalette(f.Mode, f.Skills, f.AvailableMCPTools, "")
	for _, item := range modePalette {
		if strings.HasPrefix(item.Command, cmd) || strings.Contains(item.Command, strings.TrimPrefix(cmd, "/")) {
			suggestions = append(suggestions, item.Command)
		}
	}
	return SlashCommandDecision{
		Kind:        SlashUnknown,
		Reason:      fmt.Sprintf("unknown slash command %s", cmd),
		Command:     cmd,
		Args:        args,
		Suggestions: suggestions,
	}
}
