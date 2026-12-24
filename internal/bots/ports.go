package bots

import "context"

// LocalStore reads and atomically writes user-local bot definitions, SOUL.md,
// 2-layer MEMORY.md files, user SKILL.md files, user groups, and local
// harness/model mappings under ~/.conduit/.
type LocalStore interface {
	LoadUserBots(ctx context.Context) ([]BotProfile, error)
	WriteUserBotProfile(ctx context.Context, profile BotProfile) (filePath string, err error)
	DeleteUserBotProfile(ctx context.Context, botID BotID) error
	LoadUserGroups(ctx context.Context) ([]BotGroup, error)
	LoadUserSkills(ctx context.Context) ([]Skill, error)
	LoadBotSkills(ctx context.Context, botID BotID) ([]Skill, error)

	ReadSoul(ctx context.Context, botID BotID) (content string, found bool, err error)
	WriteSoul(ctx context.Context, botID BotID, content string) (filePath string, err error)

	WriteUserSkill(ctx context.Context, skill Skill) (filePath string, err error)
	WriteBotSkill(ctx context.Context, botID BotID, skill Skill) (filePath string, err error)

	ReadMemoryFile(ctx context.Context, botID BotID, scope MemoryScope, projectID string) (content string, filePath string, found bool, err error)
	WriteMemoryFile(ctx context.Context, botID BotID, scope MemoryScope, projectID string, content string) (filePath string, err error)

	ReadLocalMappings(ctx context.Context) (LocalMappingConfig, bool, error)
	WriteLocalMappings(ctx context.Context, cfg LocalMappingConfig) error
}

// RepoLoader scans a project's <repo>/.conduit/ directory safely (rejecting
// symlink escapes and malformed definitions) and computes a deterministic
// SHA-256 manifest fingerprint over all files under .conduit/.
type RepoLoader interface {
	LoadRepoManifest(ctx context.Context, repoRoot string) (RepoManifest, error)
}

// TrustStore persists human trust decisions for <repo>/.conduit/ manifests.
type TrustStore interface {
	GetRepoTrust(ctx context.Context, projectID string) (RepoTrustRecord, bool, error)
	UpsertRepoTrust(ctx context.Context, rec RepoTrustRecord) (RepoTrustRecord, error)
}

// MemoryHistoryStore persists immutable redacted revisions of 2-layer Bot Memory.
type MemoryHistoryStore interface {
	LatestBotMemoryRevision(ctx context.Context, botID BotID, scope MemoryScope, projectID string) (BotMemoryRevision, bool, error)
	ListBotMemoryRevisions(ctx context.Context, botID BotID, scope MemoryScope, projectID string, limit int) ([]BotMemoryRevision, error)
	GetBotMemoryRevision(ctx context.Context, botID BotID, scope MemoryScope, projectID string, version int64) (BotMemoryRevision, bool, error)
	AppendBotMemoryRevision(ctx context.Context, rev BotMemoryRevision) (BotMemoryRevision, error)
}

// ProjectPathResolver resolves a project_id to its canonical repository path.
// Optional when callers pass repo roots directly or operate in global scope.
type ProjectPathResolver interface {
	ProjectCanonicalPath(ctx context.Context, projectID string) (string, bool, error)
}
