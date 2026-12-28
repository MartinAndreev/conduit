// Package workspace wires Conduit's Workbench CQRS query and command handlers
// without becoming a second owner of their business flows.
package workspace

import (
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

// Config injects concrete ports for Workbench CQRS wiring.
type Config struct {
	Projects              queries.ProjectRootResolver
	FS                    domain.FilesystemPort
	Git                   domain.GitDiffPort
	WorktreeCache         projectstate.WorktreeCacheStore
	Todos                 projectstate.TodoStore
	Handovers             projectstate.HandoverStore
	Notes                 projectstate.NoteStore
	Verifications         projectstate.VerificationStore
	Telemetry             projectstate.TelemetryStore
	CrossLinks            projectstate.CrossLinkStore
	Memory                compose.MemoryReader
	MemoryRecords         records.Store
	ProposalQueue         proposals.QueueReader
	AuditSuggestions      audit.SuggestionReader
	SuggestionConfirm     audit.ConfirmationStore
	MemoryDeletion        deletion.Store
	MemorySnapshot        compose.SnapshotReader
	StateService          projectstatesvc.Service
	HarnessCatalog        queries.HarnessCatalogPort
	LocalUsage            queries.LocalHarnessUsagePort
	Now                   func() time.Time
	PublishLive           func(kind string, payload any)
}

// Queries groups all read-only, side-effect-free Workbench query handlers.
type Queries struct {
	Files     queries.FilesHandler
	Changes   queries.ChangesHandler
	Todos     queries.TodosHandler
	Memory    queries.MemoryHandler
	Notes     queries.NotesHandler
	PRs       queries.PRsHandler
	Quota     queries.QuotaHandler
	Harnesses queries.HarnessesHandler
}

// Commands groups all state-mutating Workbench command handlers.
type Commands struct {
	Files  commands.FilesHandler
	Git    commands.GitHandler
	Todos  commands.TodosHandler
	Notes  commands.NotesHandler
	Memory commands.MemoryHandler
}

// Workbench exposes segregated Queries and Commands for HTTP/RPC controllers.
type Workbench struct {
	Queries  Queries
	Commands Commands
}

// NewWorkbench wires the segregated Workbench query and command handlers.
func NewWorkbench(cfg Config) *Workbench {
	roots := queries.WorktreeRootResolver{
		Projects:      cfg.Projects,
		WorktreeCache: cfg.WorktreeCache,
	}
	var writer domain.FileWriterPort
	if w, ok := cfg.FS.(domain.FileWriterPort); ok {
		writer = w
	}
	var searcher domain.FileSearchPort
	if s, ok := cfg.FS.(domain.FileSearchPort); ok {
		searcher = s
	}
	var gitWriter domain.GitWritePort
	if gw, ok := cfg.Git.(domain.GitWritePort); ok {
		gitWriter = gw
	}
	return &Workbench{
		Queries: Queries{
			Files:   queries.FilesHandler{Roots: roots, FS: cfg.FS, Search: searcher},
			Changes: queries.ChangesHandler{Roots: roots, Git: cfg.Git},
			Todos:   queries.TodosHandler{Todos: cfg.Todos, Handovers: cfg.Handovers},
			Memory: queries.MemoryHandler{
				Roots:            roots,
				Memory:           cfg.Memory,
				ProposalQueue:    cfg.ProposalQueue,
				AuditSuggestions: cfg.AuditSuggestions,
				Snapshot:         cfg.MemorySnapshot,
			},
			Notes: queries.NotesHandler{
				Notes:      cfg.Notes,
				CrossLinks: cfg.CrossLinks,
			},
			PRs: queries.PRsHandler{
				WorktreeCache: cfg.WorktreeCache,
				Verifications: cfg.Verifications,
				CrossLinks:    cfg.CrossLinks,
			},
			Quota: queries.QuotaHandler{
				Telemetry:    cfg.Telemetry,
				StateService: cfg.StateService,
				LocalUsage:   cfg.LocalUsage,
				Now:          cfg.Now,
			},
			Harnesses: queries.HarnessesHandler{
				Catalog: cfg.HarnessCatalog,
			},
		},
		Commands: Commands{
			Files: commands.FilesHandler{
				Roots:       roots,
				Writer:      writer,
				PublishLive: cfg.PublishLive,
			},
			Git: commands.GitHandler{
				Roots:       roots,
				Git:         gitWriter,
				PublishLive: cfg.PublishLive,
			},
			Todos: commands.TodosHandler{
				Todos:        cfg.Todos,
				StateService: cfg.StateService,
				Now:          cfg.Now,
				PublishLive:  cfg.PublishLive,
			},
			Notes: commands.NotesHandler{
				Notes:        cfg.Notes,
				CrossLinks:   cfg.CrossLinks,
				StateService: cfg.StateService,
				Now:          cfg.Now,
				PublishLive:  cfg.PublishLive,
			},
			Memory: commands.MemoryHandler{
				Records:       cfg.MemoryRecords,
				Deletion:      cfg.MemoryDeletion,
				Confirmations: cfg.SuggestionConfirm,
				Snapshot:      cfg.MemorySnapshot,
				Now:           cfg.Now,
				PublishLive:   cfg.PublishLive,
			},
		},
	}
}
