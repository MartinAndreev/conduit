package rules_test

import (
	"strings"
	"testing"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
)

func TestNormalizeSlugAndBranchName(t *testing.T) {
	if got := rules.NormalizeSlug("  CON-8: Hybrid Worktrees & Merge!  "); got != "con-8-hybrid-worktrees-merge" {
		t.Fatalf("NormalizeSlug = %q", got)
	}
	if got := rules.NormalizeSlug("   ---   "); got != "" {
		t.Fatalf("NormalizeSlug(empty) = %q", got)
	}
	long := strings.Repeat("a", 200)
	if got := rules.NormalizeSlug(long); len(got) != rules.MaxSlugBytes {
		t.Fatalf("NormalizeSlug(long) len = %d, want %d", len(got), rules.MaxSlugBytes)
	}
	if got := rules.BuildBranchName("Fix Auth Bug", ""); got != "conduit/fix-auth-bug" {
		t.Fatalf("BuildBranchName(integration) = %q", got)
	}
	if got := rules.BuildBranchName("Fix Auth Bug", "@coder-2"); got != "conduit-child/fix-auth-bug/coder-2" {
		t.Fatalf("BuildBranchName(child) = %q", got)
	}
	if got := rules.BuildBranchName("", "child"); got != "" {
		t.Fatalf("BuildBranchName(empty thread) = %q", got)
	}
}

