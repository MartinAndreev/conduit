package threads_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	domain "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

type staticProjectResolver struct {
	paths map[string]string
}

func (r staticProjectResolver) ProjectCanonicalPath(_ context.Context, projectID string) (string, bool, error) {
	p, ok := r.paths[projectID]
	return p, ok, nil
}

type recordingNotifier struct {
	mu       sync.Mutex
	messages []string
}

func (n *recordingNotifier) NotifyThreadSystemMessage(_ context.Context, projectID, threadID, message string) error {
	return lockscope.WithMutexLock(&n.mu, func() error {
		n.messages = append(n.messages, projectID+"/"+threadID+": "+message)
		return nil
	})
}

func (n *recordingNotifier) all() []string {
	var out []string
	_ = lockscope.WithMutexLock(&n.mu, func() error {
		out = make([]string, len(n.messages))
		copy(out, n.messages)
		return nil
	})
	return out
}

func initGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@conduit.local")
	runGit("config", "user.name", "Conduit Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Repo\nbase line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "initial")
	canon, err := worktreeinfra.CanonicalizeExistingPath(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return canon
}

func commitInWorktree(t *testing.T, dir, relPath, content, msg string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", relPath}, {"commit", "-m", msg}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}
}

func newTestThreadsService(t *testing.T, dbPath, dataDir, projectID, repoRoot string) (*turso.Store, *appthreads.Service, *recordingNotifier) {
	t.Helper()
	store, err := turso.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	svc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		Projects:      staticProjectResolver{paths: map[string]string{projectID: repoRoot}},
		Git:           worktreeinfra.GitAdapter{},
		Notifier:      notifier,
		DataDir:       dataDir,
	})
	return store, svc, notifier
}

func TestFreeThreadPromotionAndHybridAllocation(t *testing.T) {
	ctx := context.Background()
	repoRoot := initGitRepo(t)
	dataDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	store, svc, _ := newTestThreadsService(t, dbPath, dataDir, "proj_1", repoRoot)
	defer store.Close()

	// 1. Create a free thread (no worktree provisioned yet).
	freeDetail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: "proj_1",
		Title:     "Investigate login bug",
	})
	if err != nil {
		t.Fatal(err)
	}
	if freeDetail.Thread.Kind != domain.ThreadKindFree || freeDetail.Thread.IntegrationWorktreeID != "" {
		t.Fatalf("unexpected free thread: %+v", freeDetail.Thread)
	}

	// Read-only bot on free thread without worktree runs against repo root.
	roLease, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:         "proj_1",
		ThreadID:          freeDetail.Thread.ID,
		BotID:             "architect",
		BotRole:           mcprules.RoleArchitect,
		WorkspaceWritable: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if roLease.Decision.Kind != rules.AllocationReadOnlyRepoRoot || roLease.CanonicalPath != repoRoot || roLease.WorktreeID != "" {
		t.Fatalf("unexpected read-only repo root lease: %+v", roLease)
	}
	roLease.Release()

	// 2. Promote free thread to a 1:1 linked task thread (provisions integration worktree).
	prom, err := svc.PromoteThread(ctx, appthreads.PromoteThreadRequest{
		ProjectID:      "proj_1",
		ThreadID:       freeDetail.Thread.ID,
		LinkedTaskKind: domain.LinkedTaskExternalStory,
		LinkedTaskID:   "CON-8",
	})
	if err != nil {
		t.Fatal(err)
	}
	if prom.Decision.Kind != rules.PromotionAllowed || prom.Detail.Thread.Kind != domain.ThreadKindTask || prom.Detail.Thread.IntegrationWorktreeID == "" {
		t.Fatalf("unexpected promote result: %+v", prom)
	}
	if len(prom.Detail.Worktrees) != 1 || prom.Detail.Worktrees[0].Worktree.Role != projectstate.WorktreeIntegration {
		t.Fatalf("expected 1 integration worktree, got %+v", prom.Detail.Worktrees)
	}
	intWT := prom.Detail.Worktrees[0].Worktree

	// 3. Single writer gets the main integration worktree.
	coderLease, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:         "proj_1",
		ThreadID:          freeDetail.Thread.ID,
		BotID:             "coder",
		BotRole:           mcprules.RoleCoder,
		WorkspaceWritable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if coderLease.Decision.Kind != rules.AllocationIntegrationWriter || coderLease.WorktreeID != intWT.ID {
		t.Fatalf("coderLease = %+v, want integration %s", coderLease, intWT.ID)
	}

	// Read-only reviewer reads integration worktree directly while coder is active.
	revLease, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:         "proj_1",
		ThreadID:          freeDetail.Thread.ID,
		BotID:             "reviewer",
		BotRole:           mcprules.RoleReviewer,
		WorkspaceWritable: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if revLease.Decision.Kind != rules.AllocationIntegrationReadOnly || revLease.WorktreeID != intWT.ID {
		t.Fatalf("revLease = %+v, want integration read-only %s", revLease, intWT.ID)
	}
	revLease.Release()

	// Parallel second writer gets an isolated child worktree while coder holds integration.
	testerLease, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:         "proj_1",
		ThreadID:          freeDetail.Thread.ID,
		BotID:             "tester",
		BotRole:           mcprules.RoleTester,
		WorkspaceWritable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if testerLease.Decision.Kind != rules.AllocationCreateChildWriter || testerLease.Role != projectstate.WorktreeChild || testerLease.WorktreeID == intWT.ID {
		t.Fatalf("testerLease = %+v, want child worktree", testerLease)
	}

	// Release both and verify sequential writer reuses integration worktree directly.
	testerLease.Release()
	coderLease.Release()

	seqLease, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:         "proj_1",
		ThreadID:          freeDetail.Thread.ID,
		BotID:             "tester",
		BotRole:           mcprules.RoleTester,
		WorkspaceWritable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if seqLease.Decision.Kind != rules.AllocationIntegrationWriter || seqLease.WorktreeID != intWT.ID {
		t.Fatalf("sequential writer lease = %+v, want integration %s", seqLease, intWT.ID)
	}
	seqLease.Release()
}

