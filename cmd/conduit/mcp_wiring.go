package main

import (
	"context"
	"path/filepath"
	"strings"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func supportedRoleNames() string {
	roles := domainmcp.Roles()
	names := make([]string, len(roles))
	for i, r := range roles {
		names[i] = string(r)
	}
	return strings.Join(names, ", ")
}

func buildCLIMCPRuntime(homeDir, resolvedWorkspace string, homeFn func() (string, error), store *turso.Store, botsSvc *appbots.Service) (*appmcp.Runtime, error) {
	pSvc := projectsvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
	}
	approvalsSvc := &appapprovals.Service{
		Store:    store.Approvals(),
		Executor: domainapprovals.NewExecutorRegistry(),
		Redactor: redaction.Policy{},
	}
	assistantSvc := appassistant.NewService(appassistant.Config{
		Store:         store.Assistant(),
		Notifications: approvalsSvc,
		Redactor:      redaction.Policy{},
	})
	ports := mcptools.Ports{
		MemoryReader:      store.MemoryReader(),
		SnapshotReader:    memoryinfra.NewWorkspaceSnapshots(nil),
		SnapshotRefFor:    func(string) compose.SnapshotRef { return compose.SnapshotRef(resolvedWorkspace) },
		MemoryProposer:    records.Service{Store: store.MemoryRecords(), Snapshot: memoryinfra.NewWorkspaceSnapshots(nil)},
		NoteStore:         store.Notes(),
		TodoStore:         store.Todos(),
		HandoverStore:     store.Handovers(),
		VerificationStore: store.Verifications(),
		ProjectWriter:     pSvc,
		ApprovalGate:      approvalsSvc,
		Assistant:         assistantSvc,
		Visuals:           appvisuals.NewService(appvisuals.Config{DataDir: filepath.Join(homeDir, ".conduit")}),
		Redactor:          redaction.Policy{},
	}
	if botsSvc != nil {
		ports.BotMemory = *botsSvc
		ports.BotProfiles = *botsSvc
	}
	mcpReg := mcptools.NewRegistry(ports)
	return appmcp.NewRuntime(appmcp.Config{
		DataDir:   filepath.Join(homeDir, ".conduit"),
		Transport: transport.Adapter{},
		Registry:  mcpReg,
		Events:    store.Events(),
		HomeDir:   homeFn,
	})
}

type lazyDaemonBotsPort struct {
	get func() appdaemon.BotsService
}

func (p lazyDaemonBotsPort) ReadBotMemory(ctx context.Context, rawBotID string, scope domainbots.MemoryScope, projectID string) (domainbots.BotMemoryDocument, error) {
	b := p.get()
	if b == nil {
		return domainbots.BotMemoryDocument{}, domainmcp.ErrServiceUnavailable
	}
	return b.ReadBotMemory(ctx, rawBotID, scope, projectID)
}

func (p lazyDaemonBotsPort) UpdateBotMemory(ctx context.Context, req appbots.UpdateBotMemoryRequest) (appbots.UpdateBotMemoryResult, error) {
	b := p.get()
	if b == nil {
		return appbots.UpdateBotMemoryResult{}, domainmcp.ErrServiceUnavailable
	}
	return b.UpdateBotMemory(ctx, req)
}

func (p lazyDaemonBotsPort) UpdateBotSoul(ctx context.Context, req appbots.UpdateBotSoulRequest) (appbots.UpdateBotSoulResult, error) {
	b := p.get()
	if b == nil {
		return appbots.UpdateBotSoulResult{}, domainmcp.ErrServiceUnavailable
	}
	return b.UpdateBotSoul(ctx, req)
}

func (p lazyDaemonBotsPort) UpsertUserSkill(ctx context.Context, req appbots.UpsertUserSkillRequest) (domainbots.Skill, string, error) {
	b := p.get()
	if b == nil {
		return domainbots.Skill{}, "", domainmcp.ErrServiceUnavailable
	}
	return b.UpsertUserSkill(ctx, req)
}