func TestDecideWorktreeAllocation(t *testing.T) {
	base := rules.WorktreeAllocationFacts{
		ThreadKind:              rules.ThreadKindTask,
		ThreadStatus:            rules.ThreadStatusActive,
		BotID:                   "coder",
		BotRole:                 mcprules.RoleCoder,
		WorkspaceWritable:       true,
		IntegrationWorktreeID:   "wt_int",
		IntegrationAvailability: projectstate.WorktreeAvailable,
	}

	cases := []struct {
		name     string
		mutate   func(*rules.WorktreeAllocationFacts)
		wantKind rules.WorktreeAllocationKind
		wantID   string
	}{
		{
			name:     "single writer uses integration worktree",
			mutate:   func(f *rules.WorktreeAllocationFacts) {},
			wantKind: rules.AllocationIntegrationWriter,
			wantID:   "wt_int",
		},
		{
			name: "sequential writer (same bot) stays in integration worktree",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ActiveIntegrationWriterBotID = "coder"
			},
			wantKind: rules.AllocationIntegrationWriter,
			wantID:   "wt_int",
		},
		{
			name: "parallel second writer allocates child worktree",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "tester"
				f.BotRole = mcprules.RoleTester
				f.ActiveIntegrationWriterBotID = "coder"
			},
			wantKind: rules.AllocationCreateChildWriter,
			wantID:   "wt_int",
		},
		{
			name: "concurrent wave of 2 writers isolates into child worktrees",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ParallelWriterCount = 2
			},
			wantKind: rules.AllocationCreateChildWriter,
			wantID:   "wt_int",
		},
		{
			name: "parallel writer reuses existing available child worktree",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "tester"
				f.ActiveIntegrationWriterBotID = "coder"
				f.ExistingChildWorktreeID = "wt_child_tester"
				f.ExistingChildAvailability = projectstate.WorktreeAvailable
			},
			wantKind: rules.AllocationReuseChildWriter,
			wantID:   "wt_child_tester",
		},
		{
			name: "single writer reuses existing child when child has uncommitted or unmerged work",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ExistingChildWorktreeID = "wt_child_coder"
				f.ExistingChildAvailability = projectstate.WorktreeAvailable
				f.ExistingChildHasWork = true
			},
			wantKind: rules.AllocationReuseChildWriter,
			wantID:   "wt_child_coder",
		},
		{
			name: "single writer returns to integration when existing child is clean and merged",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ExistingChildWorktreeID = "wt_child_coder"
				f.ExistingChildAvailability = projectstate.WorktreeAvailable
				f.ExistingChildHasWork = false
			},
			wantKind: rules.AllocationIntegrationWriter,
			wantID:   "wt_int",
		},
		{
			name: "parallel writer creates new child when existing child is missing",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "tester"
				f.ActiveIntegrationWriterBotID = "coder"
				f.ExistingChildWorktreeID = "wt_child_old"
				f.ExistingChildAvailability = projectstate.WorktreeMissing
			},
			wantKind: rules.AllocationCreateChildWriter,
			wantID:   "wt_int",
		},
		{
			name: "conflicted child blocks single turn instead of falling back to integration",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ExistingChildWorktreeID = "wt_child_conflict"
				f.ExistingChildAvailability = projectstate.WorktreeConflict
			},
			wantKind: rules.AllocationBlocked,
			wantID:   "wt_child_conflict",
		},
		{
			name: "conflicted child blocks parallel wave instead of spawning a second orphaned child",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ParallelWriterCount = 2
				f.ExistingChildWorktreeID = "wt_child_conflict"
				f.ExistingChildAvailability = projectstate.WorktreeConflict
			},
			wantKind: rules.AllocationBlocked,
			wantID:   "wt_child_conflict",
		},
		{
			name: "dirty integration routes free wave writer sequentially into integration instead of branching child",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ParallelWriterCount = 2
				f.IntegrationDirty = true
			},
			wantKind: rules.AllocationIntegrationWriter,
			wantID:   "wt_int",
		},
		{
			name: "dirty integration blocks second concurrent writer while first edits integration",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "tester"
				f.ActiveIntegrationWriterBotID = "coder"
				f.IntegrationDirty = true
			},
			wantKind: rules.AllocationBlocked,
			wantID:   "wt_int",
		},
		{
			name: "reviewer reads integration worktree directly even when writer is active",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "reviewer"
				f.BotRole = mcprules.RoleReviewer
				f.WorkspaceWritable = false
				f.ActiveIntegrationWriterBotID = "coder"
			},
			wantKind: rules.AllocationIntegrationReadOnly,
			wantID:   "wt_int",
		},
		{
			name: "architect role forced read-only even if WorkspaceWritable flag passed true",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.BotID = "architect"
				f.BotRole = mcprules.RoleArchitect
				f.WorkspaceWritable = true
			},
			wantKind: rules.AllocationIntegrationReadOnly,
			wantID:   "wt_int",
		},
		{
			name: "free thread without integration worktree runs read-only in repo root",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ThreadKind = rules.ThreadKindFree
				f.BotID = "architect"
				f.BotRole = mcprules.RoleArchitect
				f.WorkspaceWritable = false
				f.IntegrationWorktreeID = ""
			},
			wantKind: rules.AllocationReadOnlyRepoRoot,
		},
		{
			name: "writer on free thread without integration worktree triggers provisioning",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ThreadKind = rules.ThreadKindFree
				f.IntegrationWorktreeID = ""
			},
			wantKind: rules.AllocationProvisionIntegrationThenWrite,
		},
		{
			name: "archived thread blocks allocation",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.ThreadStatus = rules.ThreadStatusArchived
			},
			wantKind: rules.AllocationBlocked,
		},
		{
			name: "missing integration worktree blocks allocation",
			mutate: func(f *rules.WorktreeAllocationFacts) {
				f.IntegrationAvailability = projectstate.WorktreeMissing
			},
			wantKind: rules.AllocationBlocked,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := base
			tc.mutate(&f)
			got := rules.DecideWorktreeAllocation(f)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %s (%s), want %s", got.Kind, got.Reason, tc.wantKind)
			}
			if got.TargetWorktreeID != tc.wantID {
				t.Fatalf("TargetWorktreeID = %q, want %q", got.TargetWorktreeID, tc.wantID)
			}
		})
	}
}