func TestWriterWorksInTheProjectFolderUntilThereIsAFirstCommit(t *testing.T) {
	ctx := context.Background()
	folder, err := worktreeinfra.CanonicalizeExistingPath(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, svc, _ := newTestThreadsService(t, filepath.Join(t.TempDir(), "conduit.db"), t.TempDir(), "proj_1", folder)
	defer store.Close()
	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{ProjectID: "proj_1", Title: "No git here"})
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = folder
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	allocate := func() (path string, inPlace bool) {
		t.Helper()
		lease, ok, err := svc.AllocateForBotTurn(ctx, "proj_1", detail.Thread.ID, "coder", domainmcp.RoleCoder, true, 1, "")
		if err != nil || !ok {
			t.Fatalf("a bot must be able to work here: ok=%v err=%v", ok, err)
		}
		lease.Release()
		return lease.WorkspaceDir, lease.InPlace
	}

	if path, inPlace := allocate(); path != folder || !inPlace {
		t.Fatalf("without git: got %q in place=%v, want the project folder", path, inPlace)
	}
	git("init", "-b", "main")
	if path, inPlace := allocate(); path != folder || !inPlace {
		t.Fatalf("without commits: got %q in place=%v, want the project folder", path, inPlace)
	}
	git("-c", "user.email=test@conduit.local", "-c", "user.name=Test", "commit", "--allow-empty", "-m", "first")
	if path, inPlace := allocate(); path == folder || inPlace {
		t.Fatalf("with a commit: got %q in place=%v, want a worktree", path, inPlace)
	}
}

