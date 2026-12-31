package httpapi_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

type staticRepoResolver map[string]string

func (r staticRepoResolver) ProjectCanonicalPath(_ context.Context, projectID string) (string, bool, error) {
	p, ok := r[projectID]
	return p, ok, nil
}

func initHTTPGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@conduit.local"},
		{"config", "user.name", "Conduit Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	canon, err := worktreeinfra.CanonicalizeExistingPath(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return canon
}

func TestThreadsAndWorktreesHTTPAPI(t *testing.T) {
	ctx := context.Background()
	repoRoot := initHTTPGitRepo(t)
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	threadsSvc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		Projects:      staticRepoResolver{"proj_http": repoRoot},
		Git:           worktreeinfra.GitAdapter{},
		DataDir:       t.TempDir(),
	})

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-thr-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     testDataDirLocker{paths: paths},
		Threads:    threadsSvc,
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	cli, err := client.New(info, client.Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Create free thread via HTTP API.
	created, err := cli.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID: "proj_http",
		Title:     "HTTP Free Thread",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Thread.Kind != domainthreads.ThreadKindFree {
		t.Fatalf("expected free thread, got %+v", created.Thread)
	}

	// 2. Promote to task thread -> creates integration worktree.
	promoted, err := cli.PromoteThread(ctx, appthreads.PromoteThreadRequest{
		ProjectID:      "proj_http",
		ThreadID:       created.Thread.ID,
		LinkedTaskKind: domainthreads.LinkedTaskExternalStory,
		LinkedTaskID:   "CON-8",
	})
	if err != nil {
		t.Fatal(err)
	}
	if promoted.Detail.Thread.Kind != domainthreads.ThreadKindTask || promoted.Detail.Thread.IntegrationWorktreeID == "" {
		t.Fatalf("unexpected promoted detail: %+v", promoted)
	}

	// 3. Create child worktree, commit a file, and merge-back via HTTP API.
	child, err := cli.CreateWorktree(ctx, client.CreateWorktreeRequest{
		ProjectID: "proj_http",
		ThreadID:  created.Thread.ID,
		Role:      projectstate.WorktreeChild,
		BotID:     "coder",
		ChildSlug: "coder",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(child.Worktree.CanonicalPath, "api.txt"), []byte("from child\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "api.txt"}, {"commit", "-m", "add api.txt"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = child.Worktree.CanonicalPath
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	merged, err := cli.MergeBackWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:       "proj_http",
		ChildWorktreeID: child.Worktree.ID,
	})
	if err != nil || !merged.Merged || !merged.ChildCleanedUp {
		t.Fatalf("MergeBackWorktree = (%+v, %v)", merged, err)
	}

	// 4. List & reconcile via HTTP API.
	report, err := cli.ReconcileWorktrees(ctx, "proj_http")
	if err != nil || report.Checked != 1 || report.Available != 1 {
		t.Fatalf("ReconcileWorktrees = (%+v, %v)", report, err)
	}
}
