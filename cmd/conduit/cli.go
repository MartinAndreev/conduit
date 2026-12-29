package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type cliDeps struct {
	stdout          io.Writer
	stderr          io.Writer
	homeDir         func() (string, error)
	stdin           io.Reader
	interactive     func() bool
	resolveProvider func(id configuration.HarnessID, cfg configuration.Config, opts registry.Options) (provider.Provider, error)
}

func defaultCLI() cliDeps {
	return cliDeps{
		stdout:      os.Stdout,
		stderr:      os.Stderr,
		homeDir:     os.UserHomeDir,
		stdin:       os.Stdin,
		interactive: stdinIsTerminal,
		resolveProvider: func(id configuration.HarnessID, cfg configuration.Config, opts registry.Options) (provider.Provider, error) {
			return registry.Factory{Options: opts}.Resolve(id, cfg)
		},
	}
}

func (c cliDeps) dispatch(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "run":
		return c.runCommand(ctx, args[1:])
	case "bots":
		return c.botsCommand(ctx, args[1:])
	case "chat":
		return c.chatCommand(ctx, args[1:])
	case "approvals":
		return c.approvalsCommand(ctx, args[1:])
	case "notifications":
		return c.notificationsCommand(ctx, args[1:])
	case "assistant":
		return c.assistantCommand(ctx, args[1:])
	case "threads":
		return c.threadsCommand(ctx, args[1:])
	case "worktrees":
		return c.worktreesCommand(ctx, args[1:])
	case "memory":
		return c.memoryCommand(ctx, args[1:])
	case "plugin":
		return c.pluginCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) memoryCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit memory <preview|audit> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "preview":
		return c.memoryPreviewCommand(ctx, args[1:])
	case "audit":
		return c.memoryAuditCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported memory command: %s\n", args[0])
		return 2
	}
}

type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }
func (f *stringListFlag) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("value must not be empty")
	}
	*f = append(*f, value)
	return nil
}

