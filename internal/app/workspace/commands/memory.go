package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/deletion"
	"github.com/MartinAndreev/conduit/internal/memory/records"
)

var (
	ErrMemoryUnavailable     = errors.New("project memory service is not configured")
	ErrMemoryInvalidDecision = errors.New("memory decision refused")
	ErrMemoryConflict        = errors.New("memory record version conflict")
	ErrMemoryNotFound        = errors.New("memory record or review not found")
)

type CreateMemoryCommand struct {
	ProjectID string
	Category  memory.RecordCategory
	Content   string
	Sources   []memory.RecordSource
	Author    string
}

type ApproveProposalCommand struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
	VersionID       string
	ContentHash     string
	Reviewer        string
}

type RejectProposalCommand struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
	Reason          string
	Reviewer        string
}

type ArchiveMemoryCommand struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
	Reason          string
	Reviewer        string
}

type DeleteMemoryCommand struct {
	ProjectID       string
	RecordID        string
	ExpectedVersion int64
}

type MergeProposalsCommand struct {
	ProjectID string
	Proposals []records.MergedProposal
	Category  memory.RecordCategory
	Content   string
	Sources   []memory.RecordSource
	Author    string
}

type ConfirmSuggestionCommand struct {
	ProjectID       string
	ReviewID        string
	ExpectedVersion int64
	Reason          string
	Reviewer        string
}

type DismissSuggestionCommand struct {
	ProjectID       string
	ReviewID        string
	ExpectedVersion int64
	Reason          string
	Reviewer        string
}

// MemoryHandler owns all human-initiated Project Memory mutations (Spec 012 Task 5.4).
type MemoryHandler struct {
	Records       records.Store
	Deletion      deletion.Store
	Confirmations audit.ConfirmationStore
	Snapshot      compose.SnapshotReader
	Now           func() time.Time
	PublishLive   func(kind string, payload any)
}

func (h MemoryHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h MemoryHandler) emit(projectID, action, id string) {
	if h.PublishLive != nil {
		h.PublishLive("workbench.memory_updated", map[string]any{
			"project_id": projectID,
			"action":     action,
			"id":         id,
		})
	}
}

func (h MemoryHandler) recordService() records.Service {
	return records.Service{Store: h.Records, Snapshot: h.Snapshot}
}

func (h MemoryHandler) deletionService() deletion.Service {
	return deletion.Service{Store: h.Deletion}
}

func (h MemoryHandler) auditService() audit.Service {
	return audit.Service{
		Records:       h.recordService(),
		Deletion:      h.deletionService(),
		Confirmations: h.Confirmations,
	}
}

func defaultActorName(name string) string {
	if trimmed := strings.TrimSpace(name); trimmed != "" {
		return trimmed
	}
	return "human"
}

func mapTransitionErr(kind memory.RecordTransitionKind, reason string) error {
	switch kind {
	case memory.TransitionAllowed:
		return nil
	case memory.TransitionVersionConflict:
		return fmt.Errorf("%w: %s", ErrMemoryConflict, reason)
	case memory.TransitionNotFound:
		return fmt.Errorf("%w: %s", ErrMemoryNotFound, reason)
	default:
		return fmt.Errorf("%w: %s (%s)", ErrMemoryInvalidDecision, reason, kind)
	}
}

func (h MemoryHandler) CreateRecord(ctx context.Context, cmd CreateMemoryCommand) (records.CreateResult, error) {
	if h.Records == nil {
		return records.CreateResult{}, ErrMemoryUnavailable
	}
	sources := cmd.Sources
	if len(sources) == 0 {
		sources = []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "human-inspector"}}
	}
	res, err := h.recordService().CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman,
		Actor:    memory.ActorHuman,
		Author:   defaultActorName(cmd.Author),
		Category: cmd.Category,
		Content:  cmd.Content,
		Scope: memory.Scope{
			ProjectID:  cmd.ProjectID,
			Visibility: memory.VisibilityProject,
			Origin:     memory.OriginHuman,
		},
		Sources: sources,
		Now:     h.now(),
	})
	if err != nil {
		return records.CreateResult{}, err
	}
	if res.Kind != memory.CreationAllowed {
		return res, fmt.Errorf("%w: %s (%s)", ErrMemoryInvalidDecision, res.Reason, res.Kind)
	}
	h.emit(cmd.ProjectID, "created", res.RecordID)
	return res, nil
}

