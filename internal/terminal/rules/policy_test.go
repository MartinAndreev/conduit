package rules

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestDecideDimensions(t *testing.T) {
	d := DecideDimensions(0, 0)
	if d.Cols != DefaultCols || d.Rows != DefaultRows {
		t.Fatalf("expected defaults %dx%d, got %+v", DefaultCols, DefaultRows, d)
	}
	clampedLow := DecideDimensions(3, 1)
	if clampedLow.Cols != MinCols || clampedLow.Rows != MinRows {
		t.Fatalf("expected min bounds, got %+v", clampedLow)
	}
	clampedHigh := DecideDimensions(999, 999)
	if clampedHigh.Cols != MaxCols || clampedHigh.Rows != MaxRows {
		t.Fatalf("expected max bounds, got %+v", clampedHigh)
	}
}

func TestDecideCreateTab(t *testing.T) {
	ok := DecideCreateTab(CreateTabFacts{
		ActiveInWorktree: 1,
		ActiveTotal:      3,
		RequestedCwd:     "internal/app",
		AllowedRoot:      testtemp.Abs("/repo/worktree-1"),
	})
	if ok.Kind != CreateTabAllowed || ok.ResolvedCwd != testtemp.Abs("/repo/worktree-1/internal/app") {
		t.Fatalf("expected allowed subdir, got %+v", ok)
	}

	escape := DecideCreateTab(CreateTabFacts{
		AllowedRoot:  testtemp.Abs("/repo/worktree-1"),
		RequestedCwd: "../../etc",
	})
	if escape.Kind != CreateTabInvalidPath {
		t.Fatalf("expected escape rejection, got %+v", escape)
	}

	capHit := DecideCreateTab(CreateTabFacts{
		ActiveInWorktree: MaxTabsPerWorktree,
		AllowedRoot:      testtemp.Abs("/repo/worktree-1"),
	})
	if capHit.Kind != CreateTabLimitHit {
		t.Fatalf("expected limit hit, got %+v", capHit)
	}
}

func TestDecideBotAccess(t *testing.T) {
	cross := DecideBotAccess(BotAccessFacts{
		SharedWithBots:    true,
		TerminalProjectID: "proj-a",
		LeaseProjectID:    "proj-b",
	})
	if cross.Kind != BotAccessCrossProject {
		t.Fatalf("expected cross project denial, got %+v", cross)
	}

	unshared := DecideBotAccess(BotAccessFacts{
		SharedWithBots:    false,
		TerminalProjectID: "proj-a",
		LeaseProjectID:    "proj-a",
	})
	if unshared.Kind != BotAccessDenied {
		t.Fatalf("expected unshared denial, got %+v", unshared)
	}

	wrongWT := DecideBotAccess(BotAccessFacts{
		SharedWithBots:     true,
		TerminalProjectID:  "proj-a",
		TerminalWorktreeID: "wt-1",
		LeaseProjectID:     "proj-a",
		LeaseWorktreeID:    "wt-2",
	})
	if wrongWT.Kind != BotAccessDenied {
		t.Fatalf("expected worktree fence denial, got %+v", wrongWT)
	}

	allowed := DecideBotAccess(BotAccessFacts{
		SharedWithBots:     true,
		TerminalProjectID:  "proj-a",
		TerminalWorktreeID: "wt-1",
		LeaseProjectID:     "proj-a",
		LeaseWorktreeID:    "wt-1",
	})
	if allowed.Kind != BotAccessAllowed {
		t.Fatalf("expected allowed, got %+v", allowed)
	}
}

func TestDecideTabName(t *testing.T) {
	if got := DecideTabName("  dev-server  ", nil); got != "dev-server" {
		t.Fatalf("expected trimmed name, got %q", got)
	}
	if got := DecideTabName("", []string{"shell", "shell-2"}); got != "shell-3" {
		t.Fatalf("expected shell-3, got %q", got)
	}
}
