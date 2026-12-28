// Package rules owns pure, deterministic policy rules for Conduit's shared
// per-worktree PTY terminal tabs. It performs no I/O and acquires no locks.
package rules

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	DefaultCols = 120
	DefaultRows = 32
	MinCols     = 20
	MaxCols     = 400
	MinRows     = 5
	MaxRows     = 150

	MaxTabsPerWorktree = 12
	MaxTabsTotal       = 64
	MaxInputBytes      = 64 * 1024
)

// DimensionsDecision is the pure result of normalizing terminal cols/rows.
type DimensionsDecision struct {
	Cols int
	Rows int
}

// DecideDimensions clamps requested cols/rows to safe PTY bounds, applying
// defaults when zero or negative.
func DecideDimensions(cols, rows int) DimensionsDecision {
	if cols <= 0 {
		cols = DefaultCols
	}
	if rows <= 0 {
		rows = DefaultRows
	}
	if cols < MinCols {
		cols = MinCols
	}
	if cols > MaxCols {
		cols = MaxCols
	}
	if rows < MinRows {
		rows = MinRows
	}
	if rows > MaxRows {
		rows = MaxRows
	}
	return DimensionsDecision{Cols: cols, Rows: rows}
}

// CreateTabFacts holds pre-evaluated inputs for DecideCreateTab.
type CreateTabFacts struct {
	ActiveInWorktree int
	ActiveTotal      int
	RequestedCwd     string
	AllowedRoot      string
}

// CreateTabDecisionKind classifies whether a new terminal tab may be opened.
type CreateTabDecisionKind string

const (
	CreateTabAllowed     CreateTabDecisionKind = "allowed"
	CreateTabLimitHit    CreateTabDecisionKind = "limit_reached"
	CreateTabInvalidPath CreateTabDecisionKind = "invalid_path"
)

// CreateTabDecision is the pure decision returned by DecideCreateTab.
type CreateTabDecision struct {
	Kind        CreateTabDecisionKind
	ResolvedCwd string
	Reason      string
}

// DecideCreateTab enforces per-worktree/global tab bounds and ensures the
// working directory stays strictly within AllowedRoot.
func DecideCreateTab(f CreateTabFacts) CreateTabDecision {
	if f.ActiveInWorktree >= MaxTabsPerWorktree {
		return CreateTabDecision{
			Kind:   CreateTabLimitHit,
			Reason: fmt.Sprintf("worktree already has %d active terminal tabs (limit %d)", f.ActiveInWorktree, MaxTabsPerWorktree),
		}
	}
	if f.ActiveTotal >= MaxTabsTotal {
		return CreateTabDecision{
			Kind:   CreateTabLimitHit,
			Reason: fmt.Sprintf("daemon already has %d active terminal tabs (limit %d)", f.ActiveTotal, MaxTabsTotal),
		}
	}
	root := filepath.Clean(strings.TrimSpace(f.AllowedRoot))
	if root == "" || root == "." || !filepath.IsAbs(root) {
		return CreateTabDecision{
			Kind:   CreateTabInvalidPath,
			Reason: "worktree root must be an absolute path",
		}
	}
	target := strings.TrimSpace(f.RequestedCwd)
	if target == "" {
		target = root
	} else if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	target = filepath.Clean(target)

	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return CreateTabDecision{
			Kind:   CreateTabInvalidPath,
			Reason: fmt.Sprintf("requested cwd %q escapes worktree root %q", target, root),
		}
	}
	return CreateTabDecision{
		Kind:        CreateTabAllowed,
		ResolvedCwd: target,
	}
}

// BotAccessFacts holds the scope and sharing state for DecideBotAccess.
type BotAccessFacts struct {
	SharedWithBots     bool
	TerminalProjectID  string
	TerminalWorktreeID string
	LeaseProjectID     string
	LeaseWorktreeID    string
}

// BotAccessDecisionKind classifies whether a bot lease may access a terminal tab.
type BotAccessDecisionKind string

const (
	BotAccessAllowed      BotAccessDecisionKind = "allowed"
	BotAccessCrossProject BotAccessDecisionKind = "cross_project"
	BotAccessDenied       BotAccessDecisionKind = "denied"
)

// BotAccessDecision is the pure result of DecideBotAccess.
type BotAccessDecision struct {
	Kind   BotAccessDecisionKind
	Reason string
}

// DecideBotAccess enforces strict project/worktree fencing and the per-tab
// SharedWithBots toggle before a bot may read or execute in a terminal.
func DecideBotAccess(f BotAccessFacts) BotAccessDecision {
	if strings.TrimSpace(f.LeaseProjectID) == "" || strings.TrimSpace(f.TerminalProjectID) == "" || f.LeaseProjectID != f.TerminalProjectID {
		return BotAccessDecision{
			Kind:   BotAccessCrossProject,
			Reason: "terminal belongs to a different project than the bot lease",
		}
	}
	if !f.SharedWithBots {
		return BotAccessDecision{
			Kind:   BotAccessDenied,
			Reason: "terminal tab is not shared with bots",
		}
	}
	if f.LeaseWorktreeID != "" && f.TerminalWorktreeID != "" && f.LeaseWorktreeID != f.TerminalWorktreeID {
		return BotAccessDecision{
			Kind:   BotAccessDenied,
			Reason: "terminal belongs to a different worktree than the bot lease",
		}
	}
	return BotAccessDecision{Kind: BotAccessAllowed}
}

// DecideTabName cleans a user/bot requested tab name or produces a unique
// default name ("shell", "shell-2", ...) among existing names in the worktree.
func DecideTabName(requested string, existing []string) string {
	clean := strings.TrimSpace(requested)
	if len(clean) > 48 {
		clean = strings.TrimSpace(clean[:48])
	}
	if clean != "" {
		return clean
	}
	used := make(map[string]bool, len(existing))
	for _, n := range existing {
		used[strings.ToLower(strings.TrimSpace(n))] = true
	}
	if !used["shell"] {
		return "shell"
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("shell-%d", i)
		if !used[cand] {
			return cand
		}
	}
	return "shell"
}