func TestDecideWorktreeFencing(t *testing.T) {
	valid := rules.WorktreeFencingFacts{
		ExpectedProjectID:        "proj_1",
		ActualProjectID:          "proj_1",
		ExpectedThreadID:         "thr_1",
		ActualThreadID:           "thr_1",
		ExpectedWorktreeID:       "wt_1",
		ActualWorktreeID:         "wt_1",
		ExpectedCanonicalPath:    "/private/var/folders/x/wt_1",
		ResolvedCanonicalPath:    "/private/var/folders/x/wt_1",
		GitToplevelCanonicalPath: "/private/var/folders/x/wt_1",
		ExpectedBranch:           "conduit/task-1",
		ActualBranch:             "conduit/task-1",
		DirectoryExists:          true,
		IsValidGitWorktree:       true,
		Availability:             projectstate.WorktreeAvailable,
	}

	if dec := rules.DecideWorktreeFencing(valid); dec.Kind != rules.FenceAllowed {
		t.Fatalf("valid fencing = %+v", dec)
	}

	mismatch := valid
	mismatch.ResolvedCanonicalPath = "/var/folders/x/wt_1"
	if dec := rules.DecideWorktreeFencing(mismatch); dec.Kind != rules.FencePathMismatch {
		t.Fatalf("symlink path mismatch = %+v, want path_mismatch", dec)
	}

	branchBad := valid
	branchBad.ActualBranch = "main"
	if dec := rules.DecideWorktreeFencing(branchBad); dec.Kind != rules.FenceBranchMismatch {
		t.Fatalf("branch mismatch = %+v, want branch_mismatch", dec)
	}

	missing := valid
	missing.DirectoryExists = false
	if dec := rules.DecideWorktreeFencing(missing); dec.Kind != rules.FenceMissing {
		t.Fatalf("missing = %+v, want missing", dec)
	}

	notGit := valid
	notGit.IsValidGitWorktree = false
	if dec := rules.DecideWorktreeFencing(notGit); dec.Kind != rules.FenceNotGitWorktree {
		t.Fatalf("not git = %+v, want not_git_worktree", dec)
	}

	wrongThread := valid
	wrongThread.ActualThreadID = "thr_other"
	if dec := rules.DecideWorktreeFencing(wrongThread); dec.Kind != rules.FenceScopeMismatch {
		t.Fatalf("wrong thread = %+v, want scope_mismatch", dec)
	}

	conflict := valid
	conflict.Availability = projectstate.WorktreeConflict
	if dec := rules.DecideWorktreeFencing(conflict); dec.Kind != rules.FenceUnavailable {
		t.Fatalf("conflict = %+v, want unavailable", dec)
	}
}

