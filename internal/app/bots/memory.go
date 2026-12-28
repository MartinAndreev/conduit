package bots

import (
	"context"
	"errors"
	"fmt"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

// UpdateBotMemoryRequest requests one redacted update to global or per-project
// Bot Memory by either a human or a bot (via Conduit MCP).
type UpdateBotMemoryRequest struct {
	Actor              domain.MemoryActor
	CallerBotID        string
	TargetBotID        string
	Scope              domain.MemoryScope
	ProjectID          string
	RepoRoot           string
	LeaseScopeKind     domainmcp.ScopeKind
	LeaseProjectID     string
	Content            string
	Summary            string
	HasExpectedVersion bool
	ExpectedVersion    int64
	HasExpectedHash    bool
	ExpectedHash       string
}

// UpdateBotMemoryResult reports the typed policy decision, redaction findings,
// and resulting Bot Memory document.
type UpdateBotMemoryResult struct {
	Decision          domain.MemoryUpdateDecision `json:"decision"`
	Document          domain.BotMemoryDocument    `json:"document"`
	RedactionFindings []redaction.Finding         `json:"redaction_findings,omitempty"`
}

// RollbackBotMemoryRequest restores a previous historical Bot Memory revision
// as a new monotonic version (preserving immutable audit history).
type RollbackBotMemoryRequest struct {
	BotID         string
	Scope         domain.MemoryScope
	ProjectID     string
	TargetVersion int64
	Summary       string
}

// ReadBotMemory loads one layer of Bot Memory from ~/.conduit/ and reconciles
// any manual external edits made by the user directly on MEMORY.md into the
// redacted revision history.
func (s Service) ReadBotMemory(ctx context.Context, rawBotID string, scope domain.MemoryScope, projectID string) (domain.BotMemoryDocument, error) {
	if s.Local == nil {
		return domain.BotMemoryDocument{}, errors.New("app/bots: local store is required")
	}
	bid, ok := rules.NormalizeBotID(rawBotID)
	if !ok {
		return domain.BotMemoryDocument{}, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, rawBotID)
	}
	pid := strings.TrimSpace(projectID)
	if scope == domain.MemoryScopeProject && pid == "" {
		return domain.BotMemoryDocument{}, fmt.Errorf("%w: project Bot Memory requires project_id", domain.ErrInvalidDefinition)
	}
	if scope == domain.MemoryScopeGlobal && pid != "" {
		return domain.BotMemoryDocument{}, fmt.Errorf("%w: global Bot Memory must not specify project_id", domain.ErrInvalidDefinition)
	}

	diskContent, filePath, diskFound, err := s.Local.ReadMemoryFile(ctx, bid, scope, pid)
	if err != nil {
		return domain.BotMemoryDocument{}, err
	}

	var latestRev domain.BotMemoryRevision
	var revFound bool
	if s.History != nil {
		latestRev, revFound, err = s.History.LatestBotMemoryRevision(ctx, bid, scope, pid)
		if err != nil {
			return domain.BotMemoryDocument{}, err
		}
	}

	// Reconcile external human edits to MEMORY.md so history never drifts and
	// accidental secrets pasted by hand are redacted before reaching any prompt.
	if diskFound {
		redacted := s.redactor().Redact(diskContent)
		diskHash := domain.ContentHash(redacted.Text)
		if len(redacted.Findings) > 0 {
			if _, err := s.Local.WriteMemoryFile(ctx, bid, scope, pid, redacted.Text); err != nil {
				return domain.BotMemoryDocument{}, err
			}
		}
		if s.History != nil && (!revFound || latestRev.ContentHash != diskHash) {
			nextVer := int64(1)
			if revFound {
				nextVer = latestRev.Version + 1
			}
			revID, err := s.newID("botmem")
			if err != nil {
				return domain.BotMemoryDocument{}, err
			}
			now := s.now()
			synced, err := s.History.AppendBotMemoryRevision(ctx, domain.BotMemoryRevision{
				ID:                     revID,
				BotID:                  bid,
				Scope:                  scope,
				ProjectID:              pid,
				Version:                nextVer,
				Content:                redacted.Text,
				ContentHash:            diskHash,
				Actor:                  domain.MemoryActorHumanExternal,
				Summary:                "synced external edit to MEMORY.md",
				RedactionPolicyVersion: redacted.PolicyVersion,
				CreatedAt:              now,
			})
			if err == nil {
				latestRev = synced
				revFound = true
			} else if !errors.Is(err, domain.ErrVersionConflict) {
				return domain.BotMemoryDocument{}, err
			} else if reloaded, ok, rerr := s.History.LatestBotMemoryRevision(ctx, bid, scope, pid); rerr == nil && ok {
				latestRev = reloaded
				revFound = true
			}
		}
		doc := domain.BotMemoryDocument{
			BotID:                  bid,
			Scope:                  scope,
			ProjectID:              pid,
			FilePath:               filePath,
			Content:                redacted.Text,
			ContentHash:            diskHash,
			RedactionPolicyVersion: redacted.PolicyVersion,
		}
		if revFound {
			doc.Version = latestRev.Version
			doc.UpdatedAt = latestRev.CreatedAt
		}
		return doc, nil
	}

	// File not present yet on disk; return latest stored revision if any, else empty.
	if revFound {
		return domain.BotMemoryDocument{
			BotID:                  bid,
			Scope:                  scope,
			ProjectID:              pid,
			FilePath:               filePath,
			Content:                latestRev.Content,
			ContentHash:            latestRev.ContentHash,
			Version:                latestRev.Version,
			RedactionPolicyVersion: latestRev.RedactionPolicyVersion,
			UpdatedAt:              latestRev.CreatedAt,
		}, nil
	}
	return domain.BotMemoryDocument{
		BotID:       bid,
		Scope:       scope,
		ProjectID:   pid,
		FilePath:    filePath,
		Content:     "",
		ContentHash: domain.ContentHash(""),
		Version:     0,
	}, nil
}

