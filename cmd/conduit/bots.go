package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appprojects "github.com/MartinAndreev/conduit/internal/app/projects"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type catalogPathResolver struct {
	catalog appprojects.Service
}

func (r catalogPathResolver) ProjectCanonicalPath(ctx context.Context, projectID string) (string, bool, error) {
	cat, err := r.catalog.ReadCatalog(ctx)
	if err != nil && len(cat.Entries) == 0 {
		return "", false, err
	}
	for _, entry := range cat.Entries {
		if string(entry.Project.ID) == projectID {
			return entry.Project.CanonicalPath, true, nil
		}
	}
	return "", false, nil
}

// ListProjects leaves out the projects whose folder is gone.
func (r catalogPathResolver) ListProjects(ctx context.Context) ([]appchat.ProjectSummary, error) {
	cat, err := r.catalog.ReadCatalog(ctx)
	if err != nil && len(cat.Entries) == 0 {
		return nil, err
	}
	var list []appchat.ProjectSummary
	for _, entry := range cat.Entries {
		if entry.Directory.Kind == projects.Available {
			list = append(list, appchat.ProjectSummary{Name: entry.Project.Name, Path: entry.Project.CanonicalPath})
		}
	}
	return list, nil
}

func buildBotsService(dataDir string, store *turso.Store, resolver domainbots.ProjectPathResolver, publish func(kind string, payload any)) appbots.Service {
	svc := appbots.Service{
		Local:       botsinfra.NewLocalStore(dataDir),
		Repo:        botsinfra.RepoLoader{},
		Projects:    resolver,
		Redactor:    redaction.Policy{},
		PublishLive: publish,
	}
	if store != nil {
		svc.Trust = store.BotTrust()
		svc.History = store.BotMemoryHistory()
	}
	return svc
}

func (c cliDeps) botsCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit bots <list|show|skills|groups|trust|memory> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return c.botsListCommand(ctx, args[1:])
	case "show":
		return c.botsShowCommand(ctx, args[1:])
	case "skills":
		return c.botsSkillsCommand(ctx, args[1:])
	case "groups":
		return c.botsGroupsCommand(ctx, args[1:])
	case "trust":
		return c.botsTrustCommand(ctx, args[1:])
	case "memory":
		return c.botsMemoryCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported bots command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) openBotsService(ctx context.Context, dbPath, configPath string) (appbots.Service, *turso.Store, error) {
	home, err := c.homeDir()
	if err != nil {
		return appbots.Service{}, nil, fmt.Errorf("resolve home directory: %w", err)
	}
	cfg, err := c.loadOptionalConfig(configPath)
	if err != nil {
		return appbots.Service{}, nil, err
	}
	store, err := c.openStore(ctx, dbPath, cfg)
	if err != nil {
		return appbots.Service{}, nil, err
	}
	return buildBotsService(filepath.Join(home, ".conduit"), store, nil, nil), store, nil
}

func (c cliDeps) botsListCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("bots list", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id (defaults to resolved workspace path)")
	dbPath := fs.String("db", "", "Turso database path (defaults to ~/.conduit/conduit.db)")
	configPath := fs.String("config", "", "config.yaml path (defaults to ~/.conduit/config.yaml)")
	jsonOut := fs.Bool("json", false, "print machine-readable JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ws, pid, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	list, err := svc.ListBots(ctx, appbots.ProjectRef{ProjectID: pid, RepoRoot: ws})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *jsonOut {
		_ = json.NewEncoder(c.stdout).Encode(map[string]any{"bots": list})
		return 0
	}
	for _, b := range list {
		fmt.Fprintf(c.stdout, "%-14s role=%-10s source=%-7s trust=%-20s writable=%v\n",
			b.Handle, b.Role, b.PrimarySource, b.Trust.Kind, b.WorkspaceWritable)
	}
	return 0
}

func (c cliDeps) botsShowCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("bots show", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	botID := fs.String("bot", "", "bot id (e.g. @coder)")
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id")
	dbPath := fs.String("db", "", "Turso database path")
	configPath := fs.String("config", "", "config.yaml path")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	target := strings.TrimSpace(*botID)
	if target == "" && fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if target == "" {
		fmt.Fprintln(c.stderr, "bots show requires --bot <id>")
		return 2
	}
	ws, pid, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	bot, err := svc.GetBot(ctx, target, appbots.ProjectRef{ProjectID: pid, RepoRoot: ws})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	_ = json.NewEncoder(c.stdout).Encode(bot)
	return 0
}

