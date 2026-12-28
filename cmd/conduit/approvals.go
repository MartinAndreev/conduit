package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

func (c cliDeps) openLocalOrchestratorServices(ctx context.Context) (*appapprovals.Service, *appassistant.Service, *turso.Store, error) {
	home, err := c.homeDir()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve home directory: %w", err)
	}
	dataDir := filepath.Join(home, ".conduit")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, nil, nil, fmt.Errorf("create conduit data dir: %w", err)
	}
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open conduit state db: %w", err)
	}
	botsSvc := buildBotsService(dataDir, store, nil, nil)
	chatSvc := appchat.NewService(appchat.Service{
		Store:          store.Chat(),
		Blobs:          chatinfra.NewAttachmentStore(dataDir),
		Bots:           botsSvc,
		Defaults:       projectSettingsAt(dataDir),
		ApprovalsStore: store.Approvals(),
		DeferredStore:  store.Assistant(),
	})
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
	threadsSvc := appthreads.NewService(appthreads.Config{
		Store:         store.Threads(),
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		CrossLinks:    store.CrossLinks(),
		Projects:      projectsResolver,
		Git:           worktreeinfra.GitAdapter{},
		DataDir:       dataDir,
	})
	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register(domainmcp.ToolWorktreeDelete, threadsSvc.WorktreeDeleteApprovalExecutor())
	approvalsSvc := &appapprovals.Service{
		Store:     store.Approvals(),
		Executor:  execReg,
		ChatCards: chatSvc,
	}
	assistantSvc := appassistant.NewService(appassistant.Config{
		Store:         store.Assistant(),
		Chat:          chatSvc.AssistantOrchestrator(),
		Notifications: approvalsSvc,
	})
	return approvalsSvc, assistantSvc, store, nil
}

func (c cliDeps) approvalsCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit approvals <list|show|approve|dismiss> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return c.approvalsListCommand(ctx, args[1:])
	case "show":
		return c.approvalsShowCommand(ctx, args[1:])
	case "approve":
		return c.approvalsApproveCommand(ctx, args[1:])
	case "dismiss":
		return c.approvalsDismissCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported approvals command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) approvalsListCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit approvals list", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "filter by project id")
	threadID := fs.String("thread", "", "filter by thread id")
	status := fs.String("status", "", "comma-separated statuses")
	limit := fs.Int("limit", 50, "maximum approval cards to return")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, _, store, err := c.openLocalOrchestratorServices(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	filter := domainapprovals.ApprovalFilter{
		ProjectID: strings.TrimSpace(*projectID),
		ThreadID:  strings.TrimSpace(*threadID),
		Limit:     *limit,
	}
	if strings.TrimSpace(*status) != "" {
		for _, p := range strings.Split(*status, ",") {
			if st := domainapprovals.Status(strings.TrimSpace(p)); st != "" {
				filter.Statuses = append(filter.Statuses, st)
			}
		}
	}
	cards, err := svc.ListApprovals(ctx, filter)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(map[string]any{"approvals": cards})
}

func (c cliDeps) approvalsShowCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit approvals show", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	id := fs.String("id", "", "approval id")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*id) == "" && fs.NArg() > 0 {
		*id = fs.Arg(0)
	}
	svc, _, store, err := c.openLocalOrchestratorServices(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	card, err := svc.GetApproval(ctx, *id)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(card)
}

