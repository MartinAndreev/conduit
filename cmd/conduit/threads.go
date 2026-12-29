package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

func (c cliDeps) openLocalThreadsService(ctx context.Context) (*appthreads.Service, *turso.Store, error) {
	home, err := c.homeDir()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve home directory: %w", err)
	}
	dataDir := filepath.Join(home, ".conduit")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create conduit data dir: %w", err)
	}
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open conduit state db: %w", err)
	}
	homeFn := func() (string, error) { return home, nil }
	var projectsResolver catalogPathResolver
	if catPath, cerr := projectinfra.ResolveCatalogPath(ctx, homeFn); cerr == nil {
		projectsResolver = catalogPathResolver{
			catalog: projects.Service{
				Repository:  catalog.Store{Path: catPath},
				Directories: projectinfra.Directories{},
			},
		}
	}
	svc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		Projects:      projectsResolver,
		Git:           worktreeinfra.GitAdapter{},
		DataDir:       dataDir,
	})
	return svc, store, nil
}

func (c cliDeps) threadsCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit threads <list|create|show|promote|archive> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return c.threadsListCommand(ctx, args[1:])
	case "create":
		return c.threadsCreateCommand(ctx, args[1:])
	case "show":
		return c.threadsShowCommand(ctx, args[1:])
	case "promote":
		return c.threadsPromoteCommand(ctx, args[1:])
	case "archive":
		return c.threadsArchiveCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported threads command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) worktreesCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit worktrees <list|create|merge-back|delete|reconcile> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return c.worktreesListCommand(ctx, args[1:])
	case "create":
		return c.worktreesCreateCommand(ctx, args[1:])
	case "merge-back":
		return c.worktreesMergeBackCommand(ctx, args[1:])
	case "delete":
		return c.worktreesDeleteCommand(ctx, args[1:])
	case "reconcile":
		return c.worktreesReconcileCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported worktrees command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) threadsListCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("threads list", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	kind := fs.String("kind", "", "optional filter: free or task")
	status := fs.String("status", "", "optional filter: active or archived")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	items, err := svc.ListThreads(ctx, domainthreads.ThreadFilter{
		ProjectID: strings.TrimSpace(*projectID),
		Kind:      domainthreads.ThreadKind(strings.TrimSpace(*kind)),
		Status:    domainthreads.ThreadStatus(strings.TrimSpace(*status)),
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, map[string]any{"threads": items})
	}
	for _, th := range items {
		fmt.Fprintf(c.stdout, "%s\t%s\t%s\t%s\t%s\n", th.ID, th.Kind, th.Status, th.Slug, th.Title)
	}
	return 0
}

func (c cliDeps) threadsCreateCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("threads create", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	title := fs.String("title", "", "thread title (required)")
	slug := fs.String("slug", "", "optional slug")
	kind := fs.String("kind", "", "thread kind: free (default) or task")
	baseBranch := fs.String("base-branch", "", "base branch for worktree provisioning")
	taskKind := fs.String("task-kind", "", "optional linked task kind: kanban_card or external_story")
	taskID := fs.String("task-id", "", "optional linked task id")
	provision := fs.Bool("provision-worktree", false, "provision integration worktree immediately")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	detail, err := svc.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID:         strings.TrimSpace(*projectID),
		Title:             strings.TrimSpace(*title),
		Slug:              strings.TrimSpace(*slug),
		Kind:              domainthreads.ThreadKind(strings.TrimSpace(*kind)),
		BaseBranch:        strings.TrimSpace(*baseBranch),
		LinkedTaskKind:    domainthreads.LinkedTaskKind(strings.TrimSpace(*taskKind)),
		LinkedTaskID:      strings.TrimSpace(*taskID),
		ProvisionWorktree: *provision,
		RepoRootOverride:  strings.TrimSpace(*repo),
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, detail)
	}
	fmt.Fprintf(c.stdout, "created thread %s (%s) slug=%s worktree=%s\n", detail.Thread.ID, detail.Thread.Kind, detail.Thread.Slug, detail.Thread.IntegrationWorktreeID)
	return 0
}

func (c cliDeps) threadsShowCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("threads show", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	threadID := fs.String("thread", "", "thread id (required)")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	detail, err := svc.GetThread(ctx, strings.TrimSpace(*projectID), strings.TrimSpace(*threadID))
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, detail)
	}
	fmt.Fprintf(c.stdout, "thread %s (%s/%s): %s [worktrees=%d todos=%d]\n", detail.Thread.ID, detail.Thread.Kind, detail.Thread.Status, detail.Thread.Title, len(detail.Worktrees), len(detail.Todos))
	return 0
}

func (c cliDeps) threadsPromoteCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("threads promote", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	threadID := fs.String("thread", "", "thread id (required)")
	title := fs.String("title", "", "optional updated title")
	baseBranch := fs.String("base-branch", "", "base branch for integration worktree")
	taskKind := fs.String("task-kind", "", "optional linked task kind: kanban_card or external_story")
	taskID := fs.String("task-id", "", "optional linked task id")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.PromoteThread(ctx, appthreads.PromoteThreadRequest{
		ProjectID:        strings.TrimSpace(*projectID),
		ThreadID:         strings.TrimSpace(*threadID),
		Title:            strings.TrimSpace(*title),
		BaseBranch:       strings.TrimSpace(*baseBranch),
		LinkedTaskKind:   domainthreads.LinkedTaskKind(strings.TrimSpace(*taskKind)),
		LinkedTaskID:     strings.TrimSpace(*taskID),
		RepoRootOverride: strings.TrimSpace(*repo),
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, res)
	}
	fmt.Fprintf(c.stdout, "promoted thread %s -> %s worktree=%s\n", res.Detail.Thread.ID, res.Detail.Thread.Kind, res.Detail.Thread.IntegrationWorktreeID)
	return 0
}

