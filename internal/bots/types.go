// Package bots owns Conduit's Orca-style bot profile domain models, strict
// YAML and SKILL.md frontmatter codecs, embedded default bots/skills/groups,
// deterministic Bot Context rendering, and consumer-side persistence ports.
// It performs no filesystem, process, or database I/O.
package bots

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// Domain bounds shared with Turso schema v4 CHECK constraints.
const (
	MaxIdentityBytes  = 256
	MaxSummaryBytes   = 4096
	MaxBotMemoryBytes = rules.DefaultMaxBotMemoryBytes // 64 KiB
	MaxSoulBytes      = 64 * 1024
	MaxSkillBytes     = 128 * 1024
	MaxYAMLFileBytes  = 64 * 1024
)

// Type aliases re-exported from internal/bots/rules (owner -> rules).
type (
	BotID                = rules.BotID
	SkillID              = rules.SkillID
	GroupID              = rules.GroupID
	ModelTier            = rules.ModelTier
	ProfileSource        = rules.ProfileSource
	MemoryScope          = rules.MemoryScope
	MemoryActor          = rules.MemoryActor
	TrustStatus          = rules.TrustStatus
	TriggerKind          = rules.TriggerKind
	HarnessTarget        = rules.HarnessTarget
	MappingSource        = rules.MappingSource
	RepoTrustDecision    = rules.RepoBotTrustDecision
	RepoTrustKind        = rules.RepoTrustDecisionKind
	MemoryUpdateDecision = rules.BotMemoryUpdateDecision
	MemoryUpdateKind     = rules.BotMemoryUpdateKind
	MappingDecision      = rules.HarnessMappingDecision
	MappingKind          = rules.HarnessMappingKind
)

const (
	TierFast      = rules.TierFast
	TierBalanced  = rules.TierBalanced
	TierReasoning = rules.TierReasoning

	SourceBuiltin = rules.SourceBuiltin
	SourceUser    = rules.SourceUser
	SourceRepo    = rules.SourceRepo

	MemoryScopeGlobal  = rules.MemoryScopeGlobal
	MemoryScopeProject = rules.MemoryScopeProject

	MemoryActorHuman         = rules.MemoryActorHuman
	MemoryActorBot           = rules.MemoryActorBot
	MemoryActorHumanExternal = rules.MemoryActorHumanExternal

	TrustStatusUntrusted = rules.TrustStatusUntrusted
	TrustStatusTrusted   = rules.TrustStatusTrusted
	TrustStatusRevoked   = rules.TrustStatusRevoked

	TriggerCron       = rules.TriggerCron
	TriggerFileChange = rules.TriggerFileChange
	TriggerGitEvent   = rules.TriggerGitEvent
	TriggerPREvent    = rules.TriggerPREvent

	TrustNotRequired        = rules.TrustNotRequired
	TrustAllowed            = rules.TrustAllowed
	TrustUntrustedBlocked   = rules.TrustUntrustedBlocked
	TrustFingerprintChanged = rules.TrustFingerprintChanged
	TrustRevoked            = rules.TrustRevoked
	TrustInvalidFacts       = rules.TrustInvalidFacts

	MemoryUpdateAllowed             = rules.MemoryUpdateAllowed
	MemoryUpdateNoOp                = rules.MemoryUpdateNoOp
	MemoryUpdateCrossBotDenied      = rules.MemoryUpdateCrossBotDenied
	MemoryUpdateCrossProjectDenied  = rules.MemoryUpdateCrossProjectDenied
	MemoryUpdateUntrustedRepoDenied = rules.MemoryUpdateUntrustedRepoDenied
	MemoryUpdateScopeInvalid        = rules.MemoryUpdateScopeInvalid
	MemoryUpdateSizeExceeded        = rules.MemoryUpdateSizeExceeded
	MemoryUpdateConflict            = rules.MemoryUpdateConflict
	MemoryUpdateInvalidFacts        = rules.MemoryUpdateInvalidFacts

	MappingResolved     = rules.MappingResolved
	MappingUnresolved   = rules.MappingUnresolved
	MappingInvalidEntry = rules.MappingInvalidEntry
	MappingInvalidFacts = rules.MappingInvalidFacts
)

