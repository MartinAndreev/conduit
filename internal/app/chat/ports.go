package chat

import (
	"context"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/harnesses/registry"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// BotCatalogPort reads effective bots, groups, and skills for routing and `/`
// slash-command resolution. Satisfied by internal/app/bots.Service.
type BotCatalogPort interface {
	ListBots(ctx context.Context, ref appbots.ProjectRef) ([]bots.EffectiveBotProfile, error)
	GetBot(ctx context.Context, rawBotID string, ref appbots.ProjectRef) (bots.EffectiveBotProfile, error)
	ListGroups(ctx context.Context, ref appbots.ProjectRef) ([]bots.BotGroup, error)
	ListSkills(ctx context.Context, ref appbots.ProjectRef) ([]bots.Skill, error)
}

// GroupChatDefaultsPort reads the global group chat addressing setting.
type GroupChatDefaultsPort interface {
	ChatDefaults() (domain.GroupChatDefaults, error)
}

// WorktreeTurnLease is the optional fenced worktree assignment for one bot turn.
type WorktreeTurnLease struct {
	WorktreeID   string
	WorkspaceDir string
	BranchName   string
	Role         string
	Dirty        bool
	BaseCommit   string
	// InPlace means that the bot writes in the project folder itself, because the
	// project has no git history.
	InPlace bool
	Release func()
}

// WorktreeAllocatorPort allocates hybrid integration/child worktrees for bot
// turns inside a project thread (CON-8 / spec 017).
type WorktreeAllocatorPort interface {
	AllocateForBotTurn(ctx context.Context, projectID, threadID, botID string, role domainmcp.Role, writable bool, parallelWriterCount int, repoOverride string) (WorktreeTurnLease, bool, error)
}

// BotTurnRequest supplies all isolated inputs for executing one bot turn in a
// group chat, Thread Private DM, or Global Bot Home Chat.
type BotTurnRequest struct {
	Conversation   domain.Conversation
	Bot            bots.EffectiveBotProfile
	WorkspaceDir   string
	WorktreeID     string
	BaseCommit     string
	ScopeKind           domainmcp.ScopeKind
	HistoryContext      string
	DeltaHistoryContext string
	ForceHistoryContext bool
	DisablePooling      bool
	DisableMCP          bool
	DisableMemory       bool
	// ReadOnly narrows a turn that only produces text, such as a suggestion or a
	// summary, whatever the bot itself may do.
	ReadOnly            bool
	Prompt              string
	Parts          []provider.InputPart
	ActiveSkills   []bots.SkillID
	Attachments    []domain.Attachment
	HopDepth       int
	// Unattended marks a turn that no human started, so nobody can approve what
	// its harness asks for.
	Unattended     bool
	OnEvent        func(provider.ProviderEvent)
}

// BotTurnResult is the structured outcome of executing one bot turn.
type BotTurnResult struct {
	ReplyText         string
	SessionID         string
	RunID             string
	Collapsible       []domain.CollapsibleEntry
	Capabilities      provider.CapabilitySnapshot
	ReusedWarmSession bool
	Usage             domain.TurnTokenUsage
	ContextReport     *provider.ContextUsageReport
	RateLimit         *appexec.RateLimitInfo
	DeniedPermissions []appexec.DeniedPermission
}

// BotTurnExecutor executes one bot turn against a resolved harness provider.
type BotTurnExecutor interface {
	RunBotTurn(ctx context.Context, req BotTurnRequest) (BotTurnResult, error)
}

// SteerableBotExecutor is an optional extension implemented by executors backed
// by a warm SessionPool, supporting live mid-turn steering and cache eviction
// on pause/cancel/compaction.
type SteerableBotExecutor interface {
	TrySteerBotTurn(ctx context.Context, req BotTurnRequest) (steered bool, err error)
	EvictConversationSessions(conversationID string)
	EvictThreadSessions(projectID, threadID string)
	EvictAllSessions()
}

// BotSessionInspector is an optional extension implemented by executors backed
// by a warm SessionPool for per-bot session inspection and targeted eviction.
type BotSessionInspector interface {
	EvictConversationBotSession(conversationID, botID string) int
	HasConversationBotSession(conversationID, botID string) bool
}

// ModelContextLimitPort resolves real model context window sizes from local
// harness CLI catalogs (e.g. Claude model-catalog runtime.max_input_tokens,
// Codex models_cache.json context_window).
type ModelContextLimitPort interface {
	ResolveModelContextWindow(ctx context.Context, harnessID configuration.HarnessID, modelID string) int64
}

// HarnessCapabilityInfo reports attachment-delivery capabilities for a bot's
// resolved local harness before a turn is dispatched.
type HarnessCapabilityInfo struct {
	HarnessID            string
	ImageSupport         provider.SupportState
	ArtifactRefSupported bool
}

// HarnessCapabilityInspector resolves attachment/image capabilities for a bot.
type HarnessCapabilityInspector interface {
	InspectBotCapabilities(ctx context.Context, bot bots.EffectiveBotProfile) HarnessCapabilityInfo
}

// MemoryAuditTrigger executes a read-only project memory audit when `/audit-memory`
// is invoked from a project chat.
type MemoryAuditTrigger interface {
	TriggerMemoryAudit(ctx context.Context, projectID, workspaceDir string) (summary string, err error)
}

// MemoryDistillProposal is one candidate durable project memory extracted from
// a thread conversation by the assistant distiller.
type MemoryDistillProposal struct {
	Category string `json:"category"`
	Content  string `json:"content"`
	FilePath string `json:"file_path,omitempty"`
}

// MemoryDistillStore reads existing project memories for deduplication and
// persists distilled proposals into the Project Memory review queue.
type MemoryDistillStore interface {
	ListProjectMemorySummaries(ctx context.Context, projectID string) ([]string, error)
	RecordDistilledProposals(ctx context.Context, projectID, threadID, author string, items []MemoryDistillProposal) (created int, skipped int, err error)
}

// DefaultHarnessCapabilityInspector queries the harness registry's adapter-owned
// CapabilitySnapshot (single owner for supported variants) via SupportFor.
type DefaultHarnessCapabilityInspector struct {
	Factory registry.Factory
}

func (i DefaultHarnessCapabilityInspector) InspectBotCapabilities(ctx context.Context, bot bots.EffectiveBotProfile) HarnessCapabilityInfo {
	if bot.Mapping.Kind != bots.MappingResolved {
		return HarnessCapabilityInfo{
			HarnessID:            "unmapped",
			ImageSupport:         provider.SupportUnknown,
			ArtifactRefSupported: false,
		}
	}
	hid := bot.Mapping.Target.HarnessID
	snap, err := i.Factory.BaselineCapabilities(ctx, hid, configuration.Config{})
	if err != nil {
		return HarnessCapabilityInfo{
			HarnessID:            string(hid),
			ImageSupport:         provider.SupportUnknown,
			ArtifactRefSupported: false,
		}
	}
	imgSupport := snap.SupportFor(provider.CapabilityInputImage)
	return HarnessCapabilityInfo{
		HarnessID:            string(hid),
		ImageSupport:         imgSupport,
		ArtifactRefSupported: imgSupport == provider.SupportSupported,
	}
}