func (c cliDeps) threadsArchiveCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("threads archive", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	threadID := fs.String("thread", "", "thread id (required)")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	th, err := svc.ArchiveThread(ctx, strings.TrimSpace(*projectID), strings.TrimSpace(*threadID))
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, th)
	}
	fmt.Fprintf(c.stdout, "archived thread %s\n", th.ID)
	for _, wt := range th.KeptWorktrees {
		fmt.Fprintf(c.stdout, "kept worktree %s (%s): %s\n", wt.Branch, wt.Reason, wt.Path)
	}
	return 0
}

func (c cliDeps) worktreesListCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("worktrees list", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	threadID := fs.String("thread", "", "optional thread id filter")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	items, err := svc.ListThreadWorktrees(ctx, strings.TrimSpace(*projectID), strings.TrimSpace(*threadID))
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, map[string]any{"worktrees": items})
	}
	for _, w := range items {
		fmt.Fprintf(c.stdout, "%s\t%s\t%s\t%s\t%s\n", w.Worktree.ID, w.Worktree.Role, w.Worktree.Availability, w.Worktree.BranchName, w.Worktree.CanonicalPath)
	}
	return 0
}

func (c cliDeps) worktreesCreateCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("worktrees create", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	threadID := fs.String("thread", "", "thread id (required)")
	role := fs.String("role", "integration", "worktree role: integration or child")
	baseBranch := fs.String("base-branch", "", "base branch for integration worktree")
	botID := fs.String("bot", "", "owner bot id for child worktree")
	childSlug := fs.String("slug", "", "optional child slug")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	var view domainthreads.WorktreeView
	switch projectstate.WorktreeRole(strings.TrimSpace(*role)) {
	case projectstate.WorktreeIntegration:
		view, err = svc.EnsureIntegrationWorktree(ctx, appthreads.EnsureIntegrationWorktreeRequest{
			ProjectID:        strings.TrimSpace(*projectID),
			ThreadID:         strings.TrimSpace(*threadID),
			BaseBranch:       strings.TrimSpace(*baseBranch),
			RepoRootOverride: strings.TrimSpace(*repo),
		})
	case projectstate.WorktreeChild:
		view, err = svc.CreateChildWorktree(ctx, appthreads.CreateChildWorktreeRequest{
			ProjectID:        strings.TrimSpace(*projectID),
			ThreadID:         strings.TrimSpace(*threadID),
			BotID:            strings.TrimSpace(*botID),
			ChildSlug:        strings.TrimSpace(*childSlug),
			RepoRootOverride: strings.TrimSpace(*repo),
		})
	default:
		fmt.Fprintf(c.stderr, "invalid role %q: must be integration or child\n", *role)
		return 2
	}
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, view)
	}
	fmt.Fprintf(c.stdout, "created %s worktree %s branch=%s path=%s\n", view.Worktree.Role, view.Worktree.ID, view.Worktree.BranchName, view.Worktree.CanonicalPath)
	return 0
}

func (c cliDeps) worktreesMergeBackCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("worktrees merge-back", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	worktreeID := fs.String("worktree", "", "child worktree id (required)")
	message := fs.String("message", "", "optional merge commit message")
	keepChild := fs.Bool("keep-child", false, "keep child worktree after clean merge-back")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.MergeBackChildWorktree(ctx, appthreads.MergeBackRequest{
		ProjectID:        strings.TrimSpace(*projectID),
		ChildWorktreeID:  strings.TrimSpace(*worktreeID),
		CommitMessage:    strings.TrimSpace(*message),
		KeepChild:        *keepChild,
		RepoRootOverride: strings.TrimSpace(*repo),
	})
	if *asJSON {
		code := writeCLIJSON(c.stdout, c.stderr, res)
		if err != nil {
			return 1
		}
		return code
	}
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	fmt.Fprintf(c.stdout, "merged child worktree -> %s (cleaned_up=%v)\n", res.NewHeadSHA, res.ChildCleanedUp)
	return 0
}

func (c cliDeps) worktreesDeleteCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("worktrees delete", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	worktreeID := fs.String("worktree", "", "worktree id (required)")
	confirmDirty := fs.Bool("confirm-dirty", false, "explicit human confirmation to delete dirty/unpushed worktree")
	deleteBranch := fs.Bool("delete-branch", false, "also delete local git branch")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.DeleteWorktree(ctx, appthreads.DeleteWorktreeRequest{
		ProjectID:        strings.TrimSpace(*projectID),
		WorktreeID:       strings.TrimSpace(*worktreeID),
		HumanConfirmed:   *confirmDirty,
		DeleteBranch:     *deleteBranch,
		RepoRootOverride: strings.TrimSpace(*repo),
	})
	if *asJSON {
		code := writeCLIJSON(c.stdout, c.stderr, res)
		if err != nil {
			return 1
		}
		return code
	}
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	fmt.Fprintf(c.stdout, "deleted worktree %s (detached_prs=%d)\n", *worktreeID, res.DetachedPRs)
	return 0
}

func (c cliDeps) worktreesReconcileCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("worktrees reconcile", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project id (required)")
	repo := fs.String("repo", "", "optional repository root override")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalThreadsService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	report, err := svc.ReconcileProjectWorktrees(ctx, strings.TrimSpace(*projectID), strings.TrimSpace(*repo))
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *asJSON {
		return writeCLIJSON(c.stdout, c.stderr, report)
	}
	fmt.Fprintf(c.stdout, "reconciled %s: checked=%d available=%d missing=%d conflict=%d\n", report.ProjectID, report.Checked, report.Available, report.Missing, report.Conflict)
	return 0
}

func writeCLIJSON(stdout, stderr interface{ Write([]byte) (int, error) }, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
