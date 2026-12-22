package main

import (
	"context"
	"path/filepath"
	"strings"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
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
	ports := mcptools.Ports{
		MemoryReader:      store.MemoryReader(),
		SnapshotReader:    memoryinfra.NewWorkspaceSnapshots(nil),
		SnapshotRefFor:    func(string) compose.SnapshotRef { return compose.SnapshotRef(resolvedWorkspace) },
		MemoryProposer:    records.Service{Store: store.MemoryRecords()},
		NoteStore:         store.Notes(),
		TodoStore:         store.Todos(),
		HandoverStore:     store.Handovers(),
		VerificationStore: store.Verifications(),
		ProjectWriter:     pSvc,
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