func (c cliDeps) runCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	harness := fs.String("harness", "", "harness id: codex, opencode, claude, fx, antigravity (required)")
	model := fs.String("model", "", "model id (required; no automatic fallback)")
	providerID := fs.String("provider", "", "inference provider id (required by opencode)")
	variant := fs.String("variant", "", "optional model variant / reasoning level")
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id (defaults to resolved workspace path)")
	dbPath := fs.String("db", "", "Turso database path (defaults to ~/.conduit/conduit.db)")
	configPath := fs.String("config", "", "config.yaml path (defaults to ~/.conduit/config.yaml)")
	prompt := fs.String("prompt", "", "instruction text for the turn")
	promptFile := fs.String("prompt-file", "", "file containing instruction text")
	query := fs.String("query", "", "project memory search query")
	var recordIDs stringListFlag
	fs.Var(&recordIDs, "record", "explicit project memory record id (repeatable)")
	noMemory := fs.Bool("no-memory", false, "disable project memory composition")
	noProposals := fs.Bool("no-proposals", false, "do not extract conduit-memory proposals from the report")
	readOnly := fs.Bool("read-only", false, "open workspace in read-only sandbox (currently supported: codex)")
	enableMCP := fs.Bool("mcp", false, "expose capability-scoped Conduit MCP server to the harness session")
	mcpRole := fs.String("role", string(domainmcp.RoleCoder), "bot role for MCP capability policy: "+supportedRoleNames())
	mcpThread := fs.String("thread", "", "thread id for MCP thread-scoped tools (optional; defaults to cli-thread-<workspace>)")
	mcpBot := fs.String("bot", "", "bot id for MCP attribution (defaults to @<role>)")
	timeout := fs.Duration("timeout", 10*time.Minute, "execution timeout")
	jsonOut := fs.Bool("json", false, "print machine-readable JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(c.stderr, "unexpected positional argument: %s\n", fs.Arg(0))
		return 2
	}

	if strings.TrimSpace(*harness) == "" || strings.TrimSpace(*model) == "" {
		fmt.Fprintln(c.stderr, "run requires --harness and --model (no automatic fallback)")
		return 2
	}
	instruction, err := loadPrompt(*prompt, *promptFile)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 2
	}
	resolvedWorkspace, resolvedProject, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	cfg, err := c.loadOptionalConfig(*configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	prov, err := c.resolveProvider(configuration.HarnessID(strings.TrimSpace(*harness)), cfg, registry.Options{
		ReadOnly: *readOnly,
		Variant:  strings.TrimSpace(*variant),
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 2
	}
	store, err := c.openStore(ctx, *dbPath, cfg)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	runCtx := ctx
	if *timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}

	runner, err := buildRunner(store)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	var botsSvcPtr *appbots.Service
	if home, herr := c.homeDir(); herr == nil && strings.TrimSpace(home) != "" {
		bs := buildBotsService(filepath.Join(home, ".conduit"), store, nil, nil)
		botsSvcPtr = &bs
		runner.Bots = bs
	}
	if *enableMCP {
		role := domainmcp.Role(strings.TrimSpace(*mcpRole))
		if !domainmcp.ValidRole(role) {
			fmt.Fprintf(c.stderr, "invalid --role %q\n", *mcpRole)
			return 2
		}
		home, herr := c.homeDir()
		if herr != nil {
			fmt.Fprintf(c.stderr, "resolve home dir for mcp runtime: %v\n", herr)
			return 1
		}
		execPath, eerr := os.Executable()
		if eerr != nil {
			fmt.Fprintf(c.stderr, "resolve conduit executable for mcp-bridge: %v\n", eerr)
			return 1
		}
		mcpRT, merr := buildCLIMCPRuntime(home, resolvedWorkspace, c.homeDir, store, botsSvcPtr)
		if merr != nil {
			fmt.Fprintf(c.stderr, "initialize mcp runtime: %v\n", merr)
			return 1
		}
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = mcpRT.Shutdown(shutCtx)
			cancel()
		}()
		runner.MCPRuntime = mcpRT
		runner.MCPBridgeBinary = execPath
	}
	memMode := appexec.MemoryModeCompose
	if *noMemory {
		memMode = appexec.MemoryModeNone
	}
	threadID := strings.TrimSpace(*mcpThread)
	if *enableMCP && threadID == "" {
		threadID = "cli-thread-" + filepath.Base(resolvedWorkspace)
	}
	res, runErr := runner.RunTurn(runCtx, prov, appexec.RunTurnRequest{
		ProjectID:       resolvedProject,
		WorkspaceDir:    resolvedWorkspace,
		ReadOnly:        *readOnly,
		Model:           provider.ModelSelection{ProviderID: *providerID, ModelID: *model, Variant: *variant},
		Parts:           []provider.InputPart{{Kind: provider.InputInstruction, Text: instruction}},
		Memory:          appexec.MemoryOptions{Mode: memMode, WorkspaceDir: resolvedWorkspace, ExplicitRecordIDs: recordIDs, Query: *query},
		RecordProposals: !*noProposals,
		ThreadID:        threadID,
		BotID:           strings.TrimSpace(*mcpBot),
		Role:            domainmcp.Role(strings.TrimSpace(*mcpRole)),
		EnableMCP:       *enableMCP,
		RunTimeout:      *timeout,
	})
	if encErr := c.renderRunOutput(res, runErr, *jsonOut); encErr != nil {
		fmt.Fprintf(c.stderr, "write output: %v\n", encErr)
		return 1
	}
	if runErr != nil || res.Dispatch.Kind != appexec.ResultDispatched || !res.Report.Complete() ||
		res.ProposalsErr != nil || res.JournalIncomplete || res.Cleanup.Err != nil {
		return 1
	}
	return 0
}