var (
	ErrInvalidDefinition = errors.New("bots: invalid definition")
	ErrNotFound          = errors.New("bots: not found")
	ErrVersionConflict   = errors.New("bots: version conflict")
	ErrUntrustedRepo     = errors.New("bots: repository .conduit/ configuration is not trusted")
	ErrAccessDenied      = errors.New("bots: access denied")
	ErrSizeExceeded      = errors.New("bots: content exceeds maximum size")
	ErrUnresolvedMapping = errors.New("bots: no local harness/model mapping configured")
	ErrSymlinkEscape     = errors.New("bots: symlink escapes allowed root directory")
)

// ContentHash computes the canonical "sha256:<64 lowercase hex>" digest.
func ContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// AutoTrigger declares an optional event/schedule trigger on a bot profile.
// Execution of triggers belongs to CON-20; CON-5 parses, validates, and blocks
// them under untrusted repos.
type AutoTrigger struct {
	Kind        TriggerKind `yaml:"kind" json:"kind"`
	Spec        string      `yaml:"spec" json:"spec"`
	Description string      `yaml:"description,omitempty" json:"description,omitempty"`
	Enabled     bool        `yaml:"enabled,omitempty" json:"enabled"`
}

// BotScheduleSettings holds Orca-inspired periodic look-around, memory upkeep,
// and stale-item thresholds configured per bot.
type BotScheduleSettings struct {
	LookAroundEnabled   bool   `yaml:"look_around_enabled,omitempty" json:"look_around_enabled"`
	LookAroundInterval  string `yaml:"look_around_interval,omitempty" json:"look_around_interval,omitempty"`
	MemoryUpkeepEnabled bool   `yaml:"memory_upkeep_enabled,omitempty" json:"memory_upkeep_enabled"`
	MemoryUpkeepCadence string `yaml:"memory_upkeep_cadence,omitempty" json:"memory_upkeep_cadence,omitempty"`
	StaleAfterDays      int    `yaml:"stale_after_days,omitempty" json:"stale_after_days,omitempty"`
}

// BotNotificationSettings controls per-bot desktop/system notification triggers.
type BotNotificationSettings struct {
	MuteAll         bool `yaml:"mute_all,omitempty" json:"mute_all"`
	NeedsPermission bool `yaml:"needs_permission,omitempty" json:"needs_permission"`
	TaskComplete    bool `yaml:"task_complete,omitempty" json:"task_complete"`
	CouldntFinish   bool `yaml:"couldnt_finish,omitempty" json:"couldnt_finish"`
}

// DefaultBotNotificationSettings returns the default enabled alert triggers.
func DefaultBotNotificationSettings() BotNotificationSettings {
	return BotNotificationSettings{
		MuteAll:         false,
		NeedsPermission: true,
		TaskComplete:    true,
		CouldntFinish:   true,
	}
}

// BotProfile is one layer's definition of a bot (builtin, user, or repo).
type BotProfile struct {
	ID                 BotID                    `yaml:"id,omitempty" json:"id"`
	Name               string                   `yaml:"name,omitempty" json:"name"`
	Avatar             string                   `yaml:"avatar,omitempty" json:"avatar,omitempty"`
	AvatarImage        string                   `yaml:"avatar_image,omitempty" json:"avatar_image,omitempty"`
	Description        string                   `yaml:"description,omitempty" json:"description,omitempty"`
	Role               domainmcp.Role           `yaml:"role,omitempty" json:"role"`
	RecommendedTier    ModelTier                `yaml:"recommended_tier,omitempty" json:"recommended_tier,omitempty"`
	ProjectScope       string                   `yaml:"project_scope,omitempty" json:"project_scope,omitempty"`
	ExcludedProjects   []string                 `yaml:"excluded_projects,omitempty" json:"excluded_projects,omitempty"`
	AccessPolicy       string                   `yaml:"access_policy,omitempty" json:"access_policy,omitempty"`
	Skills             []SkillID                `yaml:"skills,omitempty" json:"skills,omitempty"`
	Groups             []GroupID                `yaml:"groups,omitempty" json:"groups,omitempty"`
	ExtraCapabilities  []domainmcp.Capability   `yaml:"extra_capabilities,omitempty" json:"extra_capabilities,omitempty"`
	DeniedCapabilities []domainmcp.Capability   `yaml:"denied_capabilities,omitempty" json:"denied_capabilities,omitempty"`
	WorkspaceWritable  *bool                    `yaml:"workspace_writable,omitempty" json:"workspace_writable,omitempty"`
	AutoTriggers       []AutoTrigger            `yaml:"auto_triggers,omitempty" json:"auto_triggers,omitempty"`
	Schedule           *BotScheduleSettings     `yaml:"schedule,omitempty" json:"schedule,omitempty"`
	Notifications      *BotNotificationSettings `yaml:"notifications,omitempty" json:"notifications,omitempty"`
	Enabled            *bool                    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Soul               string                   `yaml:"-" json:"soul"`
	Source             ProfileSource            `yaml:"-" json:"source"`
}