func (c cliDeps) botsSkillsCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("bots skills", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id")
	dbPath := fs.String("db", "", "Turso database path")
	configPath := fs.String("config", "", "config.yaml path")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ws, pid, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	list, err := svc.ListSkills(ctx, appbots.ProjectRef{ProjectID: pid, RepoRoot: ws})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *jsonOut {
		_ = json.NewEncoder(c.stdout).Encode(map[string]any{"skills": list})
		return 0
	}
	for _, sk := range list {
		fmt.Fprintf(c.stdout, "%-24s %-22s source=%-7s %s\n", sk.SlashCommand, sk.ID, sk.Source, sk.Description)
	}
	return 0
}

func (c cliDeps) botsGroupsCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("bots groups", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id")
	dbPath := fs.String("db", "", "Turso database path")
	configPath := fs.String("config", "", "config.yaml path")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ws, pid, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	list, err := svc.ListGroups(ctx, appbots.ProjectRef{ProjectID: pid, RepoRoot: ws})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *jsonOut {
		_ = json.NewEncoder(c.stdout).Encode(map[string]any{"groups": list})
		return 0
	}
	for _, g := range list {
		members := make([]string, len(g.Members))
		for i, m := range g.Members {
			members[i] = m.Handle()
		}
		fmt.Fprintf(c.stdout, "%-18s source=%-7s members=%s\n", g.ID.Handle(), g.Source, strings.Join(members, ","))
	}
	return 0
}

func (c cliDeps) botsTrustCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit bots trust <status|approve|revoke> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	action := args[0]
	fs := flag.NewFlagSet("bots trust "+action, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id")
	dbPath := fs.String("db", "", "Turso database path")
	configPath := fs.String("config", "", "config.yaml path")
	manifestHash := fs.String("manifest-hash", "", "exact .conduit/ manifest hash to approve")
	allowWrite := fs.Bool("allow-write", false, "grant write capabilities and writable workspace")
	allowShell := fs.Bool("allow-shell", false, "grant terminal.exec shell capability")
	allowTriggers := fs.Bool("allow-auto-triggers", false, "grant auto-triggers declared in .conduit/")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ws, pid, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	ref := appbots.ProjectRef{ProjectID: pid, RepoRoot: ws}
	var out appbots.RepoTrustInspection
	switch action {
	case "status":
		out, err = svc.InspectRepoTrust(ctx, ref)
	case "approve":
		hash := strings.TrimSpace(*manifestHash)
		if hash == "" {
			fmt.Fprintln(c.stderr, "bots trust approve requires --manifest-hash <sha256:...>")
			return 2
		}
		out, err = svc.ApproveRepoTrust(ctx, appbots.ApproveRepoTrustRequest{
			Project:           ref,
			ManifestHash:      hash,
			AllowWrite:        *allowWrite,
			AllowShell:        *allowShell,
			AllowAutoTriggers: *allowTriggers,
		})
	case "revoke":
		out, err = svc.RevokeRepoTrust(ctx, ref)
	default:
		fmt.Fprintf(c.stderr, "unsupported bots trust action: %s\n", action)
		return 2
	}
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	_ = json.NewEncoder(c.stdout).Encode(out)
	return 0
}

func (c cliDeps) botsMemoryCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit bots memory <get|history|rollback> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	action := args[0]
	fs := flag.NewFlagSet("bots memory "+action, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	botID := fs.String("bot", "", "bot id (required)")
	scope := fs.String("scope", "global", "memory scope: global or project")
	projectID := fs.String("project", "", "project id (required when --scope project)")
	targetVersion := fs.Int64("version", 0, "target version for rollback")
	limit := fs.Int("limit", 25, "history limit")
	dbPath := fs.String("db", "", "Turso database path")
	configPath := fs.String("config", "", "config.yaml path")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*botID) == "" {
		fmt.Fprintln(c.stderr, "bots memory requires --bot <id>")
		return 2
	}
	svc, store, err := c.openBotsService(ctx, *dbPath, *configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	memScope := domainbots.MemoryScope(strings.TrimSpace(*scope))
	switch action {
	case "get":
		doc, err := svc.ReadBotMemory(ctx, *botID, memScope, *projectID)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		_ = json.NewEncoder(c.stdout).Encode(doc)
		return 0
	case "history":
		revs, err := svc.ListBotMemoryHistory(ctx, *botID, memScope, *projectID, *limit)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		_ = json.NewEncoder(c.stdout).Encode(map[string]any{"revisions": revs})
		return 0
	case "rollback":
		res, err := svc.RollbackBotMemory(ctx, appbots.RollbackBotMemoryRequest{
			BotID:         *botID,
			Scope:         memScope,
			ProjectID:     *projectID,
			TargetVersion: *targetVersion,
		})
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		_ = json.NewEncoder(c.stdout).Encode(res)
		return 0
	default:
		fmt.Fprintf(c.stderr, "unsupported bots memory action: %s\n", action)
		return 2
	}
}
