package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appautomations "github.com/MartinAndreev/conduit/internal/app/automations"
	appawake "github.com/MartinAndreev/conduit/internal/app/awake"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	applsp "github.com/MartinAndreev/conduit/internal/app/lsp"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	"github.com/MartinAndreev/conduit/internal/app/pluginbridge"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	apppullrequests "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	appresources "github.com/MartinAndreev/conduit/internal/app/resources"
	appretention "github.com/MartinAndreev/conduit/internal/app/retention"
	appschedules "github.com/MartinAndreev/conduit/internal/app/schedules"
	"github.com/MartinAndreev/conduit/internal/app/startup"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	workspacequeries "github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainautomations "github.com/MartinAndreev/conduit/internal/automations"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domaincredentials "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/githostinfra"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	domainmemory "github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	domainplugins "github.com/MartinAndreev/conduit/internal/plugins"
	domainprojects "github.com/MartinAndreev/conduit/internal/projects"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	"github.com/MartinAndreev/conduit/internal/pminfra"
	"github.com/MartinAndreev/conduit/internal/presentation/gui/views"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/startupinfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

type dataDirLocker struct {
	paths lock.Paths
}

type terminalProjectResolver struct {
	resolver catalogPathResolver
}

func (r terminalProjectResolver) ResolveProjectPath(ctx context.Context, projectID string) (string, error) {
	p, ok, err := r.resolver.ProjectCanonicalPath(ctx, projectID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", os.ErrNotExist
	}
	return p, nil
}

func (r terminalProjectResolver) ResolveProjectRoot(ctx context.Context, projectID string) (string, error) {
	return r.ResolveProjectPath(ctx, projectID)
}

type prRemoteDetectorAdapter struct {
	inner githostinfra.GitRemoteDetector
}

func (a prRemoteDetectorAdapter) DetectRemote(ctx context.Context, repoRoot string) (apppullrequests.DetectedRemote, error) {
	info, err := a.inner.DetectRemote(ctx, repoRoot)
	if err != nil {
		return apppullrequests.DetectedRemote{}, err
	}
	return apppullrequests.DetectedRemote{
		PluginID:     info.PluginID,
		ProviderName: info.ProviderName,
		Host:         info.Host,
		Repo:         info.Repo,
	}, nil
}

func (a prRemoteDetectorAdapter) CurrentBranch(ctx context.Context, repoRoot string) (string, error) {
	return a.inner.CurrentBranch(ctx, repoRoot)
}

func (a prRemoteDetectorAdapter) DefaultBaseBranch(ctx context.Context, repoRoot string) string {
	return a.inner.DefaultBaseBranch(ctx, repoRoot)
}

func (a prRemoteDetectorAdapter) PushBranch(ctx context.Context, repoRoot, branch string) error {
	return a.inner.PushBranch(ctx, repoRoot, branch)
}

func (a prRemoteDetectorAdapter) PRDiffContext(ctx context.Context, repoRoot, baseBranch, headBranch string) (apppullrequests.PRDiffSummary, error) {
	d, err := a.inner.PRDiffContext(ctx, repoRoot, baseBranch, headBranch)
	if err != nil {
		return apppullrequests.PRDiffSummary{}, err
	}
	return apppullrequests.PRDiffSummary{
		BaseRef:    d.BaseRef,
		HeadRef:    d.HeadRef,
		Commits:    d.Commits,
		DiffStat:   d.DiffStat,
		DiffPatch:  d.DiffPatch,
		StatusHint: d.StatusHint,
	}, nil
}

type chatAssistantDraftGenerator struct {
	chat *appchat.Service
}

func (g chatAssistantDraftGenerator) GenerateText(ctx context.Context, projectID, prompt string) (string, string, error) {
	text, modelID, _, err := g.chat.RunAssistantPrompt(ctx, projectID, prompt, 45*time.Second)
	return text, modelID, err
}

type projectAutoApproveAdapter struct {
	store *projects.SettingsStore
}

func (a projectAutoApproveAdapter) CheckAutoApprove(projectID, botID, scopeKind, resource string) (bool, string) {
	if a.store == nil {
		return false, ""
	}
	cfg := a.store.Get(projectID)
	m := domainprojects.MatchAutoApproveRule(cfg.AutoApproveRules, botID, scopeKind, resource)
	if !m.Matched {
		return false, ""
	}
	return true, m.Rule.Pattern
}

type daemonMemoryDistillStore struct {
	store    *turso.Store
	projects catalogPathResolver
	snapshot compose.SnapshotReader
}

func (d daemonMemoryDistillStore) ListProjectMemorySummaries(ctx context.Context, projectID string) ([]string, error) {
	if d.store == nil || strings.TrimSpace(projectID) == "" {
		return nil, nil
	}
	var out []string
	if res, err := d.store.MemoryReader().SearchRecords(ctx, compose.SearchQuery{
		ProjectID: projectID,
		ScanLimit: 60,
	}); err == nil {
		for _, h := range res.Hits {
			if !h.Candidate.ContentDeleted && strings.TrimSpace(h.Candidate.Version.Content) != "" {
				out = append(out, h.Candidate.Version.Content)
			}
		}
	}
	propSvc := proposals.Service{Queue: d.store.ProposalQueue()}
	if q, err := propSvc.ReviewQueue(ctx, proposals.QueueRequest{
		ProjectID: projectID,
		Limit:     40,
	}); err == nil {
		for _, e := range q.Entries {
			if strings.TrimSpace(e.Item.Content) != "" {
				out = append(out, e.Item.Content)
			}
		}
	}
	return out, nil
}

