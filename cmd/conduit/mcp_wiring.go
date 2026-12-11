package main

import (
	"path/filepath"
	"strings"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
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

func buildCLIMCPRuntime(homeDir, resolvedWorkspace string, homeFn func() (string, error), store *turso.Store) (*appmcp.Runtime, error) {
	pSvc := projectsvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
	}
	mcpReg := mcptools.NewRegistry(mcptools.Ports{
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
	})
	return appmcp.NewRuntime(appmcp.Config{
		DataDir:   filepath.Join(homeDir, ".conduit"),
		Transport: transport.Adapter{},
		Registry:  mcpReg,
		Events:    store.Events(),
		HomeDir:   homeFn,
	})
}

func buildDaemonMCPRuntime(dataDir string, homeFn func() (string, error), publishLive func(kind string, payload any)) (*appmcp.Runtime, error) {
	return appmcp.NewRuntime(appmcp.Config{
		DataDir:     dataDir,
		Transport:   transport.Adapter{},
		Registry:    mcptools.NewRegistry(mcptools.Ports{Redactor: redaction.Policy{}}),
		PublishLive: publishLive,
		HomeDir:     homeFn,
	})
}