func (h MemoryHandler) ApproveProposal(ctx context.Context, cmd ApproveProposalCommand) (records.TransitionResult, error) {
	if h.Records == nil {
		return records.TransitionResult{}, ErrMemoryUnavailable
	}
	res, err := h.recordService().Approve(ctx, records.ApproveRequest{
		ProjectID:       cmd.ProjectID,
		RecordID:        cmd.RecordID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Reviewer:        defaultActorName(cmd.Reviewer),
		VersionID:       cmd.VersionID,
		ContentHash:     cmd.ContentHash,
		Now:             h.now(),
	})
	if err != nil {
		return records.TransitionResult{}, err
	}
	if err := mapTransitionErr(res.Kind, res.Reason); err != nil {
		return res, err
	}
	h.emit(cmd.ProjectID, "approved", cmd.RecordID)
	return res, nil
}

func (h MemoryHandler) RejectProposal(ctx context.Context, cmd RejectProposalCommand) (records.TransitionResult, error) {
	if h.Records == nil {
		return records.TransitionResult{}, ErrMemoryUnavailable
	}
	reason := strings.TrimSpace(cmd.Reason)
	if reason == "" {
		reason = "rejected by human in Project Memory Inspector"
	}
	res, err := h.recordService().Reject(ctx, records.ReasonRequest{
		ProjectID:       cmd.ProjectID,
		RecordID:        cmd.RecordID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Reviewer:        defaultActorName(cmd.Reviewer),
		Reason:          reason,
		Now:             h.now(),
	})
	if err != nil {
		return records.TransitionResult{}, err
	}
	if err := mapTransitionErr(res.Kind, res.Reason); err != nil {
		return res, err
	}
	h.emit(cmd.ProjectID, "rejected", cmd.RecordID)
	return res, nil
}

func (h MemoryHandler) ArchiveRecord(ctx context.Context, cmd ArchiveMemoryCommand) (records.TransitionResult, error) {
	if h.Records == nil {
		return records.TransitionResult{}, ErrMemoryUnavailable
	}
	reason := strings.TrimSpace(cmd.Reason)
	if reason == "" {
		reason = "archived by human in Project Memory Inspector"
	}
	res, err := h.recordService().Archive(ctx, records.ReasonRequest{
		ProjectID:       cmd.ProjectID,
		RecordID:        cmd.RecordID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Reviewer:        defaultActorName(cmd.Reviewer),
		Reason:          reason,
		Now:             h.now(),
	})
	if err != nil {
		return records.TransitionResult{}, err
	}
	if err := mapTransitionErr(res.Kind, res.Reason); err != nil {
		return res, err
	}
	h.emit(cmd.ProjectID, "archived", cmd.RecordID)
	return res, nil
}

func (h MemoryHandler) DeleteRecord(ctx context.Context, cmd DeleteMemoryCommand) (deletion.Result, error) {
	if h.Deletion == nil {
		return deletion.Result{}, ErrMemoryUnavailable
	}
	res, err := h.deletionService().DeleteRecord(ctx, deletion.Request{
		ProjectID:       cmd.ProjectID,
		RecordID:        cmd.RecordID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Now:             h.now(),
	})
	if err != nil {
		return deletion.Result{}, err
	}
	switch res.Kind {
	case memory.DeletionDelete:
		h.emit(cmd.ProjectID, "deleted", cmd.RecordID)
		return res, nil
	case memory.DeletionVersionConflict:
		return res, fmt.Errorf("%w: %s", ErrMemoryConflict, res.Reason)
	case memory.DeletionNotFound:
		return res, fmt.Errorf("%w: %s", ErrMemoryNotFound, res.Reason)
	default:
		return res, fmt.Errorf("%w: %s (%s)", ErrMemoryInvalidDecision, res.Reason, res.Kind)
	}
}