// EffectiveBotProfile is the merged, trust-evaluated, locally-mapped bot view
// ready for presentation, execution, and MCP lease minting.
type EffectiveBotProfile struct {
	ID                    BotID                   `json:"id"`
	Handle                string                  `json:"handle"`
	Name                  string                  `json:"name"`
	Avatar                string                  `json:"avatar,omitempty"`
	AvatarImage           string                  `json:"avatar_image,omitempty"`
	Description           string                  `json:"description,omitempty"`
	Role                  domainmcp.Role          `json:"role"`
	RecommendedTier       ModelTier               `json:"recommended_tier,omitempty"`
	ProjectScope          string                  `json:"project_scope,omitempty"`
	ExcludedProjects      []string                `json:"excluded_projects,omitempty"`
	AccessPolicy          string                  `json:"access_policy"`
	Skills                []SkillID               `json:"skills,omitempty"`
	Groups                []GroupID               `json:"groups,omitempty"`
	Soul                  string                  `json:"soul"`
	PrimarySource         ProfileSource           `json:"primary_source"`
	IsBuiltin             bool                    `json:"is_builtin"`
	HasUserOverride       bool                    `json:"has_user_override"`
	HasRepoOverride       bool                    `json:"has_repo_override"`
	Enabled               bool                    `json:"enabled"`
	EffectiveCapabilities []domainmcp.Capability  `json:"effective_capabilities"`
	DeniedCapabilities    []domainmcp.Capability  `json:"denied_capabilities"`
	WorkspaceWritable     bool                    `json:"workspace_writable"`
	AutoTriggers          []AutoTrigger           `json:"auto_triggers,omitempty"`
	AutoTriggersAllowed   bool                    `json:"auto_triggers_allowed"`
	Schedule              BotScheduleSettings     `json:"schedule"`
	Notifications         BotNotificationSettings `json:"notifications"`
	Trust                 RepoTrustDecision       `json:"trust"`
	Mapping               MappingDecision         `json:"mapping"`
}

// EnabledForProject reports whether this effective bot is active for projectID,
// honoring global enabled state, single-project scope, and per-project exclusions.
func (e EffectiveBotProfile) EnabledForProject(projectID string) bool {
	if !e.Enabled {
		return false
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" || pid == "__global__" {
		return true
	}
	scope := strings.TrimSpace(e.ProjectScope)
	if scope != "" && scope != "all" && scope != pid {
		return false
	}
	return !slices.Contains(e.ExcludedProjects, pid)
}

// BotGroup groups bots under an @-addressable team handle (e.g. @dev-squad).
type BotGroup struct {
	ID          GroupID       `yaml:"id" json:"id"`
	Name        string        `yaml:"name" json:"name"`
	Description string        `yaml:"description,omitempty" json:"description,omitempty"`
	Members     []BotID       `yaml:"members" json:"members"`
	Source      ProfileSource `yaml:"-" json:"source"`
}

// SkillScope identifies whether a user-managed SKILL.md is shared globally
// across all bots (~/.conduit/skills/) or private to a single bot
// (~/.conduit/bots/<bot-id>/skills/).
type SkillScope string

const (
	SkillScopeGlobal SkillScope = "global"
	SkillScopeBot    SkillScope = "bot"
)

// Skill represents one parsed SKILL.md document (YAML frontmatter + Markdown body).
type Skill struct {
	ID           SkillID          `yaml:"id,omitempty" json:"id"`
	Name         string           `yaml:"name" json:"name"`
	Description  string           `yaml:"description" json:"description"`
	SlashCommand string           `yaml:"slash_command,omitempty" json:"slash_command,omitempty"`
	Roles        []domainmcp.Role `yaml:"roles,omitempty" json:"roles,omitempty"`
	Tags         []string         `yaml:"tags,omitempty" json:"tags,omitempty"`
	Body         string           `yaml:"-" json:"body"`
	Source       ProfileSource    `yaml:"-" json:"source"`
	OwnerBotID   BotID            `yaml:"-" json:"owner_bot_id,omitempty"`
}