func (c cliDeps) memoryPreviewCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("memory preview", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id (defaults to resolved workspace path)")
	attemptID := fs.String("attempt", "", "optional attempt id for attempt-scoped memory")
	dbPath := fs.String("db", "", "Turso database path (defaults to ~/.conduit/conduit.db)")
	configPath := fs.String("config", "", "config.yaml path (defaults to ~/.conduit/config.yaml)")
	query := fs.String("query", "", "project memory search query")
	prompt := fs.String("prompt", "", "planned instruction text (counted in mandatory budget)")
	var recordIDs stringListFlag
	fs.Var(&recordIDs, "record", "explicit project memory record id (repeatable)")
	modelLimit := fs.Int64("model-limit", 0, "optional known model token limit")
	historyTokens := fs.Int64("history-tokens", 0, "optional accumulated history tokens")
	jsonOut := fs.Bool("json", false, "print machine-readable JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(c.stderr, "unexpected positional argument: %s\n", fs.Arg(0))
		return 2
	}

	resolvedWorkspace, resolvedProject, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	cfg, err := c.loadOptionalConfig(*configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	store, err := c.openStore(ctx, *dbPath, cfg)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	composer, err := compose.New(store.MemoryReader(), memoryinfra.NewWorkspaceSnapshots(nil), redaction.Policy{})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	var parts []provider.InputPart
	if *prompt != "" {
		parts = append(parts, provider.InputPart{Kind: provider.InputInstruction, Text: *prompt})
	}
	svc := appexec.Service{Composer: composer}
	res, err := svc.PreviewContext(ctx, provider.CapabilitySnapshot{}, appexec.PreviewRequest{
		ProjectID:         resolvedProject,
		AttemptID:         *attemptID,
		WorkspaceDir:      resolvedWorkspace,
		ExplicitRecordIDs: recordIDs,
		Query:             *query,
		Parts:             parts,
		Budget: appexec.BudgetInput{
			ModelLimitKnown: *modelLimit > 0,
			ModelLimit:      *modelLimit,
			HistoryTokens:   *historyTokens,
		},
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if *jsonOut {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"kind":                   res.Composition.Kind,
			"reason":                 res.Composition.Reason,
			"tokens":                 res.Composition.Tokens,
			"memory_budget":          res.Composition.MemoryBudget,
			"native_reserve_applied": res.NativeReserveApplied,
			"protected_paths":        res.NativeContext.ProtectedPathsState(),
			"items":                  res.Composition.Items,
			"exclusions":             res.Composition.Exclusions,
			"text":                   res.Composition.Part.Text,
		}); err != nil {
			fmt.Fprintf(c.stderr, "write output: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(c.stdout, "kind=%s tokens=%d items=%d exclusions=%d native_reserve=%t protected_paths=%s\n",
			res.Composition.Kind, res.Composition.Tokens, len(res.Composition.Items), len(res.Composition.Exclusions),
			res.NativeReserveApplied, res.NativeContext.ProtectedPathsState())
		if res.Composition.Part.Text != "" {
			fmt.Fprintln(c.stdout, "---")
			fmt.Fprint(c.stdout, res.Composition.Part.Text)
		}
	}
	if res.Composition.Kind != compose.Composed && res.Composition.Kind != compose.ComposedEmpty {
		return 1
	}
	return 0
}

func (c cliDeps) memoryAuditCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("memory audit", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	harness := fs.String("harness", "", "read-only capable harness id (required; currently supported: codex)")
	model := fs.String("model", "", "model id (required; no automatic fallback)")
	providerID := fs.String("provider", "", "optional inference provider id")
	variant := fs.String("variant", "", "optional model variant / reasoning level")
	workspace := fs.String("workspace", ".", "workspace directory path")
	projectID := fs.String("project", "", "project id (defaults to resolved workspace path)")
	dbPath := fs.String("db", "", "Turso database path (defaults to ~/.conduit/conduit.db)")
	configPath := fs.String("config", "", "config.yaml path (defaults to ~/.conduit/config.yaml)")
	limit := fs.Int("limit", audit.MaxAuditPageSize, "maximum records to audit in one page (1..100)")
	reviewer := fs.String("reviewer", "", "optional reviewer name for recorded agent opinions")
	timeout := fs.Duration("timeout", 10*time.Minute, "audit execution timeout")
	jsonOut := fs.Bool("json", false, "print machine-readable JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(c.stderr, "unexpected positional argument: %s\n", fs.Arg(0))
		return 2
	}

	if strings.TrimSpace(*harness) == "" || strings.TrimSpace(*model) == "" {
		fmt.Fprintln(c.stderr, "memory audit requires --harness and --model (no automatic fallback)")
		return 2
	}
	if *limit < 1 || *limit > audit.MaxAuditPageSize {
		fmt.Fprintf(c.stderr, "memory audit --limit must be between 1 and %d\n", audit.MaxAuditPageSize)
		return 2
	}
	resolvedWorkspace, resolvedProject, err := resolveWorkspaceAndProject(*workspace, *projectID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	cfg, err := c.loadOptionalConfig(*configPath)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	prov, err := c.resolveProvider(configuration.HarnessID(strings.TrimSpace(*harness)), cfg, registry.Options{
		ReadOnly: true,
		Variant:  strings.TrimSpace(*variant),
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 2
	}
	store, err := c.openStore(ctx, *dbPath, cfg)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	runCtx := ctx
	if *timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}

	runner, err := buildRunner(store)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	res, auditErr := runner.RunMemoryAudit(runCtx, prov, appexec.RunMemoryAuditRequest{
		ProjectID:    resolvedProject,
		WorkspaceDir: resolvedWorkspace,
		Model:        provider.ModelSelection{ProviderID: *providerID, ModelID: *model, Variant: *variant},
		Limit:        *limit,
		Reviewer:     *reviewer,
	})
	if *jsonOut {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"kind":                 res.Kind,
			"reason":               res.Reason,
			"audited_records":      len(res.Material.Items),
			"has_more":             res.Material.Next.RecordID != "",
			"recorded_suggestions": len(res.Suggestions.Recorded),
			"dropped_suggestions":  res.Suggestions.Extraction.Dropped,
			"report_kind":          res.Run.Report.Kind,
			"journal_incomplete":   res.Run.JournalIncomplete,
			"journal_error":        errString(res.Run.JournalErr),
			"cleanup_error":        errString(res.Run.Cleanup.Err),
			"error":                errString(auditErr),
		}); err != nil {
			fmt.Fprintf(c.stderr, "write output: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(c.stdout, "audit kind=%s audited_records=%d suggestions_recorded=%d has_more=%t journal_incomplete=%t\n",
			res.Kind, len(res.Material.Items), len(res.Suggestions.Recorded), res.Material.Next.RecordID != "", res.Run.JournalIncomplete)
		if res.Kind == appexec.AuditCompleted {
			fmt.Fprintln(c.stdout, "Suggestions are recorded as agent opinions only; human confirmation is required before archiving or deleting any record.")
		}
		if res.Run.JournalErr != nil {
			fmt.Fprintf(c.stderr, "journal error: %v\n", res.Run.JournalErr)
		}
		if res.Run.Cleanup.Err != nil {
			fmt.Fprintf(c.stderr, "cleanup error: %v\n", res.Run.Cleanup.Err)
		}
		if auditErr != nil {
			fmt.Fprintf(c.stderr, "audit error: %v\n", auditErr)
		}
	}
	if auditErr != nil || (res.Kind != appexec.AuditCompleted && res.Kind != appexec.AuditEmpty) ||
		res.Run.JournalIncomplete || res.Run.Cleanup.Err != nil {
		return 1
	}
	return 0
}

func (c cliDeps) renderRunOutput(res appexec.RunTurnResult, runErr error, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"session_id":         res.SessionID,
			"run_id":             res.Assignment.RunID,
			"intent_id":          res.IntentID,
			"dispatch_kind":      res.Dispatch.Kind,
			"dispatch_reason":    res.Dispatch.Reason,
			"report_kind":        res.Report.Kind,
			"report_reason":      res.Report.Reason,
			"report_text":        res.Report.Text,
			"event_count":        res.EventCount,
			"journal_incomplete": res.JournalIncomplete,
			"journal_error":      errString(res.JournalErr),
			"proposals_recorded": res.ProposalsRecorded,
			"proposals_skipped":  res.ProposalsSkipped,
			"proposals_count":    len(res.Proposals.Recorded),
			"proposals_error":    errString(res.ProposalsErr),
			"protected_paths":    res.Capabilities.NativeContext.ProtectedPathsState(),
			"cleanup_attempted":  res.Cleanup.Attempted,
			"resources_released": res.Cleanup.Result.ResourcesReleased,
			"cleanup_error":      errString(res.Cleanup.Err),
			"error":              errString(runErr),
		})
	}
	if res.Report.Text != "" {
		fmt.Fprintln(c.stdout, res.Report.Text)
	}
	fmt.Fprintf(c.stderr, "session=%s dispatch=%s report=%s events=%d journal_incomplete=%t proposals=%d cleanup_released=%t\n",
		res.SessionID, res.Dispatch.Kind, res.Report.Kind, res.EventCount, res.JournalIncomplete, len(res.Proposals.Recorded), res.Cleanup.Result.ResourcesReleased)
	if res.ProposalsSkipped != "" {
		fmt.Fprintf(c.stderr, "proposals skipped: %s\n", res.ProposalsSkipped)
	}
	if res.ProposalsErr != nil {
		fmt.Fprintf(c.stderr, "proposals error: %v\n", res.ProposalsErr)
	}
	if res.JournalErr != nil {
		fmt.Fprintf(c.stderr, "journal error: %v\n", res.JournalErr)
	}
	if res.Cleanup.Err != nil {
		fmt.Fprintf(c.stderr, "cleanup error: %v\n", res.Cleanup.Err)
	}
	if runErr != nil {
		fmt.Fprintf(c.stderr, "run error: %v\n", runErr)
	}
	return nil
}