func TestChildWorktreeReusedWhileDirtyAndAutoMergedWhenCommitted(t *testing.T) {
	ctx := context.Background()
	repoRoot := initGitRepo(t)
	dataDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	store, svc, notifier := newTestThreadsService(t, dbPath, dataDir, "proj_1", repoRoot)
	defer store.Close()

	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: "proj_1",
		Title:     "Child worktree continuity",
		Kind:      domain.ThreadKindTask,
	})
	if err != nil {
		t.Fatal(err)
	}
	intWT := detail.Worktrees[0].Worktree

	// 1. Parallel wave puts coder in a child worktree.
	lease1, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:           "proj_1",
		ThreadID:            detail.Thread.ID,
		BotID:               "coder",
		BotRole:             mcprules.RoleCoder,
		WorkspaceWritable:   true,
		ParallelWriterCount: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lease1.Role != projectstate.WorktreeChild {
		t.Fatalf("lease1 role = %s, want child", lease1.Role)
	}
	// Write an uncommitted file inside coder's child worktree and release.
	fixPath := filepath.Join(lease1.CanonicalPath, "fix.txt")
	if err := os.WriteFile(fixPath, []byte("uncommitted fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lease1.Release()

	// Verify WorktreeCache.Dirty was refreshed to true on lease release.
	views, err := svc.ListThreadWorktrees(ctx, "proj_1", detail.Thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundDirty := false
	for _, v := range views {
		if v.Worktree.ID == lease1.WorktreeID && v.Worktree.Dirty {
			foundDirty = true
		}
	}
	if !foundDirty {
		t.Fatalf("expected child worktree %s Dirty=true after release, got views=%+v", lease1.WorktreeID, views)
	}

	// 2. Subsequent single-bot turn MUST reuse coder's dirty child worktree (no lockout!).
	lease2, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:           "proj_1",
		ThreadID:            detail.Thread.ID,
		BotID:               "coder",
		BotRole:             mcprules.RoleCoder,
		WorkspaceWritable:   true,
		ParallelWriterCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lease2.Decision.Kind != rules.AllocationReuseChildWriter || lease2.WorktreeID != lease1.WorktreeID {
		t.Fatalf("expected single turn to reuse dirty child %s, got %+v", lease1.WorktreeID, lease2)
	}

	// 3. Commit the change inside the child worktree and release -> auto merge-back into integration!
	commitInWorktree(t, lease2.CanonicalPath, "fix.txt", "committed fix\n", "feat: add fix")
	lease2.Release()

	// Integration worktree should now contain fix.txt!
	if _, err := os.Stat(filepath.Join(intWT.CanonicalPath, "fix.txt")); err != nil {
		t.Fatalf("expected auto merge-back to bring fix.txt into integration worktree: %v; %v", err, notifier.all())
	}

	// 4. Next single-bot turn naturally returns coder to integration worktree.
	lease3, err := svc.AllocateWorktreeForBot(ctx, appthreads.AllocateWorktreeRequest{
		ProjectID:           "proj_1",
		ThreadID:            detail.Thread.ID,
		BotID:               "coder",
		BotRole:             mcprules.RoleCoder,
		WorkspaceWritable:   true,
		ParallelWriterCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lease3.Decision.Kind != rules.AllocationIntegrationWriter || lease3.WorktreeID != intWT.ID {
		t.Fatalf("expected return to integration %s after auto merge-back, got %+v", intWT.ID, lease3)
	}
	lease3.Release()
}

func TestParallelChildWorktreesMergeBackAndConflictHandling(t *testing.T) {
	ctx := context.Background()
	repoRoot := initGitRepo(t)
	dataDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	store, svc, notifier := newTestThreadsService(t, dbPath, dataDir, "proj_1", repoRoot)
	defer store.Close()

	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID:      "proj_1",
		Title:          "Parallel implementation",
		Kind:           domain.ThreadKindTask,
		LinkedTaskKind: domain.LinkedTaskKanbanCard,
		LinkedTaskID:   "card_42",
	})
	if err != nil {
		t.Fatal(err)
	}
	intWT := detail.Worktrees[0].Worktree

	// Create 2 parallel child worktrees branched from integration HEAD.
	childA, err := svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		BotID:     "coder-a",
		ChildSlug: "coder-a",
	})
	if err != nil {
		t.Fatal(err)
	}
	childB, err := svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		BotID:     "coder-b",
		ChildSlug: "coder-b",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Parallel independent commits -> clean merge-back + auto-cleanup for childA, keep_child for childB.
	commitInWorktree(t, childA.Worktree.CanonicalPath, "service_a.go", "package a\n", "add service_a")
	commitInWorktree(t, childB.Worktree.CanonicalPath, "service_b.go", "package b\n", "add service_b")

	resA, err := svc.MergeBackChildWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:       "proj_1",
		ChildWorktreeID: childA.Worktree.ID,
	})
	if err != nil || !resA.Merged || resA.Conflict || !resA.ChildCleanedUp {
		t.Fatalf("merge childA = (%+v, %v), want merged + auto-cleaned up", resA, err)
	}
	if _, statErr := os.Stat(childA.Worktree.CanonicalPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected childA directory to be auto-cleaned, stat=%v", statErr)
	}

	resB, err := svc.MergeBackChildWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:       "proj_1",
		ChildWorktreeID: childB.Worktree.ID,
		KeepChild:       true,
	})
	if err != nil || !resB.Merged || resB.Conflict || resB.ChildCleanedUp {
		t.Fatalf("merge childB (keep_child) = (%+v, %v)", resB, err)
	}
	if _, statErr := os.Stat(childB.Worktree.CanonicalPath); statErr != nil {
		t.Fatalf("expected childB to remain on disk when KeepChild=true: %v", statErr)
	}

	for _, f := range []string{"service_a.go", "service_b.go"} {
		if _, err := os.Stat(filepath.Join(intWT.CanonicalPath, f)); err != nil {
			t.Fatalf("expected %s in integration worktree after merge-back: %v", f, err)
		}
	}

	// Now simulate a merge conflict: childC and childB both change README.md differently.
	childC, err := svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		BotID:     "coder-c",
		ChildSlug: "coder-c",
	})
	if err != nil {
		t.Fatal(err)
	}
	commitInWorktree(t, childC.Worktree.CanonicalPath, "README.md", "# Updated by coder-c\n", "coder-c readme")
	commitInWorktree(t, childB.Worktree.CanonicalPath, "README.md", "# Updated by coder-b\n", "coder-b readme")

	resC, err := svc.MergeBackChildWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:       "proj_1",
		ChildWorktreeID: childC.Worktree.ID,
	})
	if err != nil || !resC.Merged {
		t.Fatalf("merge childC = (%+v, %v)", resC, err)
	}

	conflictRes, err := svc.MergeBackChildWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:       "proj_1",
		ChildWorktreeID: childB.Worktree.ID,
	})
	if !errors.Is(err, domain.ErrMergeBackConflict) || !conflictRes.Conflict || conflictRes.Merged {
		t.Fatalf("expected ErrMergeBackConflict, got res=%+v err=%v", conflictRes, err)
	}
	if len(conflictRes.ConflictFiles) != 1 || conflictRes.ConflictFiles[0] != "README.md" {
		t.Fatalf("ConflictFiles = %v, want [README.md]", conflictRes.ConflictFiles)
	}
	if conflictRes.ChildWorktree == nil || conflictRes.ChildWorktree.Availability != projectstate.WorktreeConflict {
		t.Fatalf("expected child worktree marked conflict, got %+v", conflictRes.ChildWorktree)
	}
	if len(notifier.all()) == 0 || !strings.Contains(notifier.all()[0], "README.md") {
		t.Fatalf("expected conflict notification to thread, got %v", notifier.all())
	}

	// Verify BOTH states remain completely intact on disk!
	intData, err := os.ReadFile(filepath.Join(intWT.CanonicalPath, "README.md"))
	if err != nil || !strings.Contains(string(intData), "coder-c") {
		t.Fatalf("integration README corrupted: %q, err=%v", string(intData), err)
	}
	childData, err := os.ReadFile(filepath.Join(childB.Worktree.CanonicalPath, "README.md"))
	if err != nil || !strings.Contains(string(childData), "coder-b") {
		t.Fatalf("childB README corrupted: %q, err=%v", string(childData), err)
	}
}