// BotMemoryDocument represents the current state of one layer of Bot Memory.
type BotMemoryDocument struct {
	BotID                  BotID       `json:"bot_id"`
	Scope                  MemoryScope `json:"scope"`
	ProjectID              string      `json:"project_id,omitempty"`
	FilePath               string      `json:"file_path,omitempty"`
	Content                string      `json:"content"`
	ContentHash            string      `json:"content_hash"`
	Version                int64       `json:"version"`
	RedactionPolicyVersion string      `json:"redaction_policy_version,omitempty"`
	UpdatedAt              time.Time   `json:"updated_at,omitempty"`
}

// BotMemoryRevision records one historical redacted version of Bot Memory.
type BotMemoryRevision struct {
	ID                     string      `json:"id"`
	BotID                  BotID       `json:"bot_id"`
	Scope                  MemoryScope `json:"scope"`
	ProjectID              string      `json:"project_id,omitempty"`
	Version                int64       `json:"version"`
	Content                string      `json:"content"`
	ContentHash            string      `json:"content_hash"`
	Actor                  MemoryActor `json:"actor"`
	Summary                string      `json:"summary,omitempty"`
	RedactionPolicyVersion string      `json:"redaction_policy_version"`
	CreatedAt              time.Time   `json:"created_at"`
}

// RepoManifest captures everything discovered inside <repo>/.conduit/.
type RepoManifest struct {
	Present      bool          `json:"present"`
	RepoRoot     string        `json:"repo_root,omitempty"`
	ManifestHash string        `json:"manifest_hash,omitempty"`
	Files        []string      `json:"files,omitempty"`
	Bots         []BotProfile  `json:"bots,omitempty"`
	Groups       []BotGroup    `json:"groups,omitempty"`
	Skills       []Skill       `json:"skills,omitempty"`
}

// RepoTrustRecord is the persisted human trust approval/revocation for one
// project's .conduit/ manifest.
type RepoTrustRecord struct {
	ProjectID         string      `json:"project_id"`
	CanonicalPath     string      `json:"canonical_path"`
	ManifestHash      string      `json:"manifest_hash"`
	Status            TrustStatus `json:"status"`
	AllowWrite        bool        `json:"allow_write"`
	AllowShell        bool        `json:"allow_shell"`
	AllowAutoTriggers bool        `json:"allow_auto_triggers"`
	ApprovedAt        *time.Time  `json:"approved_at,omitempty"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

// LocalMappingEntry is the YAML/JSON wire format for one local harness/model target.
type LocalMappingEntry struct {
	HarnessID           configuration.HarnessID `yaml:"harness_id" json:"harness_id"`
	ProviderID          string                  `yaml:"provider_id,omitempty" json:"provider_id,omitempty"`
	ModelID             string                  `yaml:"model_id" json:"model_id"`
	Variant             string                  `yaml:"variant,omitempty" json:"variant,omitempty"`
	SpeedMode           string                  `yaml:"speed_mode,omitempty" json:"speed_mode,omitempty"`
	ContextWindowTokens int64                   `yaml:"context_window_tokens,omitempty" json:"context_window_tokens,omitempty"`
}

// ToTarget converts a wire entry into a rules.HarnessTarget.
func (e LocalMappingEntry) ToTarget() HarnessTarget {
	return HarnessTarget{
		HarnessID:           e.HarnessID,
		ProviderID:          e.ProviderID,
		ModelID:             e.ModelID,
		Variant:             e.Variant,
		SpeedMode:           e.SpeedMode,
		ContextWindowTokens: e.ContextWindowTokens,
	}
}

// ProjectMappingOverrides holds per-project local overrides in ~/.conduit/bot-mappings.yaml.
type ProjectMappingOverrides struct {
	Bots map[BotID]LocalMappingEntry `yaml:"bots,omitempty" json:"bots,omitempty"`
}

// LocalMappingConfig is the schema for ~/.conduit/bot-mappings.yaml (local-only, never in Git).
type LocalMappingConfig struct {
	SchemaVersion int                                `yaml:"schema_version" json:"schema_version"`
	Tiers         map[ModelTier]LocalMappingEntry    `yaml:"tiers,omitempty" json:"tiers,omitempty"`
	Bots          map[BotID]LocalMappingEntry        `yaml:"bots,omitempty" json:"bots,omitempty"`
	Projects      map[string]ProjectMappingOverrides `yaml:"projects,omitempty" json:"projects,omitempty"`
}

// CurrentMappingSchemaVersion is the supported schema version for bot-mappings.yaml.
const CurrentMappingSchemaVersion = 1