func buildRunner(store *turso.Store) (appexec.Runner, error) {
	snapshots := memoryinfra.NewWorkspaceSnapshots(nil)
	composer, err := compose.New(store.MemoryReader(), snapshots, redaction.Policy{})
	if err != nil {
		return appexec.Runner{}, err
	}
	recSvc := records.Service{Store: store.MemoryRecords(), Snapshot: snapshots}
	return appexec.Runner{
		Dispatch: appexec.Service{
			Composer:   composer,
			Dispatcher: dispatch.Service{Store: store.Dispatch()},
			Intents:    store,
		},
		Persistence: store,
		Sessions:    store.Sessions(),
		Events:      store.Events(),
		Telemetry:   store.Telemetry(),
		Proposals: proposals.Service{
			Records:    recSvc,
			Normalizer: store.SearchNormalizer(),
			Queue:      store.ProposalQueue(),
		},
		Audit: audit.Service{
			Records:       recSvc,
			Deletion:      deletion.Service{Store: store.MemoryDeletion()},
			Material:      store.AuditMaterial(),
			Suggestions:   store.AuditSuggestions(),
			Confirmations: store.SuggestionConfirmations(),
		},
	}, nil
}

func loadPrompt(prompt, promptFile string) (string, error) {
	if prompt != "" && promptFile != "" {
		return "", errors.New("specify either --prompt or --prompt-file, not both")
	}
	if promptFile != "" {
		raw, err := os.ReadFile(promptFile)
		if err != nil {
			return "", fmt.Errorf("read prompt file: %w", err)
		}
		prompt = string(raw)
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("run requires --prompt or --prompt-file")
	}
	return prompt, nil
}