func TestDirtyDeletionProtectionApprovalExecutorFencingAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	repoRoot := initGitRepo(t)
	dataDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	store, svc, _ := newTestThreadsService(t, dbPath, dataDir, "proj_1", repoRoot)

	// Test optional per-project sibling worktree layout override!
	if err := svc.SetProjectWorktreePolicy("proj_1", domain.ProjectWorktreePolicy{
		LayoutMode: domain.WorktreeLayoutSibling,
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: "proj_1",
		Title:     "Recovery & safety",
		Kind:      domain.ThreadKindTask,
	})
	if err != nil {
		t.Fatal(err)
	}
	intWT := detail.Worktrees[0].Worktree
	if !strings.Contains(intWT.CanonicalPath, "-worktrees") {
		t.Fatalf("expected sibling worktree layout path, got %q", intWT.CanonicalPath)
	}

	// Record a TODO and Handover checkpoint so we verify survival across restart.
	pSvc := projectsvc.Service{
		Todos:     store.Todos(),
		Handovers: store.Handovers(),
	}
	now := time.Now().UTC()
	if _, err := pSvc.CreateTodo(ctx, projectsvc.CreateTodoRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		Title:     "Verify merge-back",
		Status:    projectstate.TodoInProgress,
		Now:       now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pSvc.AppendHandover(ctx, projectsvc.AppendHandoverRequest{
		ProjectID:    "proj_1",
		ThreadID:     detail.Thread.ID,
		AuthorActor:  projectstate.ActorBot,
		AuthorID:     "coder",
		WorktreeID:   intWT.ID,
		BranchName:   intWT.BranchName,
		CommitSHA:    intWT.HeadCommitSHA,
		Summary:      "Implemented phase 1",
		CurrentState: "All unit tests green",
		NextStep:     "Run integration tests",
		Now:          now,
	}); err != nil {
		t.Fatal(err)
	}

	// Create two child worktrees: one dirty (for deletion protection + approval test),
	// one to delete manually on disk (for restart recovery test).
	dirtyChild, err := svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		BotID:     "coder-dirty",
		ChildSlug: "dirty",
	})
	if err != nil {
		t.Fatal(err)
	}
	manualChild, err := svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_1",
		ThreadID:  detail.Thread.ID,
		BotID:     "coder-manual",
		ChildSlug: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Make dirtyChild dirty with an uncommitted file.
	if err := os.WriteFile(filepath.Join(dirtyChild.Worktree.CanonicalPath, "wip.txt"), []byte("uncommitted"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Deletion without human confirmation MUST be refused.
	if _, err := svc.DeleteWorktree(ctx, appthreads.DeleteWorktreeRequest{
		ProjectID:      "proj_1",
		WorktreeID:     dirtyChild.Worktree.ID,
		HumanConfirmed: false,
	}); !errors.Is(err, domain.ErrDeletionRequiresConfirm) {
		t.Fatalf("dirty delete without confirm err = %v, want ErrDeletionRequiresConfirm", err)
	}

	// Deleting parent integration worktree while children exist MUST be refused even with confirmation.
	if _, err := svc.DeleteWorktree(ctx, appthreads.DeleteWorktreeRequest{
		ProjectID:      "proj_1",
		WorktreeID:     intWT.ID,
		HumanConfirmed: true,
	}); !errors.Is(err, domain.ErrDeletionBlocked) {
		t.Fatalf("parent delete with children err = %v, want ErrDeletionBlocked", err)
	}

	// Delete dirtyChild via 1-click Approval Card wired to WorktreeDeleteApprovalExecutor!
	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register(domainmcp.ToolWorktreeDelete, svc.WorktreeDeleteApprovalExecutor())
	appSvc := &appapprovals.Service{
		Store:    store.Approvals(),
		Executor: execReg,
	}
	argsBytes, _ := json.Marshal(map[string]any{
		"worktree_id": dirtyChild.Worktree.ID,
		"force":       true,
	})
	canonicalArgs := string(argsBytes)
	pending, err := appSvc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         "proj_1",
		ThreadID:          detail.Thread.ID,
		BotID:             "assistant",
		ToolName:          domainmcp.ToolWorktreeDelete,
		CanonicalArgsJSON: canonicalArgs,
		BindingHash:       domainmcp.ComputeApprovalBindingHash(domainmcp.ToolWorktreeDelete, canonicalArgs, "proj_1", detail.Thread.ID, "assistant"),
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := appSvc.Approve(ctx, appapprovals.ApproveRequest{
		ApprovalID: pending.ApprovalID,
		ActorID:    "martin",
	})
	if err != nil || resolved.Card.Status != domainapprovals.StatusExecuted {
		t.Fatalf("approval approve worktree delete = (%+v, %v)", resolved, err)
	}
	if _, statErr := os.Stat(dirtyChild.Worktree.CanonicalPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected dirtyChild removed after human approval, stat=%v", statErr)
	}

	// Fencing catches branch mismatch if someone checks out another branch in integration worktree.
	cmd := exec.Command("git", "checkout", "-b", "rogue-branch")
	cmd.Dir = intWT.CanonicalPath
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git checkout rogue-branch: %v\n%s", err, string(out))
	}
	if fenceDec, _, ferr := svc.FenceWorktree(ctx, appthreads.FenceWorktreeRequest{
		ProjectID:  "proj_1",
		ThreadID:   detail.Thread.ID,
		WorktreeID: intWT.ID,
	}); !errors.Is(ferr, domain.ErrWorktreeFencingFailed) || fenceDec.Kind != rules.FenceBranchMismatch {
		t.Fatalf("expected FenceBranchMismatch, got dec=%+v err=%v", fenceDec, ferr)
	}
	// Restore expected branch.
	cmd = exec.Command("git", "checkout", intWT.BranchName)
	cmd.Dir = intWT.CanonicalPath
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git checkout back: %v\n%s", err, string(out))
	}

	// Simulate daemon restart with manual directory deletion of manualChild!
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(manualChild.Worktree.CanonicalPath); err != nil {
		t.Fatal(err)
	}

	store2, svc2, _ := newTestThreadsService(t, dbPath, dataDir, "proj_1", repoRoot)
	defer store2.Close()

	report, err := svc2.ReconcileProjectWorktrees(ctx, "proj_1", "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Checked != 2 || report.Available != 1 || report.Missing != 1 {
		t.Fatalf("ReconcileProjectWorktrees = %+v, want checked=2 available=1 missing=1", report)
	}

	recovered, err := svc2.GetThread(ctx, "proj_1", detail.Thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered.Todos) != 1 || recovered.LatestHandover == nil || recovered.LatestHandover.Summary != "Implemented phase 1" {
		t.Fatalf("expected TODO and handover recovered after restart, got todos=%d handover=%+v", len(recovered.Todos), recovered.LatestHandover)
	}

	// Verify PR merge guard refuses bot and MCP calls, and MCP registry never exposes conduit_pr_merge.
	if _, err := svc2.CheckPRMergeAllowed(domain.PRMergeGuardFacts{Actor: projectstate.ActorBot, ExplicitHumanAction: true}); !errors.Is(err, domain.ErrPRMergeForbidden) {
		t.Fatalf("bot PR merge err = %v, want ErrPRMergeForbidden", err)
	}
	if _, err := svc2.CheckPRMergeAllowed(domain.PRMergeGuardFacts{Actor: projectstate.ActorHuman, ExplicitHumanAction: true, ViaMCP: true}); !errors.Is(err, domain.ErrPRMergeForbidden) {
		t.Fatalf("MCP PR merge err = %v, want ErrPRMergeForbidden", err)
	}
	reg := mcptools.NewRegistry(mcptools.Ports{})
	if _, ok := reg.Lookup(domainmcp.ToolPRMerge); ok {
		t.Fatal("conduit_pr_merge must never be registered in MCP tool registry")
	}
}