func (d daemonMemoryDistillStore) RecordDistilledProposals(ctx context.Context, projectID, threadID, author string, items []appchat.MemoryDistillProposal) (int, int, error) {
	if d.store == nil || len(items) == 0 {
		return 0, 0, nil
	}
	repoRoot, ok, _ := d.projects.ProjectCanonicalPath(ctx, projectID)
	baseCommit := "HEAD"
	if ok && strings.TrimSpace(repoRoot) != "" {
		gitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if out, err := exec.CommandContext(gitCtx, "git", "-C", repoRoot, "rev-parse", "HEAD").Output(); err == nil {
			if sha := strings.TrimSpace(string(out)); sha != "" {
				baseCommit = sha
			}
		}
		cancel()
	}
	var randBytes [6]byte
	_, _ = rand.Read(randBytes[:])
	attemptID := "distill-" + hex.EncodeToString(randBytes[:])
	runID := "distill-" + strings.TrimSpace(threadID)
	if runID == "distill-" {
		runID = attemptID
	}
	recSvc := records.Service{Store: d.store.MemoryRecords(), Snapshot: d.snapshot}
	now := time.Now().UTC()
	created := 0
	skipped := 0
	for _, item := range items {
		var sources []domainmemory.RecordSource
		if fp := strings.TrimSpace(item.FilePath); fp != "" {
			if d.snapshot != nil && ok && repoRoot != "" {
				if obs, err := d.snapshot.ObserveFiles(ctx, compose.SnapshotRef(repoRoot), []string{fp}); err == nil && len(obs) == 1 && domainmemory.ValidBlobHash(obs[0].Hash) {
					sources = append(sources, domainmemory.RecordSource{
						Kind:     domainmemory.SourceFile,
						Path:     fp,
						BlobHash: obs[0].Hash,
					})
				} else {
					sources = append(sources, domainmemory.RecordSource{
						Kind: domainmemory.SourceSpec,
						Ref:  fp,
					})
				}
			} else {
				sources = append(sources, domainmemory.RecordSource{
					Kind: domainmemory.SourceSpec,
					Ref:  fp,
				})
			}
		}
		res, err := recSvc.CreateRecord(ctx, records.CreateRequest{
			Producer: domainmemory.ProducerAgentProposal,
			Actor:    domainmemory.ActorSystem,
			Author:   author,
			Category: domainmemory.RecordCategory(item.Category),
			Content:  item.Content,
			Scope: domainmemory.Scope{
				ProjectID:  projectID,
				Visibility: domainmemory.VisibilityAttempt,
				Origin:     domainmemory.OriginAttempt,
				RunID:      runID,
				AttemptID:  attemptID,
				BaseCommit: baseCommit,
			},
			Sources: sources,
			Now:     now,
		})
		if err != nil {
			return created, skipped, err
		}
		if res.Kind == domainmemory.CreationAllowed {
			created++
		} else {
			skipped++
		}
	}
	return created, skipped, nil
}

type daemonMemoryAuditTrigger struct {
	runner     appexec.Runner
	bots       appbots.Service
	loadConfig func(ctx context.Context) (configuration.Config, error)
}

func (t daemonMemoryAuditTrigger) TriggerMemoryAudit(ctx context.Context, projectID, workspaceDir string) (string, error) {
	ref := appbots.ProjectRef{ProjectID: projectID, RepoRoot: workspaceDir}
	var profile domainbots.EffectiveBotProfile
	if p, err := t.bots.GetBot(ctx, "assistant", ref); err == nil && p.Enabled && p.Mapping.Kind == domainbots.MappingResolved {
		profile = p
	} else if listed, err := t.bots.ListBots(ctx, ref); err == nil {
		for _, b := range listed {
			if b.Enabled && b.Mapping.Kind == domainbots.MappingResolved {
				profile = b
				break
			}
		}
	}
	if profile.ID == "" || profile.Mapping.Kind != domainbots.MappingResolved {
		return "", errors.New("no enabled bot with a resolved harness/model is configured for /audit-memory")
	}
	cfg := configuration.Config{}
	if t.loadConfig != nil {
		if loaded, err := t.loadConfig(ctx); err == nil {
			cfg = loaded
		}
	}
	prov, err := (registry.Factory{
		Options: registry.Options{
			ReadOnly: true,
			Variant:  profile.Mapping.Target.Variant,
		},
	}).Resolve(profile.Mapping.Target.HarnessID, cfg)
	if err != nil {
		return "", fmt.Errorf("create harness for memory audit: %w", err)
	}
	auditCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := t.runner.RunMemoryAudit(auditCtx, prov, appexec.RunMemoryAuditRequest{
		ProjectID:    projectID,
		WorkspaceDir: workspaceDir,
		Model: provider.ModelSelection{
			ProviderID: profile.Mapping.Target.ProviderID,
			ModelID:    profile.Mapping.Target.ModelID,
			Variant:    profile.Mapping.Target.Variant,
		},
		Reviewer: string(profile.ID),
	})
	if err != nil {
		return "", err
	}
	switch res.Kind {
	case appexec.AuditEmpty:
		return "Memory audit complete: no active project memory records to audit yet.", nil
	case appexec.AuditCompleted:
		return fmt.Sprintf(
			"Memory audit complete (%d record(s) reviewed, %d suggestion(s) queued in Memory → Suggestions for human confirmation).",
			len(res.Material.Items), len(res.Suggestions.Recorded),
		), nil
	default:
		reason := strings.TrimSpace(res.Reason)
		if reason == "" {
			reason = string(res.Kind)
		}
		return fmt.Sprintf("Memory audit finished with status %s (%s).", res.Kind, reason), nil
	}
}

func (l dataDirLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

// offerOwnCommand lets agents and terminals run `conduit` also when only the app
// is installed. A conduit that the user already has in PATH comes first.
func offerOwnCommand() {
	if self, err := os.Executable(); err == nil {
		addToPath(filepath.Dir(self))
	}
}

// findUserPrograms adds the folder where Claude Code installs itself. On Windows its
// installer leaves that to the user. Elsewhere the login shell of the user has it.
func findUserPrograms() {
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "windows" {
		addToPath(filepath.Join(home, ".local", "bin"))
	}
}

func addToPath(folder string) {
	_ = os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+folder)
}

func runDaemonCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("conduit daemon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	homeOverride := fs.String("home", "", "override user home directory (uses <home>/.conduit)")
	listenAddr := fs.String("listen", appdaemon.DefaultListenAddr, "loopback HTTP/WS bind address")
	shutdownTimeout := fs.Duration("shutdown-timeout", appdaemon.DefaultShutdownTimeout, "bounded graceful shutdown timeout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Conduit — headless local daemon")
		fmt.Fprintln(stderr, "Usage: conduit daemon [--home PATH] [--listen ADDR] [--shutdown-timeout DURATION]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "unsupported daemon argument: %s\n", fs.Arg(0))
		return 2
	}

	findUserPrograms()
	offerOwnCommand()

	var homeFn func() (string, error)
	if *homeOverride != "" {
		override := *homeOverride
		homeFn = func() (string, error) { return override, nil }
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	paths, err := lock.ResolvePaths(sigCtx, homeFn)
	if err != nil {
		fmt.Fprintf(stderr, "resolve daemon paths: %v\n", err)
		return 1
	}
	if logCloser := initDaemonLogger(paths.DataDir, stderr); logCloser != nil {
		defer func() { _ = logCloser.Close() }()
	}
	slog.Info("starting conduit daemon", "data_dir", paths.DataDir, "listen", *listenAddr)
	catalogPath, err := projectinfra.ResolveCatalogPath(sigCtx, homeFn)
	if err != nil {
		fmt.Fprintf(stderr, "resolve catalog path: %v\n", err)
		return 1
	}

	files := startupinfra.Files{Home: homeFn}
	startupSvc := startup.Service{
		Repository: files,
		Detector:   startupinfra.Detector{},
		Migrator:   files,
	}
	projectsSvc := projects.Service{
		Repository:  catalog.Store{Path: catalogPath},
		Directories: projectinfra.Directories{},
	}

	var svc *appdaemon.Service
	var mcpRT appdaemon.MCPRuntime
	var concreteMCPRT *appmcp.Runtime
	rt, mcpErr := buildDaemonMCPRuntime(paths.DataDir, homeFn, func() appdaemon.BotsService {
		if svc == nil {
			return nil
		}
		return svc.Bots()
	}, func() appdaemon.ChatService {
		if svc == nil {
			return nil
		}
		return svc.Chat()
	}, func(kind string, payload any) {
		if svc != nil {
			_, _ = svc.Bus().Publish(kind, payload)
		}
	})
	if mcpErr != nil && !errors.Is(mcpErr, transport.ErrWindowsTransportUnsupported) {
		fmt.Fprintf(stderr, "initialize daemon mcp runtime: %v\n", mcpErr)
		return 1
	}
	if mcpErr == nil {
		mcpRT = rt
		concreteMCPRT = rt
	}

	var srv *httpapi.Server
	svc, err = appdaemon.New(appdaemon.Config{
		Locker:     dataDirLocker{paths: paths},
		Startup:    startupSvc,
		Projects:   projectsSvc,
		MCPRuntime: mcpRT,
		ListenAddr: *listenAddr,
		OnLockAcquired: func(lockCtx context.Context) error {
			updatesinfra.MarkRunning()
			if recoverErr := recoverUpdate(lockCtx, paths.DataDir); recoverErr != nil {
				return recoverErr
			}
			if noteErr := appupdates.NoteFirstStart(paths.DataDir, buildinfo.Version()); noteErr != nil {
				slog.Warn("the first start could not be noted", "error", noteErr)
			}
			// Open conduit.db strictly AFTER acquiring the single-writer lock
			// so a second daemon never touches the database and DataDir exists.
			store, openErr := turso.Open(lockCtx, filepath.Join(paths.DataDir, "conduit.db"))
			if openErr != nil {
				return fmt.Errorf("open daemon state store: %w", openErr)
			}
			svc.RegisterCloser(store)
			botsSvc := buildBotsService(paths.DataDir, store, catalogPathResolver{catalog: projectsSvc}, func(kind string, payload any) {
				_, _ = svc.Bus().Publish(kind, payload)
			})
			svc.SetBots(botsSvc)

			bridgeBin, _ := os.Executable()
			chatRunner, runnerErr := buildRunner(store)
			if runnerErr != nil {
				return fmt.Errorf("build daemon execution runner: %w", runnerErr)
			}
			sessionPool := appexec.NewSessionPool(appexec.DefaultWarmSessionIdleTTL)
			svc.RegisterCloser(sessionPoolCloser{pool: sessionPool})
			chatRunner.Bots = botsSvc
			chatRunner.MCPRuntime = concreteMCPRT
			chatRunner.MCPBridgeBinary = bridgeBin
			chatRunner.SessionPool = sessionPool
			chatRunner.ViewerExtensions = func() []string {
				// The plugins are created later than the runner.
				if pluginsSvc := svc.Plugins(); pluginsSvc != nil {
					return pluginsSvc.ViewerExtensions()
				}
				return nil
			}
			homeWorkspace := filepath.Join(paths.DataDir, "home-workspace")
			if mkErr := os.MkdirAll(homeWorkspace, 0o700); mkErr != nil {
				return fmt.Errorf("create isolated global home workspace: %w", mkErr)
			}
			chatExec := appchat.RunnerBotExecutor{
				Runner: chatRunner,
				LoadConfig: func(cfgCtx context.Context) (configuration.Config, error) {
					cfgPath := filepath.Join(paths.DataDir, "config.yaml")
					data, rerr := os.ReadFile(cfgPath)
					if errors.Is(rerr, os.ErrNotExist) {
						return configuration.Config{}, nil
					}
					if rerr != nil {
						return configuration.Config{}, fmt.Errorf("read configuration: %w", rerr)
					}
					return configuration.Decode(data)
				},
				HomeWorkspace:  homeWorkspace,
				EnableMCP:      concreteMCPRT != nil && bridgeBin != "",
				PermissionMode: provider.PermissionAsk,
				CodexEphemeral: true,
			}
			var automationsSvc *appautomations.Service
			var watchersSvc *appwatchers.Service
			var awakeSvc *appawake.Service
			var chatSvc *appchat.Service
			dispatchAutomationAsync := func(ev domainautomations.Event) {
				if automationsSvc == nil {
					return
				}
				go func(event domainautomations.Event) {
					defer func() {
						if r := recover(); r != nil {
							slog.Error("automation dispatch panicked", "trigger", event.TriggerKind, "project_id", event.ProjectID, "panic", r)
						}
					}()
					evCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
					defer cancel()
					if _, derr := automationsSvc.DispatchEvent(evCtx, event); derr != nil {
						slog.Warn("automation dispatch error", "trigger", event.TriggerKind, "project_id", event.ProjectID, "error", derr)
					}
				}(ev)
			}
			publishLive := func(kind string, payload any) {
				_, _ = svc.Bus().Publish(kind, payload)
				if awakeSvc != nil {
					switch kind {
					case appchat.EventChatBotTurnStarted:
						if m, ok := payload.(map[string]any); ok {
							cid, _ := m["conversation_id"].(string)
							bid, _ := m["bot_id"].(string)
							if cid != "" || bid != "" {
								awakeSvc.SetWorkActive("turn:"+cid+":"+bid, true)
							}
						}
					case appchat.EventChatBotTurnComplete:
						if m, ok := payload.(map[string]any); ok {
							cid, _ := m["conversation_id"].(string)
							bid, _ := m["bot_id"].(string)
							if cid != "" || bid != "" {
								awakeSvc.SetWorkActive("turn:"+cid+":"+bid, false)
							}
						}
					case appchat.EventChatGlobalPaused:
						awakeSvc.ClearWorkPrefix("turn:")
					case "worktree.cleanup_progress":
						if job, ok := payload.(appresources.CleanupJobDTO); ok && job.ID != "" {
							awakeSvc.SetWorkActive("cleanup:"+job.ID, job.Status == "running")
						}
					case "worktree.cleanup_completed":
						if job, ok := payload.(appresources.CleanupJobDTO); ok && job.ID != "" {
							awakeSvc.SetWorkActive("cleanup:"+job.ID, false)
						}
					}
				}
				if kind == appthreads.EventThreadArchived && chatSvc != nil {
					if archived, ok := payload.(domainthreads.Thread); ok && archived.ProjectID != "" && archived.ID != "" {
						go func(pid, tid string) {
							defer func() {
								if r := recover(); r != nil {
									slog.Error("thread memory distillation panicked", "project_id", pid, "thread_id", tid, "panic", r)
								}
							}()
							dctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
							defer cancel()
							if res, derr := chatSvc.ExtractThreadMemories(dctx, appchat.ExtractThreadMemoriesRequest{
								ProjectID: pid,
								ThreadID:  tid,
								Trigger:   "archive",
							}); derr != nil {
								slog.Warn("auto memory distillation failed", "project_id", pid, "thread_id", tid, "error", derr)
							} else if res.Created > 0 {
								slog.Info("auto memory distillation extracted proposals", "project_id", pid, "thread_id", tid, "created", res.Created)
							}
						}(archived.ProjectID, archived.ID)
					}
				}
				if automationsSvc == nil {
					return
				}
				switch kind {
				case appkanban.EventCardMoved:
					if ev, ok := boardColumnChanged(payload); ok {
						dispatchAutomationAsync(ev)
					}
				case apppullrequests.EventCIFailed:
					if failure, ok := payload.(apppullrequests.CIFailure); ok && failure.ProjectID != "" {
						dispatchAutomationAsync(domainautomations.Event{
							TriggerKind: domainautomations.TriggerCIFailed,
							ProjectID:   failure.ProjectID,
							ThreadID:    failure.ThreadID,
							Branch:      failure.Branch,
							PRNumber:    failure.PRNumber,
							CISummary:   failure.Summary,
							Success:     false,
						})
					}
				case "pr.comment_received":
					if m, ok := payload.(map[string]any); ok {
						pid, _ := m["project_id"].(string)
						tid, _ := m["thread_id"].(string)
						prNum, _ := m["pr_number"].(int)
						author, _ := m["comment_author"].(string)
						body, _ := m["comment_body"].(string)
						if pid != "" {
							dispatchAutomationAsync(domainautomations.Event{
								TriggerKind:   domainautomations.TriggerPRComment,
								ProjectID:     pid,
								ThreadID:      tid,
								PRNumber:      prNum,
								CommentAuthor: author,
								CommentBody:   body,
								Success:       true,
							})
						}
					}
				}
			}
			threadsSvc := appthreads.NewService(appthreads.Config{
				Store:         store.Threads(),
				WorktreeCache: store.WorktreeCache(),
				Todos:         store.Todos(),
				Handovers:     store.Handovers(),
				CrossLinks:    store.CrossLinks(),
				Projects:      catalogPathResolver{catalog: projectsSvc},
				Git:           worktreeinfra.GitAdapter{},
				DataDir:       paths.DataDir,
				PublishLive:   publishLive,
			})
			chatRunner.WorktreeFencer = threadsSvc
			chatExec.Runner = chatRunner
			harnessInspector := &workspaceinfra.HarnessInspector{}
			projectSettingsStore := projectSettingsAt(paths.DataDir)
			memSnapshots := memoryinfra.NewWorkspaceSnapshots(nil)
			chatSvc = appchat.NewService(appchat.Service{
				Store:         store.Chat(),
				Blobs:         chatinfra.NewAttachmentStore(paths.DataDir),
				Bots:          botsSvc,
				Projects:      catalogPathResolver{catalog: projectsSvc},
				Worktrees:     threadsSvc,
				Executor:      chatExec,
				ContextLimits: harnessInspector,
				MemoryAudit: daemonMemoryAuditTrigger{
					runner:     chatRunner,
					bots:       botsSvc,
					loadConfig: chatExec.LoadConfig,
				},
				MemoryDistill: daemonMemoryDistillStore{
					store:    store,
					projects: catalogPathResolver{catalog: projectsSvc},
					snapshot: memSnapshots,
				},
				ApprovalsStore: store.Approvals(),
				DeferredStore:  store.Assistant(),
				PublishLive:    publishLive,
				DataDir:        paths.DataDir,
				Defaults:       projectSettingsStore,
			})
			threadsSvc.SetNotifier(chatSvc)
			threadsSvc.SetTurnCanceller(func(cancelCtx context.Context, projectID, threadID string) {
				_, _, _ = chatSvc.PauseThread(cancelCtx, projectID, threadID, "thread archived", true)
			})
			execReg := domainapprovals.NewExecutorRegistry()
			execReg.Register(domainmcp.ToolWorktreeDelete, threadsSvc.WorktreeDeleteApprovalExecutor())
			approvalsSvc := &appapprovals.Service{
				Store:       store.Approvals(),
				Executor:    execReg,
				ChatCards:   chatSvc,
				PublishLive: publishLive,
			}
			permBridge := appexec.NewPermissionBridge(approvalsSvc)
			execReg.Register(domainapprovals.ToolHarnessPermission, permBridge.ApprovalActionExecutor())
			approvalsSvc.OnDismissed = func(card domainapprovals.ApprovalCard) {
				if card.ToolName == domainapprovals.ToolHarnessPermission {
					permBridge.ResolveApproval(card.ID, false)
				}
			}
			chatRunner.PermissionBridge = permBridge
			chatExec.Runner = chatRunner
			chatSvc.Executor = chatExec
			assistantSvc := appassistant.NewService(appassistant.Config{
				Store:         store.Assistant(),
				Chat:          chatSvc.AssistantOrchestrator(),
				Notifications: approvalsSvc,
				PublishLive:   publishLive,
			})
			chatSvc.OnBotTurnFinished = func(hookCtx context.Context, projectID, threadID string, botID domainbots.BotID, success bool, errText string) {
				_, _ = assistantSvc.OnBotTurnCompleted(hookCtx, appassistant.BotTurnOutcome{
					ProjectID: projectID,
					ThreadID:  threadID,
					BotID:     botID,
					Success:   success,
					ErrorText: errText,
				})
				if automationsSvc != nil {
					dispatchAutomationAsync(domainautomations.Event{
						TriggerKind: domainautomations.TriggerTaskCompleted,
						ProjectID:   projectID,
						ThreadID:    threadID,
						SourceBotID: string(botID),
						ChainDepth:  chatSvc.CurrentChainDepth(projectID, threadID),
						Success:     success,
					})
				}
				if watchersSvc != nil {
					go watchersSvc.OnBotTurnCompleted(context.Background(), projectID, threadID, string(botID))
				}
			}
			chatSvc.OnThreadResumed = func(hookCtx context.Context, projectID, threadID string) {
				_, _ = assistantSvc.OnThreadResumed(hookCtx, projectID, threadID)
				if watchersSvc != nil {
					go watchersSvc.OnThreadResumed(context.Background(), projectID, threadID)
				}
			}
			chatSvc.OnGlobalResumed = func(hookCtx context.Context) {
				_, _ = assistantSvc.OnGlobalResumed(hookCtx)
			}
			// Reconcile cached worktrees across registered projects on startup
			// (best-effort so manually deleted directories transition to missing).
			if cat, cerr := projectsSvc.ReadCatalog(lockCtx); cerr == nil {
				for _, entry := range cat.Entries {
					_, _ = threadsSvc.ReconcileProjectWorktrees(lockCtx, string(entry.Project.ID), entry.Project.CanonicalPath)
				}
			}
			svc.SetChat(chatSvc)
			svc.SetApprovals(approvalsSvc)
			svc.SetAssistant(assistantSvc)
			svc.SetThreads(threadsSvc)
			workbenchSvc := appworkspace.NewWorkbench(appworkspace.Config{
				Projects:       catalogPathResolver{catalog: projectsSvc},
				FS:             workspaceinfra.FSAdapter{},
				Git:            workspaceinfra.GitDiffAdapter{},
				WorktreeCache:  store.WorktreeCache(),
				Todos:          store.Todos(),
				Handovers:      store.Handovers(),
				Notes:          store.Notes(),
				Verifications:  store.Verifications(),
				Telemetry:      store.Telemetry(),
				CrossLinks:        store.CrossLinks(),
				Memory:            store.MemoryReader(),
				MemoryRecords:     store.MemoryRecords(),
				ProposalQueue:     store.ProposalQueue(),
				AuditSuggestions:  store.AuditSuggestions(),
				SuggestionConfirm: store.SuggestionConfirmations(),
				MemoryDeletion:    store.MemoryDeletion(),
				MemorySnapshot:    memoryinfra.NewWorkspaceSnapshots(nil),
				HarnessCatalog:    harnessInspector,
				LocalUsage:     harnessInspector,
				StateService: projectstatesvc.Service{
					Todos:         store.Todos(),
					Handovers:     store.Handovers(),
					Notes:         store.Notes(),
					Verifications: store.Verifications(),
					Telemetry:     store.Telemetry(),
					WorktreeCache: store.WorktreeCache(),
					CrossLinks:    store.CrossLinks(),
				},
				PublishLive: publishLive,
			})
			svc.SetWorkbench(workbenchSvc)
			terminalsSvc := appterminal.NewService(appterminal.Config{
				Projects:      terminalProjectResolver{resolver: catalogPathResolver{catalog: projectsSvc}},
				WorktreeCache: store.WorktreeCache(),
				PublishLive:   publishLive,
			})
			execReg.Register(domainmcp.ToolTerminalRun, terminalsSvc.TerminalRunApprovalExecutor())
			svc.SetTerminals(terminalsSvc)
			lspSvc := applsp.NewService(applsp.Config{
				Roots: workspacequeries.WorktreeRootResolver{
					Projects:      catalogPathResolver{catalog: projectsSvc},
					WorktreeCache: store.WorktreeCache(),
				},
				HomeDir: homeFn,
			})
			svc.SetLSP(lspSvc)
			browserSvc := appbrowser.NewService(appbrowser.Config{
				DataDir:     paths.DataDir,
				PublishLive: publishLive,
			})
			svc.SetBrowser(browserSvc)
			credsSvc := appcredentials.NewService(appcredentials.Config{
				Store:                 credentialsinfra.NewOSKeychainStore(),
				CLIProbe:              credentialsinfra.NewOSCLISessionProbe(),
				OAuthClient:           credentialsinfra.NewOAuthClient(),
				OpenBrowser:           credentialsinfra.OpenBrowserURL,
				PublishLive:           publishLive,
				DefaultGitHubClientID: os.Getenv("CONDUIT_GITHUB_OAUTH_CLIENT_ID"),
				DefaultGitLabClientID: os.Getenv("CONDUIT_GITLAB_OAUTH_CLIENT_ID"),
			})
			svc.SetCredentials(credsSvc)
			pluginsSvc := appplugins.NewService(appplugins.Config{
				UserPluginsDir: filepath.Join(paths.DataDir, "plugins"),
				StatePath:      filepath.Join(paths.DataDir, "plugins-state.json"),
				DataDir:        filepath.Join(paths.DataDir, "plugins-data"),
				Credentials:    credsSvc,
				// A release installs plugins only over https and ssh.
				AllowLocalRepositories: buildinfo.IsDevelopment(),
				// Plugins start in the background while the services that publishLive
				// uses are still being created, so their events go straight to the bus.
				PublishLive: func(kind string, payload any) {
					_, _ = svc.Bus().Publish(kind, payload)
					if concreteMCPRT != nil {
						concreteMCPRT.ToolsChanged()
					}
				},
				PublishTransient: func(kind string, payload any) {
					_, _ = svc.Bus().PublishTransient(kind, payload)
				},
				OnEditorChange: lspSvc.FollowPlugins,
				AutoRestart:    true,
			})
			lspSvc.UsePlugins(pluginsSvc)
			execReg.RegisterFamily(pluginsSvc.WriteToolNames, pluginsSvc.ToolApprovalExecutor())
			pluginsSvc.RegisterBuiltinGitHost("conduit.github", githostinfra.NewGitHubProvider(githostinfra.ProviderOptions{
				ResolveToken: func(ctx context.Context) (string, error) {
					resolved, rerr := credsSvc.ResolveSecret(ctx, "github")
					if rerr != nil {
						return "", rerr
					}
					return resolved.Secret, nil
				},
			}))
			pluginsSvc.RegisterBuiltinGitHost("conduit.gitlab", githostinfra.NewGitLabProvider(githostinfra.ProviderOptions{
				ResolveToken: func(ctx context.Context) (string, error) {
					resolved, rerr := credsSvc.ResolveSecret(ctx, "gitlab")
					if rerr != nil {
						return "", rerr
					}
					if resolved.AuthScheme == "bearer" {
						return "Bearer " + resolved.Secret, nil
					}
					return resolved.Secret, nil
				},
			}))
			pluginsSvc.RegisterBuiltinPM("conduit.linear", pminfra.NewLinearProvider(pminfra.LinearOptions{
				ResolveAuth: func(ctx context.Context) (pminfra.LinearAuth, error) {
					resolved, rerr := credsSvc.ResolveSecret(ctx, "linear")
					if rerr != nil {
						return pminfra.LinearAuth{}, rerr
					}
					if resolved.Source == domaincredentials.SourceOAuth && strings.Contains(strings.ToLower(resolved.ResourceURL), "mcp.linear.app") {
						return pminfra.LinearAuth{
							Token:       resolved.Secret,
							MCPEndpoint: "https://mcp.linear.app/mcp",
						}, nil
					}
					tok := resolved.Secret
					if resolved.AuthScheme == "bearer" {
						tok = "Bearer " + resolved.Secret
					}
					return pminfra.LinearAuth{Token: tok}, nil
				},
			}))
			pluginsSvc.RegisterBuiltinPM("conduit.speckit", pminfra.NewSpecKitProvider(pminfra.SpecKitOptions{}))
			pluginsSvc.RegisterBuiltinPM("conduit.jira", pminfra.NewJiraProvider(pminfra.JiraOptions{
				ResolveCredential: func(ctx context.Context) (pminfra.JiraCredential, error) {
					resolved, rerr := credsSvc.ResolveSecret(ctx, "jira")
					if rerr != nil {
						return pminfra.JiraCredential{}, rerr
					}
					if resolved.Source == domaincredentials.SourceOAuth && strings.Contains(strings.ToLower(resolved.ResourceURL), "mcp.atlassian.com") {
						baseURL, _ := pminfra.ParseJiraAccount(resolved.Account, resolved.SiteURL)
						if baseURL == "" {
							baseURL = resolved.SiteURL
						}
						return pminfra.JiraCredential{
							BaseURL:     baseURL,
							Token:       resolved.Secret,
							MCPEndpoint: "https://mcp.atlassian.com/v1/mcp",
						}, nil
					}
					if resolved.AuthScheme == "bearer" {
						baseURL, _ := pminfra.ParseJiraAccount(resolved.Account, resolved.SiteURL)
						if baseURL == "" {
							baseURL = resolved.SiteURL
						}
						return pminfra.JiraCredential{
							BaseURL: baseURL,
							Token:   resolved.Secret,
						}, nil
					}
					baseURL, email := pminfra.ParseJiraAccount(resolved.Account, resolved.SiteURL)
					return pminfra.JiraCredential{
						BaseURL: baseURL,
						Email:   email,
						Token:   resolved.Secret,
					}, nil
				},
			}))
			pluginsSvc.RegisterBuiltinPM("conduit.clickup", pminfra.NewClickUpProvider(pminfra.ClickUpOptions{
				ResolveToken: func(ctx context.Context) (string, error) {
					resolved, rerr := credsSvc.ResolveSecret(ctx, "clickup")
					if rerr != nil {
						return "", rerr
					}
					return resolved.Secret, nil
				},
			}))
			svc.SetPlugins(pluginsSvc)
			prSvc := apppullrequests.NewService(apppullrequests.Config{
				Projects:       terminalProjectResolver{resolver: catalogPathResolver{catalog: projectsSvc}},
				Remotes:        prRemoteDetectorAdapter{},
				Plugins:        pluginsSvc,
				Cache:          store.WorktreeCache(),
				DraftGenerator: chatAssistantDraftGenerator{chat: chatSvc},
				PublishLive:    publishLive,
			})
			execReg.Register(domainmcp.ToolPRComment, prSvc.PRCommentApprovalExecutor())
			svc.SetPullRequests(prSvc)
			pmSvc := apppm.NewService(apppm.Config{
				Projects:    terminalProjectResolver{resolver: catalogPathResolver{catalog: projectsSvc}},
				Plugins:     pluginsSvc,
				PublishLive: publishLive,
			})
			execReg.Register(domainmcp.ToolPMUpdate, pmSvc.PMUpdateApprovalExecutor())
			svc.SetPM(pmSvc)
			visualsSvc := appvisuals.NewService(appvisuals.Config{
				DataDir:     paths.DataDir,
				PublishLive: publishLive,
			})
			svc.SetVisuals(visualsSvc)
			svc.SetProjectSettings(projectSettingsStore)
			permBridge.AutoApprove = projectAutoApproveAdapter{store: projectSettingsStore}
			permBridge.AutoApproveNotifier = chatSvc
			kanbanSvc := appkanban.NewService(appkanban.Config{
				Store:           store.Kanban(),
				Projects:        projectsSvc,
				ProjectSettings: projectSettingsStore,
				Threads:         threadsSvc,
				Todos:           store.Todos(),
				Handovers:       store.Handovers(),
				PRs:             store.WorktreeCache(),
				Plugins:         pluginsSvc,
				PublishLive:     publishLive,
			})
			svc.SetKanban(kanbanSvc)
			schedulesSvc := appschedules.NewService(appschedules.Config{
				Store: store.Schedules(),
				Executor: &appschedules.DaemonExecutor{
					Threads: threadsSvc,
					Chat:    chatSvc,
					PRs:     prSvc,
				},
				Telemetry:   store.Telemetry(),
				PublishLive: publishLive,
			})
			execReg.Register(domainmcp.ToolScheduleEdit, schedulesSvc.ScheduleEditApprovalExecutor())
			automationsSvc = appautomations.NewService(appautomations.Config{
				Store: store.Automations(),
				Executor: &appautomations.DaemonExecutor{
					Threads: threadsSvc,
					Chat:    chatSvc,
				},
				Telemetry:   store.Telemetry(),
				PublishLive: publishLive,
				OnGlobalPausedChanged: func(_ context.Context, paused bool) {
					schedulesSvc.SetGlobalPaused(paused)
					if paused {
						pluginsSvc.StopAgents()
					}
				},
			})
			if paused, perr := automationsSvc.GlobalPaused(lockCtx); perr == nil && paused {
				schedulesSvc.SetGlobalPaused(true)
			}
			// Best-effort scan of registered projects' `.conduit/` automations on startup.
			// New/modified repo automations always start untrusted & disabled.
			if cat, cerr := projectsSvc.ReadCatalog(lockCtx); cerr == nil {
				for _, entry := range cat.Entries {
					_, _ = automationsSvc.ScanRepoAutomations(lockCtx, string(entry.Project.ID), entry.Project.CanonicalPath)
				}
			}
			svc.SetSchedules(schedulesSvc)
			svc.SetAutomations(automationsSvc)
			remoteSvc := appremote.NewService(appremote.Config{
				DataDir:    paths.DataDir,
				InstanceID: string(svc.RuntimeInfo().InstanceID),
				LocalAuthToken: func() string {
					return svc.RuntimeInfo().AuthToken
				},
				SPAHandler:    views.Handler(i18n.English),
				TunnelSecrets: keychainTunnelSecrets{creds: credsSvc},
				PublishLive:   publishLive,
			})
			if srv != nil {
				remoteSvc.SetAPIHandler(srv.Handler())
			}
			svc.SetRemote(remoteSvc)
			watchersSvc = appwatchers.NewService(appwatchers.Config{
				DataDir:     paths.DataDir,
				Chat:        watcherChatAdapter{chat: chatSvc},
				PRCI:        watcherPRCIAdapter{prs: prSvc},
				Terminal:    watcherTerminalAdapter{terminals: terminalsSvc},
				PublishLive: publishLive,
			})
			svc.SetWatchers(watchersSvc)
			resourcesSvc := appresources.NewService(appresources.Config{
				DaemonPID: os.Getpid(),
				ListProjects: func(rctx context.Context) []appresources.ProjectInfo {
					cat, cerr := projectsSvc.ReadCatalog(rctx)
					if cerr != nil {
						return nil
					}
					settingsStore := svc.ProjectSettings()
					out := make([]appresources.ProjectInfo, 0, len(cat.Entries))
					for _, entry := range cat.Entries {
						name := entry.Project.Name
						if settingsStore != nil {
							if cfg := settingsStore.Get(string(entry.Project.ID)); strings.TrimSpace(cfg.DisplayName) != "" {
								name = strings.TrimSpace(cfg.DisplayName)
							}
						}
						out = append(out, appresources.ProjectInfo{
							ID:   string(entry.Project.ID),
							Name: name,
							Path: entry.Project.CanonicalPath,
						})
					}
					return out
				},
				ListThreads: func(rctx context.Context, projectID string) []appresources.ThreadInfo {
					if threadsSvc == nil {
						return nil
					}
					list, lerr := threadsSvc.ListThreads(rctx, domainthreads.ThreadFilter{ProjectID: projectID})
					if lerr != nil {
						return nil
					}
					out := make([]appresources.ThreadInfo, 0, len(list))
					for _, th := range list {
						out = append(out, appresources.ThreadInfo{
							ID:       th.ID,
							Title:    th.Title,
							Archived: th.Status == domainthreads.ThreadStatusArchived,
						})
					}
					return out
				},
				ListWorktrees: func(rctx context.Context, projectID, threadID string) []appresources.WorktreeInfo {
					if threadsSvc == nil {
						return nil
					}
					wts, werr := threadsSvc.ListThreadWorktrees(rctx, projectID, threadID)
					if werr != nil {
						return nil
					}
					out := make([]appresources.WorktreeInfo, 0, len(wts))
					for _, wt := range wts {
						missing := false
						updatedAt := wt.Worktree.SyncedAt
						if wt.Worktree.CanonicalPath != "" {
							if info, serr := os.Stat(wt.Worktree.CanonicalPath); errors.Is(serr, os.ErrNotExist) {
								missing = true
							} else if serr == nil && info.ModTime().After(updatedAt) {
								updatedAt = info.ModTime()
							}
						}
						out = append(out, appresources.WorktreeInfo{
							ID:        wt.Worktree.ID,
							ThreadID:  wt.Worktree.ThreadID,
							Branch:    wt.Worktree.BranchName,
							Path:      wt.Worktree.CanonicalPath,
							Role:      string(wt.Worktree.Role),
							Missing:   missing,
							Dirty:     wt.Worktree.Dirty,
							UpdatedAt: updatedAt,
						})
					}
					return out
				},
				InspectWorktreeDirty: func(rctx context.Context, _, canonicalPath string) bool {
					if canonicalPath == "" {
						return false
					}
					obs, ierr := (worktreeinfra.GitAdapter{}).InspectWorktree(rctx, "", canonicalPath)
					if ierr != nil {
						return false
					}
					return obs.Dirty
				},
				DeleteWorktree: func(rctx context.Context, projectID, worktreeID string, deleteBranch, forceDirty bool) error {
					if threadsSvc == nil {
						return errors.New("threads service unavailable")
					}
					_, derr := threadsSvc.DeleteWorktree(rctx, appthreads.DeleteWorktreeRequest{
						ProjectID:      projectID,
						WorktreeID:     worktreeID,
						DeleteBranch:   deleteBranch,
						HumanConfirmed: forceDirty,
					})
					return derr
				},
				PruneProject: func(rctx context.Context, projectID string) {
					if threadsSvc != nil {
						_, _ = threadsSvc.ReconcileProjectWorktrees(rctx, projectID, "")
					}
				},
				ListTerminals: func(rctx context.Context) []domainterminal.Session {
					if terminalsSvc == nil {
						return nil
					}
					return terminalsSvc.ListTerminals(rctx, appterminal.ListFilter{})
				},
				CloseTerminal: func(rctx context.Context, terminalID domainterminal.ID) error {
					if terminalsSvc == nil {
						return nil
					}
					return terminalsSvc.CloseTerminal(rctx, terminalID)
				},
				ListSessions: func() []appexec.PooledSessionInfo {
					return sessionPool.Snapshot()
				},
				EvictSession: func(conversationID, botID string) int {
					return sessionPool.EvictSession(conversationID, botID)
				},
				EvictWorkspaceDir: func(dirPath string) int {
					return sessionPool.EvictByWorkspaceDir(dirPath)
				},
				ListBrowserInstances: func() []appbrowser.InstanceSnapshot {
					if browserSvc == nil {
						return nil
					}
					return browserSvc.SnapshotInstances()
				},
				ListPlugins: func() []domainplugins.RuntimeSnapshot {
					if pluginsSvc == nil {
						return nil
					}
					return pluginsSvc.List()
				},
				PublishLive: publishLive,
			})
			svc.SetResources(resourcesSvc)
			retentionSvc := appretention.NewService(appretention.Config{
				Store:       store,
				StatePath:   filepath.Join(paths.DataDir, "retention-config.json"),
				PublishLive: publishLive,
			})
			svc.SetRetention(retentionSvc)
			svc.RegisterCloser(retentionSvc)
			awakeSvc = appawake.NewService(appawake.Config{
				StatePath:   filepath.Join(paths.DataDir, "awake-config.json"),
				PublishLive: publishLive,
			})
			svc.SetAwake(awakeSvc)
			svc.RegisterCloser(awakeSvc)
			voiceSvc := appvoice.NewService(appvoice.Config{
				StatePath: filepath.Join(paths.DataDir, "voice-config.json"),
				DataDir:   filepath.Join(paths.DataDir, "voice"),
				HasActiveRemote: func() bool {
					if remoteSvc == nil {
						return false
					}
					st := remoteSvc.Status(context.Background())
					if !st.Running {
						return false
					}
					cutoff := time.Now().UTC().Add(-2 * time.Minute)
					for _, sess := range st.ActiveSessions {
						if !sess.LastSeenAt.IsZero() && sess.LastSeenAt.After(cutoff) {
							return true
						}
					}
					return false
				},
				PublishLive: publishLive,
			})
			svc.SetVoice(voiceSvc)
			svc.RegisterCloser(voiceSvc)
			updatesSvc := buildUpdatesService(svc, chatSvc, paths.DataDir, args)
			svc.SetUpdates(updatesSvc)
			svc.RegisterCloser(updatesSvc)
			// Start background loops ONLY after all services (including watchersSvc)
			// are wired so early callbacks never race on nil pointers (B4).
			assistantSvc.StartTimerLoop(2 * time.Second)
			schedulesSvc.StartLoop(15 * time.Second)
			watchersSvc.StartLoop(5 * time.Second)
			retentionSvc.StartLoop()
			updatesSvc.Start()
			fsWatcher := appworkspace.NewProjectWatcher(func(watchCtx context.Context) []appworkspace.WatchedRoot {
				cat, cerr := projectsSvc.ReadCatalog(watchCtx)
				if cerr != nil {
					return nil
				}
				out := make([]appworkspace.WatchedRoot, 0, len(cat.Entries))
				for _, entry := range cat.Entries {
					out = append(out, appworkspace.WatchedRoot{
						ProjectID: string(entry.Project.ID),
						RootPath:  entry.Project.CanonicalPath,
					})
				}
				return out
			}, publishLive, 3*time.Second)
			fsWatcher.Start()
			svc.RegisterCloser(fsWatcher)
			pluginsSvc.UseConduit(&pluginbridge.Bridge{
				Catalog:       projectsSvc,
				ThreadService: threadsSvc,
				BotService:    &botsSvc,
				Chat:          chatSvc,
				Approvals:     approvalsSvc,
				CardService:   kanbanSvc,
				Automations:   automationsSvc,
			})
			svc.RegisterCloser(pluginbridge.StartFeed(svc.Bus(), chatSvc, pluginsSvc.Hear))
			wireDaemonMCPStorePorts(concreteMCPRT, store, projectsSvc, &botsSvc, chatSvc, approvalsSvc, assistantSvc, terminalsSvc, browserSvc, visualsSvc, voiceSvc, pmSvc, watchersSvc, pluginsSvc)
			return nil
		},
		ShutdownTimeout: *shutdownTimeout,
	})
	if err != nil {
		if mcpRT != nil {
			_ = mcpRT.Shutdown(context.Background())
		}
		fmt.Fprintf(stderr, "initialize daemon: %v\n", err)
		return 1
	}

	srv = httpapi.NewServer(svc, httpapi.Options{})
	if rm := svc.Remote(); rm != nil {
		rm.SetAPIHandler(srv.Handler())
	}
	info, err := svc.Start(sigCtx, srv)
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyRunning) {
			fmt.Fprintf(stderr, "conduit daemon is already running for %s\n", paths.DataDir)
			return 1
		}
		if errors.Is(err, errOtherVersionInstalled) {
			if mcpRT != nil {
				_ = mcpRT.Shutdown(context.Background())
			}
			slog.Info("an update was undone or finished, the installed version starts instead")
			err = updatesinfra.RunInstead(updatesinfra.RunningInstallation(), append([]string{"daemon"}, args...))
		}
		fmt.Fprintf(stderr, "start daemon: %v\n", err)
		return 1
	}

	confirmUpdate(paths.DataDir)
	fmt.Fprintf(stdout, "conduit daemon ready instance=%s http=%s\n", info.InstanceID, info.HTTPURL)

	select {
	case <-sigCtx.Done():
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			fmt.Fprintf(stderr, "daemon shutdown incomplete (pending=%d): %v\n", len(report.Pending), report.Err)
			return 1
		}
		return 0
	case <-svc.Done():
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			fmt.Fprintf(stderr, "daemon shutdown incomplete (pending=%d): %v\n", len(report.Pending), report.Err)
			return 1
		}
		return 0
	}
}

type sessionPoolCloser struct {
	pool *appexec.SessionPool
}

func (c sessionPoolCloser) Close() error {
	if c.pool != nil {
		c.pool.CloseAll()
	}
	return nil
}