func resolveWorkspaceAndProject(workspace, projectID string) (string, string, error) {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("workspace is not an accessible directory: %s", workspace)
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = abs
	}
	return abs, projectID, nil
}

func (c cliDeps) loadOptionalConfig(explicitPath string) (configuration.Config, error) {
	path := explicitPath
	if path == "" {
		home, err := c.homeDir()
		if err != nil {
			return configuration.Config{}, nil
		}
		path = filepath.Join(home, ".conduit", "config.yaml")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && explicitPath == "" {
		return configuration.Config{}, nil
	}
	if err != nil {
		return configuration.Config{}, fmt.Errorf("read configuration: %w", err)
	}
	cfg, err := configuration.Decode(data)
	if err != nil {
		return configuration.Config{}, fmt.Errorf("decode configuration: %w", err)
	}
	return cfg, nil
}

func (c cliDeps) openStore(ctx context.Context, explicitPath string, cfg configuration.Config) (*turso.Store, error) {
	path := explicitPath
	if path == "" {
		home, err := c.homeDir()
		if err != nil || !filepath.IsAbs(home) {
			return nil, errors.New("cannot resolve ~/.conduit/conduit.db; pass --db explicitly")
		}
		dir := filepath.Join(home, ".conduit")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create conduit storage directory: %w", err)
		}
		path = filepath.Join(dir, "conduit.db")
	}
	return turso.OpenWithOptions(ctx, path, turso.Options{MultiprocessWAL: cfg.MultiprocessWAL()})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
