package rules

import (
	"fmt"
	"strings"
	"time"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// DefaultMaxBotMemoryBytes bounds one Bot Memory Markdown document (64 KiB).
const DefaultMaxBotMemoryBytes = 64 * 1024

// BotMemoryUpdateKind classifies the outcome of DecideBotMemoryUpdate.
type BotMemoryUpdateKind string

const (
	MemoryUpdateAllowed             BotMemoryUpdateKind = "allowed"
	MemoryUpdateNoOp                BotMemoryUpdateKind = "no_op"
	MemoryUpdateCrossBotDenied      BotMemoryUpdateKind = "cross_bot_denied"
	MemoryUpdateCrossProjectDenied  BotMemoryUpdateKind = "cross_project_denied"
	MemoryUpdateUntrustedRepoDenied BotMemoryUpdateKind = "untrusted_repo_denied"
	MemoryUpdateScopeInvalid        BotMemoryUpdateKind = "scope_invalid"
	MemoryUpdateSizeExceeded        BotMemoryUpdateKind = "size_exceeded"
	MemoryUpdateConflict            BotMemoryUpdateKind = "version_conflict"
	MemoryUpdateInvalidFacts        BotMemoryUpdateKind = "invalid_facts"
)

// BotMemoryUpdateFacts holds all explicit inputs for authorizing one write to
// global or per-project Bot Memory.
type BotMemoryUpdateFacts struct {
	Actor                  MemoryActor
	CallerBotID            BotID
	TargetBotID            BotID
	Scope                  MemoryScope
	LeaseScopeKind         mcprules.ScopeKind
	LeaseProjectID         string
	TargetProjectID        string
	RepoUntrusted          bool
	ExistingFound          bool
	ExistingVersion        int64
	ExistingContentHash    string
	HasExpectedVersion     bool
	ExpectedVersion        int64
	HasExpectedHash        bool
	ExpectedHash           string
	RedactedContent        string
	NewContentHash         string
	RedactionPolicyVersion string
	MaxBytes               int
	Now                    time.Time
}

// BotMemoryUpdateDecision is the typed outcome of DecideBotMemoryUpdate.
type BotMemoryUpdateDecision struct {
	Kind        BotMemoryUpdateKind
	Reason      string
	NextVersion int64
}

// DecideBotMemoryUpdate evaluates whether a human or bot may persist an update
// to global or per-project Bot Memory.
//
// Invariants:
//   - Content must already be redacted (RedactionPolicyVersion and sha256
//     NewContentHash are mandatory).
//   - A bot may update only its own Bot Memory (CallerBotID == TargetBotID).
//   - A bot running in an untrusted repository (.conduit/ not approved) is
//     blocked from mutating either global or project Bot Memory.
//   - Per-project Bot Memory strictly requires a non-empty TargetProjectID and,
//     for bot callers, a ScopeProjectThread lease bound to the exact same
//     ProjectID (preventing any cross-project leakage).
//   - Global Bot Memory forbids a non-empty TargetProjectID; a trusted bot may
//     update its own global Bot Memory from either ScopeGlobalHome or
//     ScopeProjectThread.
//   - Identical content hash against existing memory returns MemoryUpdateNoOp.
func DecideBotMemoryUpdate(f BotMemoryUpdateFacts) BotMemoryUpdateDecision {
	if !ValidMemoryActor(f.Actor) {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "unknown bot memory actor"}
	}
	if _, ok := NormalizeBotID(string(f.TargetBotID)); !ok {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "target bot_id is invalid"}
	}
	if !ValidMemoryScope(f.Scope) {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateScopeInvalid, Reason: "bot memory scope must be global or project"}
	}
	if f.Now.IsZero() {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "timestamp is required"}
	}
	if strings.TrimSpace(f.RedactionPolicyVersion) == "" || !IsValidContentHash(f.NewContentHash) {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "redaction policy version and sha256 content hash are required"}
	}
	if f.ExistingFound && f.ExistingVersion < 1 {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "existing memory version must be positive"}
	}

	// Scope shape checks.
	targetProject := strings.TrimSpace(f.TargetProjectID)
	if f.Scope == MemoryScopeProject && targetProject == "" {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateScopeInvalid, Reason: "project Bot Memory requires a non-empty project_id"}
	}
	if f.Scope == MemoryScopeGlobal && targetProject != "" {
		return BotMemoryUpdateDecision{Kind: MemoryUpdateScopeInvalid, Reason: "global Bot Memory must not carry a project_id"}
	}

	// Bot-specific authorization checks.
	if f.Actor == MemoryActorBot {
		if f.RepoUntrusted {
			return BotMemoryUpdateDecision{
				Kind:   MemoryUpdateUntrustedRepoDenied,
				Reason: "untrusted repository bots cannot modify Bot Memory until the repository is explicitly approved",
			}
		}
		callerNorm, callerOK := NormalizeBotID(string(f.CallerBotID))
		targetNorm, _ := NormalizeBotID(string(f.TargetBotID))
		if !callerOK || callerNorm != targetNorm {
			return BotMemoryUpdateDecision{
				Kind:   MemoryUpdateCrossBotDenied,
				Reason: "a bot may update only its own Bot Memory",
			}
		}
		if !mcprules.ValidScopeKind(f.LeaseScopeKind) {
			return BotMemoryUpdateDecision{Kind: MemoryUpdateInvalidFacts, Reason: "bot caller requires a valid MCP lease scope kind"}
		}
		if f.Scope == MemoryScopeProject {
			leaseProject := strings.TrimSpace(f.LeaseProjectID)
			if f.LeaseScopeKind != mcprules.ScopeProjectThread || leaseProject == "" {
				return BotMemoryUpdateDecision{
					Kind:   MemoryUpdateCrossProjectDenied,
					Reason: "updating project Bot Memory requires an active project_thread lease",
				}
			}
			if leaseProject != targetProject {
				return BotMemoryUpdateDecision{
					Kind:   MemoryUpdateCrossProjectDenied,
					Reason: "bot cannot update project Bot Memory belonging to another project",
				}
			}
		}
	}

	// Size bound check.
	maxBytes := f.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBotMemoryBytes
	}
	if len(f.RedactedContent) > maxBytes {
		return BotMemoryUpdateDecision{
			Kind:   MemoryUpdateSizeExceeded,
			Reason: fmt.Sprintf("bot memory content (%d bytes) exceeds maximum limit (%d bytes)", len(f.RedactedContent), maxBytes),
		}
	}

	// Optimistic concurrency checks.
	currentVersion := int64(0)
	if f.ExistingFound {
		currentVersion = f.ExistingVersion
	}
	if f.HasExpectedVersion && f.ExpectedVersion != currentVersion {
		return BotMemoryUpdateDecision{
			Kind:   MemoryUpdateConflict,
			Reason: fmt.Sprintf("bot memory version conflict: expected %d, current %d", f.ExpectedVersion, currentVersion),
		}
	}
	if f.HasExpectedHash && f.ExpectedHash != f.ExistingContentHash {
		return BotMemoryUpdateDecision{
			Kind:   MemoryUpdateConflict,
			Reason: "bot memory content hash changed since last read",
		}
	}

	if f.ExistingFound && f.ExistingContentHash == f.NewContentHash {
		return BotMemoryUpdateDecision{
			Kind:        MemoryUpdateNoOp,
			Reason:      "bot memory content is unchanged",
			NextVersion: currentVersion,
		}
	}

	return BotMemoryUpdateDecision{
		Kind:        MemoryUpdateAllowed,
		Reason:      "bot memory update authorized",
		NextVersion: currentVersion + 1,
	}
}