type lazyDaemonChatPort struct {
	get func() appdaemon.ChatService
}

func (p lazyDaemonChatPort) AskBot(ctx context.Context, req mcptools.AskBotRequest) (mcptools.AskBotResult, error) {
	c := p.get()
	if c == nil {
		return mcptools.AskBotResult{}, domainmcp.ErrServiceUnavailable
	}
	return c.AskBot(ctx, req)
}

func buildDaemonMCPRuntime(
	dataDir string,
	homeFn func() (string, error),
	getBots func() appdaemon.BotsService,
	getChat func() appdaemon.ChatService,
	publishLive func(kind string, payload any),
) (*appmcp.Runtime, error) {
	ports := mcptools.Ports{Redactor: redaction.Policy{}}
	if getBots != nil {
		proxy := lazyDaemonBotsPort{get: getBots}
		ports.BotMemory = proxy
		ports.BotProfiles = proxy
	}
	if getChat != nil {
		ports.BotMessenger = lazyDaemonChatPort{get: getChat}
	}
	return appmcp.NewRuntime(appmcp.Config{
		DataDir:     dataDir,
		Transport:   transport.Adapter{},
		Registry:    mcptools.NewRegistry(ports),
		PublishLive: publishLive,
		HomeDir:     homeFn,
	})
}

func wireDaemonMCPStorePorts(
	rt *appmcp.Runtime,
	store *turso.Store,
	projectsSvc projects.Service,
	botsSvc *appbots.Service,
	chatSvc *appchat.Service,
	approvalsSvc *appapprovals.Service,
	assistantSvc *appassistant.Service,
	terminalsSvc *appterminal.Service,
	browserSvc *appbrowser.Service,
	visualsSvc *appvisuals.Service,
	voiceSvc *appvoice.Service,
	pmSvc *apppm.Service,
	watchersSvc *appwatchers.Service,
	pluginsSvc *appplugins.Service,
) {
	if rt == nil || store == nil {
		return
	}
	pSvc := projectsvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
	}
	resolver := catalogPathResolver{catalog: projectsSvc}
	rt.Registry().UpdatePorts(func(p *mcptools.Ports) {
		p.MemoryReader = store.MemoryReader()
		p.SnapshotReader = memoryinfra.NewWorkspaceSnapshots(nil)
		p.SnapshotRefFor = func(projectID string) compose.SnapshotRef {
			path, ok, err := resolver.ProjectCanonicalPath(context.Background(), projectID)
			if err != nil || !ok {
				return ""
			}
			return compose.SnapshotRef(path)
		}
		p.MemoryProposer = records.Service{Store: store.MemoryRecords(), Snapshot: memoryinfra.NewWorkspaceSnapshots(nil)}
		p.NoteStore = store.Notes()
		p.TodoStore = store.Todos()
		p.HandoverStore = store.Handovers()
		p.VerificationStore = store.Verifications()
		p.ProjectWriter = pSvc
		if botsSvc != nil {
			p.BotMemory = *botsSvc
			p.BotProfiles = *botsSvc
		}
		if chatSvc != nil {
			p.BotMessenger = chatSvc
		}
		if approvalsSvc != nil {
			p.ApprovalGate = approvalsSvc
		}
		if assistantSvc != nil {
			p.Assistant = assistantSvc
		}
		if terminalsSvc != nil {
			p.Terminals = terminalsSvc
		}
		if browserSvc != nil {
			p.Browser = browserSvc
		}
		if visualsSvc != nil {
			p.Visuals = visualsSvc
		}
		if voiceSvc != nil {
			p.Voice = voiceSvc
		}
		if pmSvc != nil {
			p.PM = pmSvc
		}
		if watchersSvc != nil {
			p.Watchers = watchersSvc
		}
		if pluginsSvc != nil {
			p.Plugins = pluginsSvc
		}
	})
}