// archiveFixture is a thread with a worktree of its own and one of a bot. The bot
// has a commit that is nowhere else.
func archiveFixture(t *testing.T) (svc *appthreads.Service, repoRoot, threadID string, integration, child domain.WorktreeView) {
	t.Helper()
	ctx := t.Context()
	tmp := t.TempDir()
	repoRoot = initGitRepo(t)
	store, svc, _ := newTestThreadsService(t, filepath.Join(tmp, "conduit.db"), filepath.Join(tmp, "data"), "proj_arch", repoRoot)
	t.Cleanup(func() { _ = store.Close() })
	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{ProjectID: "proj_arch", Kind: domain.ThreadKindTask, Title: "Archive Test"})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	child, err = svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
		ProjectID: "proj_arch", ThreadID: detail.Thread.ID, BotID: "coder", ChildSlug: "wip",
	})
	if err != nil {
		t.Fatalf("CreateChildWorktree: %v", err)
	}
	git(t, child.Worktree.CanonicalPath, "commit", "--allow-empty", "-m", "work of the bot")
	return svc, repoRoot, detail.Thread.ID, detail.Worktrees[0], child
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func onDisk(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestArchiveThreadRemovesWorktreesWithoutLosingCommits(t *testing.T) {
	svc, repoRoot, threadID, integration, child := archiveFixture(t)
	archived, err := svc.ArchiveThread(t.Context(), "proj_arch", threadID)
	if err != nil {
		t.Fatal(err)
	}
	if archived.Status != domain.ThreadStatusArchived || archived.IntegrationWorktreeID != "" || len(archived.KeptWorktrees) != 0 {
		t.Fatalf("archived = %+v", archived)
	}
	if onDisk(child.Worktree.CanonicalPath) || onDisk(integration.Worktree.CanonicalPath) {
		t.Error("a clean worktree is still on the disk")
	}
	if got := git(t, repoRoot, "log", "-1", "--format=%s", child.Worktree.BranchName); got != "work of the bot" {
		t.Errorf("the branch has %q", got)
	}
	remaining, err := svc.ListThreadWorktrees(t.Context(), "proj_arch", threadID)
	if err != nil || len(remaining) != 0 {
		t.Errorf("remaining = %v, %v", remaining, err)
	}
}

func TestArchiveThreadWaitsForABotThatStops(t *testing.T) {
	svc, _, threadID, integration, _ := archiveFixture(t)
	lease, err := svc.AllocateWorktreeForBot(t.Context(), appthreads.AllocateWorktreeRequest{
		ProjectID: "proj_arch", ThreadID: threadID, BotID: "tester", BotRole: mcprules.RoleCoder, WorkspaceWritable: true, ParallelWriterCount: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTurnCanceller(func(context.Context, string, string) { time.AfterFunc(200*time.Millisecond, lease.Release) })
	archived, err := svc.ArchiveThread(t.Context(), "proj_arch", threadID)
	if err != nil || len(archived.KeptWorktrees) != 0 || onDisk(lease.CanonicalPath) || onDisk(integration.Worktree.CanonicalPath) {
		t.Fatalf("archived = %+v, %v", archived, err)
	}
}

func TestArchiveThreadKeepsUnsavedWork(t *testing.T) {
	write := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("unsaved"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, change := range map[string]func(*testing.T, string){
		"new file":    write("new.txt"),
		"staged file": func(t *testing.T, dir string) { write("new.txt")(t, dir); git(t, dir, "add", "new.txt") },
		"no branch": func(t *testing.T, dir string) {
			git(t, dir, "checkout", "--detach")
			git(t, dir, "commit", "--allow-empty", "-m", "on no branch")
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _, threadID, integration, child := archiveFixture(t)
			dir := child.Worktree.CanonicalPath
			change(t, dir)
			before := git(t, dir, "rev-parse", "HEAD") + git(t, dir, "status", "--porcelain")
			archived, err := svc.ArchiveThread(t.Context(), "proj_arch", threadID)
			if err != nil {
				t.Fatal(err)
			}
			want := []appthreads.KeptWorktree{
				{WorktreeID: child.Worktree.ID, Branch: child.Worktree.BranchName, Path: dir, Reason: rules.KeptUnsaved},
				{WorktreeID: integration.Worktree.ID, Branch: integration.Worktree.BranchName, Path: integration.Worktree.CanonicalPath, Reason: rules.KeptForChild},
			}
			if archived.Status != domain.ThreadStatusArchived || !slices.Equal(archived.KeptWorktrees, want) {
				t.Fatalf("archived = %+v", archived)
			}
			if after := git(t, dir, "rev-parse", "HEAD") + git(t, dir, "status", "--porcelain"); after != before {
				t.Fatalf("the work changed: %q, was %q", after, before)
			}
			if !onDisk(integration.Worktree.CanonicalPath) {
				t.Error("the worktree of the thread is gone")
			}
		})
	}
}