// UpdateBotMemory applies redaction, checks repo trust (for bot callers),
// evaluates DecideBotMemoryUpdate, appends a redacted revision to Turso, and
// atomically publishes MEMORY.md under ~/.conduit/.
//
// Two-store boundary note: the immutable Turso revision is committed first so
// optimistic version uniqueness is guaranteed atomically; MEMORY.md on disk is
// then atomically replaced. If disk publication fails, the error is surfaced
// explicitly without claiming success.
func (s Service) UpdateBotMemory(ctx context.Context, req UpdateBotMemoryRequest) (UpdateBotMemoryResult, error) {
	if s.Local == nil {
		return UpdateBotMemoryResult{}, errors.New("app/bots: local store is required")
	}
	targetBot, targetOK := rules.NormalizeBotID(req.TargetBotID)
	callerBot, _ := rules.NormalizeBotID(req.CallerBotID)
	pid := strings.TrimSpace(req.ProjectID)

	// Reconcile current state when target/scope are structurally valid.
	var existing domain.BotMemoryDocument
	var existingFound bool
	if targetOK && rules.ValidMemoryScope(req.Scope) && ((req.Scope == domain.MemoryScopeProject && pid != "") || (req.Scope == domain.MemoryScopeGlobal && pid == "")) {
		cur, err := s.ReadBotMemory(ctx, string(targetBot), req.Scope, pid)
		if err != nil {
			return UpdateBotMemoryResult{}, err
		}
		existing = cur
		existingFound = cur.Version > 0 || cur.Content != ""
	}

	// Determine whether the active repository is untrusted for bot callers.
	repoUntrusted := false
	if req.Actor == domain.MemoryActorBot {
		checkProjectID := pid
		if checkProjectID == "" {
			checkProjectID = strings.TrimSpace(req.LeaseProjectID)
		}
		if checkProjectID != "" || strings.TrimSpace(req.RepoRoot) != "" {
			insp, err := s.InspectRepoTrust(ctx, ProjectRef{ProjectID: checkProjectID, RepoRoot: req.RepoRoot})
			if err != nil {
				return UpdateBotMemoryResult{}, err
			}
			if insp.Manifest.Present && (insp.Decision.Kind != domain.TrustAllowed || !insp.Decision.WorkspaceWritable && slicesContainsBlockedBotMemWrite(insp.Decision)) {
				repoUntrusted = true
			}
		}
	}

	red := s.redactor()
	redactedContent := red.Redact(req.Content)
	redactedSummary := red.Redact(strings.TrimSpace(req.Summary))
	allFindings := redaction.MergeFindings(redactedContent.Findings, redactedSummary.Findings)
	newHash := domain.ContentHash(redactedContent.Text)
	now := s.now()

	decision := rules.DecideBotMemoryUpdate(rules.BotMemoryUpdateFacts{
		Actor:                  req.Actor,
		CallerBotID:            callerBot,
		TargetBotID:            targetBot,
		Scope:                  req.Scope,
		LeaseScopeKind:         req.LeaseScopeKind,
		LeaseProjectID:         req.LeaseProjectID,
		TargetProjectID:        pid,
		RepoUntrusted:          repoUntrusted,
		ExistingFound:          existingFound,
		ExistingVersion:        existing.Version,
		ExistingContentHash:    existing.ContentHash,
		HasExpectedVersion:     req.HasExpectedVersion,
		ExpectedVersion:        req.ExpectedVersion,
		HasExpectedHash:        req.HasExpectedHash,
		ExpectedHash:           req.ExpectedHash,
		RedactedContent:        redactedContent.Text,
		NewContentHash:         newHash,
		RedactionPolicyVersion: redactedContent.PolicyVersion,
		MaxBytes:               domain.MaxBotMemoryBytes,
		Now:                    now,
	})

	switch decision.Kind {
	case domain.MemoryUpdateNoOp:
		return UpdateBotMemoryResult{
			Decision:          decision,
			Document:          existing,
			RedactionFindings: allFindings,
		}, nil
	case domain.MemoryUpdateAllowed:
		// proceed to persist
	case domain.MemoryUpdateUntrustedRepoDenied:
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrUntrustedRepo, decision.Reason)
	case domain.MemoryUpdateCrossBotDenied, domain.MemoryUpdateCrossProjectDenied:
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrAccessDenied, decision.Reason)
	case domain.MemoryUpdateSizeExceeded:
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrSizeExceeded, decision.Reason)
	case domain.MemoryUpdateConflict:
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrVersionConflict, decision.Reason)
	default:
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrInvalidDefinition, decision.Reason)
	}

	if s.History != nil {
		revID, err := s.newID("botmem")
		if err != nil {
			return UpdateBotMemoryResult{}, err
		}
		summary := redactedSummary.Text
		if len(summary) > domain.MaxSummaryBytes {
			summary = summary[:domain.MaxSummaryBytes]
		}
		if _, err := s.History.AppendBotMemoryRevision(ctx, domain.BotMemoryRevision{
			ID:                     revID,
			BotID:                  targetBot,
			Scope:                  req.Scope,
			ProjectID:              pid,
			Version:                decision.NextVersion,
			Content:                redactedContent.Text,
			ContentHash:            newHash,
			Actor:                  req.Actor,
			Summary:                summary,
			RedactionPolicyVersion: redactedContent.PolicyVersion,
			CreatedAt:              now,
		}); err != nil {
			return UpdateBotMemoryResult{Decision: decision}, err
		}
	}

	filePath, err := s.Local.WriteMemoryFile(ctx, targetBot, req.Scope, pid, redactedContent.Text)
	if err != nil {
		return UpdateBotMemoryResult{Decision: decision}, fmt.Errorf("publish MEMORY.md after recording revision: %w", err)
	}

	doc := domain.BotMemoryDocument{
		BotID:                  targetBot,
		Scope:                  req.Scope,
		ProjectID:              pid,
		FilePath:               filePath,
		Content:                redactedContent.Text,
		ContentHash:            newHash,
		Version:                decision.NextVersion,
		RedactionPolicyVersion: redactedContent.PolicyVersion,
		UpdatedAt:              now,
	}
	s.emit(EventBotMemoryUpdated, map[string]any{
		"bot_id":     targetBot,
		"scope":      req.Scope,
		"project_id": pid,
		"version":    doc.Version,
		"actor":      req.Actor,
	})
	return UpdateBotMemoryResult{
		Decision:          decision,
		Document:          doc,
		RedactionFindings: allFindings,
	}, nil
}