func TestDecideChildMergeBackAndCleanup(t *testing.T) {
	base := rules.ChildMergeBackFacts{
		ChildWorktreeID:    "wt_child",
		ParentWorktreeID:   "wt_int",
		ChildRole:          projectstate.WorktreeChild,
		ParentRole:         projectstate.WorktreeIntegration,
		ChildAvailability:  projectstate.WorktreeAvailable,
		ParentAvailability: projectstate.WorktreeAvailable,
		ChildBranch:        "conduit/t1/coder-a",
		ParentBranch:       "conduit/t1",
		CommitsAhead:       2,
	}

	if dec := rules.DecideChildMergeBack(base); dec.Kind != rules.MergeBackProceed {
		t.Fatalf("valid merge-back = %+v", dec)
	}

	upToDate := base
	upToDate.CommitsAhead = 0
	if dec := rules.DecideChildMergeBack(upToDate); dec.Kind != rules.MergeBackAlreadyUpToDate {
		t.Fatalf("up-to-date = %+v", dec)
	}

	dirtyChild := base
	dirtyChild.ChildDirty = true
	if dec := rules.DecideChildMergeBack(dirtyChild); dec.Kind != rules.MergeBackBlockedDirtyChild {
		t.Fatalf("dirty child = %+v", dec)
	}

	dirtyParent := base
	dirtyParent.ParentDirty = true
	if dec := rules.DecideChildMergeBack(dirtyParent); dec.Kind != rules.MergeBackBlockedDirtyParent {
		t.Fatalf("dirty parent = %+v", dec)
	}

	active := base
	active.ChildActiveSession = true
	if dec := rules.DecideChildMergeBack(active); dec.Kind != rules.MergeBackBlockedActiveSession {
		t.Fatalf("active session = %+v", dec)
	}

	if dec := rules.DecideChildAutoCleanup(rules.ChildAutoCleanupFacts{MergeSucceeded: true}); dec.Kind != rules.ChildCleanupRemove {
		t.Fatalf("auto cleanup remove = %+v", dec)
	}
	if dec := rules.DecideChildAutoCleanup(rules.ChildAutoCleanupFacts{MergeSucceeded: true, KeepChild: true}); dec.Kind != rules.ChildCleanupKeep {
		t.Fatalf("auto cleanup keep = %+v", dec)
	}
	if dec := rules.DecideChildAutoCleanup(rules.ChildAutoCleanupFacts{MergeSucceeded: false}); dec.Kind != rules.ChildCleanupBlocked {
		t.Fatalf("auto cleanup failed merge = %+v", dec)
	}
	if dec := rules.DecideChildAutoCleanup(rules.ChildAutoCleanupFacts{MergeSucceeded: true, ChildDirty: true}); dec.Kind != rules.ChildCleanupBlocked {
		t.Fatalf("auto cleanup dirty = %+v", dec)
	}
}

func TestDeletionThatKeepsTheBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*rules.WorktreeDeletionFacts)
		want   rules.WorktreeDeletionKind
		reason rules.KeptReason
	}{
		"nothing to lose":       {func(*rules.WorktreeDeletionFacts) {}, rules.DeletionAllowedClean, ""},
		"commits on the branch": {func(f *rules.WorktreeDeletionFacts) { f.UnpushedCommits, f.UnmergedIntoParentCommits = 2, 1 }, rules.DeletionAllowedClean, ""},
		"changes":               {func(f *rules.WorktreeDeletionFacts) { f.Dirty = true }, rules.DeletionRequiresHumanConfirmation, rules.KeptUnsaved},
		"on no branch":          {func(f *rules.WorktreeDeletionFacts) { f.DetachedHead = true }, rules.DeletionRequiresHumanConfirmation, rules.KeptUnsaved},
		"a kept child":          {func(f *rules.WorktreeDeletionFacts) { f.ChildCount = 1 }, rules.DeletionBlockedHasChildren, rules.KeptForChild},
		"a working bot":         {func(f *rules.WorktreeDeletionFacts) { f.ActiveSessions = 1 }, rules.DeletionBlockedActiveSession, rules.KeptInUse},
	} {
		facts := rules.WorktreeDeletionFacts{WorktreeID: "wt", Role: "child", Found: true, BranchStays: true}
		tc.change(&facts)
		got := rules.DecideWorktreeDeletionSafety(facts)
		if got.Kind != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
		if tc.reason != "" && rules.KeptReasonOf(got.Kind) != tc.reason {
			t.Errorf("%s: reason %s", name, rules.KeptReasonOf(got.Kind))
		}
	}
}