func (h MemoryHandler) MergeProposals(ctx context.Context, cmd MergeProposalsCommand) (records.MergeResult, error) {
	if h.Records == nil {
		return records.MergeResult{}, ErrMemoryUnavailable
	}
	sources := cmd.Sources
	if len(sources) == 0 {
		sources = []memory.RecordSource{{Kind: memory.SourceSpec, Ref: "human-merge"}}
	}
	res, err := h.recordService().Merge(ctx, records.MergeRequest{
		ProjectID: cmd.ProjectID,
		Proposals: cmd.Proposals,
		Actor:     memory.ActorHuman,
		Author:    defaultActorName(cmd.Author),
		Category:  cmd.Category,
		Content:   cmd.Content,
		Sources:   sources,
		Now:       h.now(),
	})
	if err != nil {
		return records.MergeResult{}, err
	}
	if !res.Applied {
		reason := res.Merge.Reason
		if reason == "" {
			reason = res.Creation.Reason
		}
		for _, tr := range res.Transitions {
			if tr.Decision.Kind != memory.TransitionAllowed {
				if tr.Decision.Kind == memory.TransitionVersionConflict {
					return res, fmt.Errorf("%w: %s", ErrMemoryConflict, tr.Decision.Reason)
				}
				reason = tr.Decision.Reason
				break
			}
		}
		return res, fmt.Errorf("%w: %s", ErrMemoryInvalidDecision, reason)
	}
	h.emit(cmd.ProjectID, "merged", res.RecordID)
	return res, nil
}

func (h MemoryHandler) ConfirmSuggestion(ctx context.Context, cmd ConfirmSuggestionCommand) (audit.ConfirmResult, error) {
	if h.Confirmations == nil || h.Records == nil || h.Deletion == nil {
		return audit.ConfirmResult{}, ErrMemoryUnavailable
	}
	reason := strings.TrimSpace(cmd.Reason)
	if reason == "" {
		reason = "confirmed by human in Project Memory Inspector"
	}
	res, err := h.auditService().ConfirmSuggestion(ctx, audit.ConfirmRequest{
		ProjectID:       cmd.ProjectID,
		ReviewID:        cmd.ReviewID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Reviewer:        defaultActorName(cmd.Reviewer),
		Reason:          reason,
		Now:             h.now(),
	})
	if err != nil {
		return audit.ConfirmResult{}, err
	}
	if !res.Applied {
		if res.Transition.Kind == memory.TransitionVersionConflict || res.Deletion.Kind == memory.DeletionVersionConflict {
			return res, fmt.Errorf("%w: %s", ErrMemoryConflict, res.Reason)
		}
		return res, fmt.Errorf("%w: %s (%s)", ErrMemoryInvalidDecision, res.Reason, res.Kind)
	}
	h.emit(cmd.ProjectID, "suggestion_confirmed", cmd.ReviewID)
	return res, nil
}

func (h MemoryHandler) DismissSuggestion(ctx context.Context, cmd DismissSuggestionCommand) (audit.DismissResult, error) {
	if h.Confirmations == nil {
		return audit.DismissResult{}, ErrMemoryUnavailable
	}
	res, err := h.auditService().DismissSuggestion(ctx, audit.DismissRequest{
		ProjectID:       cmd.ProjectID,
		ReviewID:        cmd.ReviewID,
		ExpectedVersion: cmd.ExpectedVersion,
		Actor:           memory.ActorHuman,
		Reviewer:        defaultActorName(cmd.Reviewer),
		Reason:          strings.TrimSpace(cmd.Reason),
		Now:             h.now(),
	})
	if err != nil {
		return audit.DismissResult{}, err
	}
	if res.Kind != memory.SuggestionDismiss {
		if res.Kind == memory.SuggestionDismissalVersionConflict {
			return res, fmt.Errorf("%w: %s", ErrMemoryConflict, res.Reason)
		}
		return res, fmt.Errorf("%w: %s (%s)", ErrMemoryInvalidDecision, res.Reason, res.Kind)
	}
	h.emit(cmd.ProjectID, "suggestion_dismissed", cmd.ReviewID)
	return res, nil
}