func (c cliDeps) approvalsApproveCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit approvals approve", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	id := fs.String("id", "", "approval id")
	actor := fs.String("actor", "human", "approving actor id")
	bindingHash := fs.String("binding-hash", "", "optional expected binding hash")
	idemKey := fs.String("idempotency-key", "", "optional idempotency key")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*id) == "" && fs.NArg() > 0 {
		*id = fs.Arg(0)
	}
	svc, _, store, err := c.openLocalOrchestratorServices(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	// Fail closed for tools whose live connectors only exist inside the running
	// daemon so offline CLI approval never burns an approval into connector_unavailable (B1).
	card, err := svc.GetApproval(ctx, *id)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	if card.ToolName != domainmcp.ToolWorktreeDelete {
		fmt.Fprintf(c.stderr, "approval %s (%s) requires the running Conduit daemon; approve via the Conduit UI or daemon API\n", card.ID, card.ToolName)
		return 1
	}

	res, err := svc.Approve(ctx, appapprovals.ApproveRequest{
		ApprovalID:          *id,
		ActorID:             *actor,
		ExpectedBindingHash: *bindingHash,
		IdempotencyKey:      *idemKey,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(res)
}

func (c cliDeps) approvalsDismissCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit approvals dismiss", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	id := fs.String("id", "", "approval id")
	actor := fs.String("actor", "human", "dismissing actor id")
	reason := fs.String("reason", "", "optional dismissal reason")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*id) == "" && fs.NArg() > 0 {
		*id = fs.Arg(0)
	}
	svc, _, store, err := c.openLocalOrchestratorServices(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.Dismiss(ctx, appapprovals.DismissRequest{
		ApprovalID: *id,
		ActorID:    *actor,
		Reason:     *reason,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(res)
}

func (c cliDeps) notificationsCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit notifications <list|read|dismiss> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("conduit notifications list", flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		projectID := fs.String("project", "", "filter by project id")
		threadID := fs.String("thread", "", "filter by thread id")
		unread := fs.Bool("unread", false, "only unread notifications")
		limit := fs.Int("limit", 50, "maximum notifications to return")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		svc, _, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		list, err := svc.ListNotifications(ctx, domainapprovals.NotificationFilter{
			ProjectID:  strings.TrimSpace(*projectID),
			ThreadID:   strings.TrimSpace(*threadID),
			UnreadOnly: *unread,
			Limit:      *limit,
		})
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(map[string]any{"notifications": list})

	case "read", "dismiss":
		fs := flag.NewFlagSet("conduit notifications "+args[0], flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		id := fs.String("id", "", "notification id")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if strings.TrimSpace(*id) == "" && fs.NArg() > 0 {
			*id = fs.Arg(0)
		}
		svc, _, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		var (
			notif domainapprovals.Notification
			nerr  error
		)
		if args[0] == "read" {
			notif, nerr = svc.MarkNotificationRead(ctx, *id)
		} else {
			notif, nerr = svc.DismissNotification(ctx, *id)
		}
		if nerr != nil {
			fmt.Fprintln(c.stderr, nerr)
			return 1
		}
		return c.writeJSONOut(notif)

	default:
		fmt.Fprintf(c.stderr, "unsupported notifications command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) assistantCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit assistant <summary|defer|deferred|cancel> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "summary":
		fs := flag.NewFlagSet("conduit assistant summary", flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		projectID := fs.String("project", "", "project id")
		threadID := fs.String("thread", "", "thread id")
		limit := fs.Int("limit", 40, "recent message limit")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		_, svc, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		res, err := svc.SummarizeThread(ctx, *projectID, *threadID, *limit)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(res)

	case "defer":
		fs := flag.NewFlagSet("conduit assistant defer", flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		projectID := fs.String("project", "", "project id")
		threadID := fs.String("thread", "", "thread id")
		triggerKind := fs.String("trigger", string(domainassistant.TriggerAfterBotTurn), "trigger kind: after_bot_turn | at_time")
		triggerBot := fs.String("after-bot", "", "trigger bot id for after_bot_turn")
		runAtRaw := fs.String("run-at", "", "RFC3339 timestamp for at_time")
		delaySec := fs.Int64("delay-seconds", 0, "delay in seconds for at_time")
		targetBot := fs.String("target-bot", "", "target bot id to run")
		prompt := fs.String("prompt", "", "instruction prompt for target bot")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		var runAt *time.Time
		if strings.TrimSpace(*runAtRaw) != "" {
			parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*runAtRaw))
			if err != nil {
				fmt.Fprintf(c.stderr, "invalid --run-at: %v\n", err)
				return 2
			}
			t := parsed.UTC()
			runAt = &t
		}
		_, svc, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		task, err := svc.DeferTask(ctx, appassistant.DeferTaskRequest{
			ProjectID:        *projectID,
			ThreadID:         *threadID,
			RequestedByActor: domainassistant.ActorHuman,
			RequestedByID:    "human",
			TriggerKind:      domainassistant.TriggerKind(strings.TrimSpace(*triggerKind)),
			TriggerBotID:     *triggerBot,
			RunAt:            runAt,
			DelaySeconds:     *delaySec,
			TargetBotID:      *targetBot,
			Prompt:           *prompt,
		})
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(task)

	case "deferred":
		fs := flag.NewFlagSet("conduit assistant deferred", flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		projectID := fs.String("project", "", "project id")
		threadID := fs.String("thread", "", "thread id")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		_, svc, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		tasks, err := svc.ListDeferredTasks(ctx, domainassistant.DeferredTaskFilter{
			ProjectID: *projectID,
			ThreadID:  *threadID,
		})
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(map[string]any{"tasks": tasks})

	case "cancel":
		fs := flag.NewFlagSet("conduit assistant cancel", flag.ContinueOnError)
		fs.SetOutput(c.stderr)
		taskID := fs.String("id", "", "deferred task id")
		reason := fs.String("reason", "", "cancellation reason")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if strings.TrimSpace(*taskID) == "" && fs.NArg() > 0 {
			*taskID = fs.Arg(0)
		}
		_, svc, store, err := c.openLocalOrchestratorServices(ctx)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		defer store.Close()
		task, err := svc.CancelDeferredTask(ctx, *taskID, *reason)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(task)

	default:
		fmt.Fprintf(c.stderr, "unsupported assistant command: %s\n", args[0])
		return 2
	}
}