// ListBotMemoryHistory returns newest-first revisions for one bot memory layer.
func (s Service) ListBotMemoryHistory(ctx context.Context, rawBotID string, scope domain.MemoryScope, projectID string, limit int) ([]domain.BotMemoryRevision, error) {
	if s.History == nil {
		return nil, nil
	}
	bid, ok := rules.NormalizeBotID(rawBotID)
	if !ok {
		return nil, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, rawBotID)
	}
	pid := strings.TrimSpace(projectID)
	if scope == domain.MemoryScopeProject && pid == "" {
		return nil, fmt.Errorf("%w: project Bot Memory history requires project_id", domain.ErrInvalidDefinition)
	}
	if scope == domain.MemoryScopeGlobal && pid != "" {
		return nil, fmt.Errorf("%w: global Bot Memory history must not specify project_id", domain.ErrInvalidDefinition)
	}
	// Trigger external edit sync first so history includes any manual file edits.
	if s.Local != nil {
		if _, err := s.ReadBotMemory(ctx, string(bid), scope, pid); err != nil {
			return nil, err
		}
	}
	return s.History.ListBotMemoryRevisions(ctx, bid, scope, pid, limit)
}

// RollbackBotMemory restores a historical version as a new human revision.
func (s Service) RollbackBotMemory(ctx context.Context, req RollbackBotMemoryRequest) (UpdateBotMemoryResult, error) {
	if s.History == nil {
		return UpdateBotMemoryResult{}, errors.New("app/bots: memory history store is required for rollback")
	}
	bid, ok := rules.NormalizeBotID(req.BotID)
	if !ok {
		return UpdateBotMemoryResult{}, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, req.BotID)
	}
	if req.TargetVersion < 1 {
		return UpdateBotMemoryResult{}, fmt.Errorf("%w: target_version must be >= 1", domain.ErrInvalidDefinition)
	}
	pid := strings.TrimSpace(req.ProjectID)
	rev, found, err := s.History.GetBotMemoryRevision(ctx, bid, req.Scope, pid, req.TargetVersion)
	if err != nil {
		return UpdateBotMemoryResult{}, err
	}
	if !found {
		return UpdateBotMemoryResult{}, fmt.Errorf("%w: bot memory version %d", domain.ErrNotFound, req.TargetVersion)
	}
	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		summary = fmt.Sprintf("rollback to version %d", req.TargetVersion)
	}
	return s.UpdateBotMemory(ctx, UpdateBotMemoryRequest{
		Actor:       domain.MemoryActorHuman,
		TargetBotID: string(bid),
		Scope:       req.Scope,
		ProjectID:   pid,
		Content:     rev.Content,
		Summary:     summary,
	})
}

func slicesContainsBlockedBotMemWrite(dec domain.RepoTrustDecision) bool {
	for _, c := range dec.DeniedCapabilities {
		if c == domainmcp.CapBotMemoryWrite {
			return true
		}
	}
	return false
}