func TestDecideWorktreeDeletionSafety(t *testing.T) {
	base := rules.WorktreeDeletionFacts{
		WorktreeID: "wt_1",
		Role:       projectstate.WorktreeIntegration,
		Found:      true,
	}

	if dec := rules.DecideWorktreeDeletionSafety(base); dec.Kind != rules.DeletionAllowedClean {
		t.Fatalf("clean = %+v", dec)
	}

	dirty := base
	dirty.Dirty = true
	if dec := rules.DecideWorktreeDeletionSafety(dirty); dec.Kind != rules.DeletionRequiresHumanConfirmation {
		t.Fatalf("dirty without confirm = %+v", dec)
	}
	dirty.HumanConfirmed = true
	if dec := rules.DecideWorktreeDeletionSafety(dirty); dec.Kind != rules.DeletionAllowedConfirmed {
		t.Fatalf("dirty with confirm = %+v", dec)
	}

	unpushed := base
	unpushed.UnpushedCommits = 3
	if dec := rules.DecideWorktreeDeletionSafety(unpushed); dec.Kind != rules.DeletionRequiresHumanConfirmation {
		t.Fatalf("unpushed without confirm = %+v", dec)
	}

	unmergedChild := base
	unmergedChild.Role = projectstate.WorktreeChild
	unmergedChild.UnmergedIntoParentCommits = 1
	if dec := rules.DecideWorktreeDeletionSafety(unmergedChild); dec.Kind != rules.DeletionRequiresHumanConfirmation {
		t.Fatalf("unmerged child without confirm = %+v", dec)
	}

	hasChildren := base
	hasChildren.ChildCount = 1
	hasChildren.HumanConfirmed = true
	if dec := rules.DecideWorktreeDeletionSafety(hasChildren); dec.Kind != rules.DeletionBlockedHasChildren {
		t.Fatalf("has children = %+v", dec)
	}

	active := base
	active.ActiveSessions = 1
	active.HumanConfirmed = true
	if dec := rules.DecideWorktreeDeletionSafety(active); dec.Kind != rules.DeletionBlockedActiveSession {
		t.Fatalf("active session = %+v", dec)
	}
}

func TestDecideThreadPromotionAndPRMergeGuard(t *testing.T) {
	if dec := rules.DecideThreadPromotion(rules.ThreadPromotionFacts{
		CurrentKind:    rules.ThreadKindFree,
		CurrentStatus:  rules.ThreadStatusActive,
		LinkedTaskKind: rules.LinkedTaskKanbanCard,
		LinkedTaskID:   "card_1",
	}); dec.Kind != rules.PromotionAllowed {
		t.Fatalf("free -> task = %+v", dec)
	}

	if dec := rules.DecideThreadPromotion(rules.ThreadPromotionFacts{
		CurrentKind:   rules.ThreadKindTask,
		CurrentStatus: rules.ThreadStatusActive,
	}); dec.Kind != rules.PromotionAlreadyTask {
		t.Fatalf("already task = %+v", dec)
	}

	if dec := rules.DecideThreadPromotion(rules.ThreadPromotionFacts{
		CurrentKind:    rules.ThreadKindFree,
		CurrentStatus:  rules.ThreadStatusActive,
		LinkedTaskKind: rules.LinkedTaskExternalStory,
	}); dec.Kind != rules.PromotionRejected {
		t.Fatalf("half linked task = %+v", dec)
	}

	// PR merge hard boundary.
	if dec := rules.DecidePRMergeGuard(rules.PRMergeGuardFacts{Actor: projectstate.ActorBot, ExplicitHumanAction: true}); dec.Kind != rules.PRMergeForbidden {
		t.Fatalf("bot PR merge = %+v", dec)
	}
	if dec := rules.DecidePRMergeGuard(rules.PRMergeGuardFacts{Actor: projectstate.ActorHuman, ExplicitHumanAction: true, ViaMCP: true}); dec.Kind != rules.PRMergeForbidden {
		t.Fatalf("MCP PR merge = %+v", dec)
	}
	if dec := rules.DecidePRMergeGuard(rules.PRMergeGuardFacts{Actor: projectstate.ActorHuman, ExplicitHumanAction: false}); dec.Kind != rules.PRMergeForbidden {
		t.Fatalf("implicit human PR merge = %+v", dec)
	}
	if dec := rules.DecidePRMergeGuard(rules.PRMergeGuardFacts{Actor: projectstate.ActorHuman, ExplicitHumanAction: true}); dec.Kind != rules.PRMergeHumanEligible {
		t.Fatalf("explicit human PR merge = %+v", dec)
	}
}
