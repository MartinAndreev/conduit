// Package service composes extended project-state write and read procedures:
// redacting free-text inputs with internal/memory/redaction, evaluating
// internal/projectstate pure rules, and invoking the consumer-side storage
// ports.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// Service exposes the application procedures for extended project state.
type Service struct {
	Todos         projectstate.TodoStore
	Handovers     projectstate.HandoverStore
	Notes         projectstate.NoteStore
	Verifications projectstate.VerificationStore
	Telemetry     projectstate.TelemetryStore
	WorktreeCache projectstate.WorktreeCacheStore
	CrossLinks    projectstate.CrossLinkStore

	// Redactor defaults to redaction.Policy{} (Policy v2).
	Redactor redaction.Redactor
	// NewID defaults to id.New.
	NewID func(prefix string) (string, error)
}

func (s Service) redactor() redaction.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	return redaction.Policy{}
}

func (s Service) nextID(prefix string) (string, error) {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	return id.New(prefix)
}

type redactedFields struct {
	values        []string
	findings      []redaction.Finding
	policyVersion string
}

// redactAll redacts every supplied text with one redactor and merges findings.
// Even when every input is empty, the redactor is called once so PolicyVersion
// is always taken from the configured redactor rather than hardcoded.
func (s Service) redactAll(texts ...string) (redactedFields, error) {
	r := s.redactor()
	out := redactedFields{values: make([]string, len(texts))}
	var allFindings [][]redaction.Finding
	for index, text := range texts {
		res := r.Redact(text)
		if res.PolicyVersion == "" {
			return redactedFields{}, errors.New("redactor returned empty policy version")
		}
		if out.policyVersion != "" && res.PolicyVersion != out.policyVersion {
			return redactedFields{}, errors.New("redactor returned inconsistent policy versions")
		}
		out.policyVersion = res.PolicyVersion
		out.values[index] = res.Text
		if len(res.Findings) > 0 {
			allFindings = append(allFindings, res.Findings)
		}
	}
	if out.policyVersion == "" {
		res := r.Redact("")
		if res.PolicyVersion == "" {
			return redactedFields{}, errors.New("redactor returned empty policy version")
		}
		out.policyVersion = res.PolicyVersion
	}
	out.findings = redaction.MergeFindings(allFindings...)
	return out, nil
}

// CreateTodoRequest describes a new thread TODO item.
type CreateTodoRequest struct {
	ProjectID     string
	ThreadID      string
	Ordinal       int64
	Title         string
	Details       string
	Status        projectstate.TodoStatus
	OwnerBotID    string
	BlockerReason string
	Now           time.Time
}

type TodoResult struct {
	Decision      projectstate.TodoWriteDecision
	Todo          projectstate.Todo
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) CreateTodo(ctx context.Context, req CreateTodoRequest) (TodoResult, error) {
	if s.Todos == nil {
		return TodoResult{}, fmt.Errorf("create todo: %w: todo store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Title, req.Details, req.BlockerReason)
	if err != nil {
		return TodoResult{}, fmt.Errorf("create todo: redact: %w", err)
	}
	title, details, blocker := redacted.values[0], redacted.values[1], redacted.values[2]
	decision := projectstate.DecideTodoWrite(projectstate.TodoWriteFacts{
		ProjectID:     req.ProjectID,
		ThreadID:      req.ThreadID,
		Ordinal:       req.Ordinal,
		Title:         title,
		Details:       details,
		Status:        req.Status,
		OwnerBotID:    req.OwnerBotID,
		BlockerReason: blocker,
		PolicyVersion: redacted.policyVersion,
		Now:           req.Now,
	})
	result := TodoResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.TodoWriteAllowed {
		return result, nil
	}
	todoID, err := s.nextID("todo")
	if err != nil {
		return TodoResult{}, fmt.Errorf("create todo: %w", err)
	}
	now := req.Now.UTC()
	var completedAt *time.Time
	if req.Status.IsTerminal() {
		t := now
		completedAt = &t
	}
	created, err := s.Todos.Create(ctx, projectstate.Todo{
		ID:                     todoID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		Ordinal:                req.Ordinal,
		Title:                  title,
		Details:                details,
		Status:                 req.Status,
		OwnerBotID:             req.OwnerBotID,
		BlockerReason:          blocker,
		RedactionPolicyVersion: redacted.policyVersion,
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
		CompletedAt:            completedAt,
	})
	if err != nil {
		return TodoResult{}, fmt.Errorf("create todo: %w", err)
	}
	result.Todo = created
	return result, nil
}

// UpdateTodoRequest updates an existing thread TODO guarded by ExpectedVersion.
type UpdateTodoRequest struct {
	ID              string
	ProjectID       string
	ThreadID        string
	Ordinal         int64
	Title           string
	Details         string
	Status          projectstate.TodoStatus
	OwnerBotID      string
	BlockerReason   string
	ExpectedVersion int64
	Now             time.Time
}

func (s Service) UpdateTodo(ctx context.Context, req UpdateTodoRequest) (TodoResult, error) {
	if s.Todos == nil {
		return TodoResult{}, fmt.Errorf("update todo: %w: todo store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Title, req.Details, req.BlockerReason)
	if err != nil {
		return TodoResult{}, fmt.Errorf("update todo: redact: %w", err)
	}
	title, details, blocker := redacted.values[0], redacted.values[1], redacted.values[2]
	if req.ID == "" || req.ExpectedVersion < 1 {
		return TodoResult{
			Decision:      projectstate.TodoWriteDecision{Kind: projectstate.TodoWriteRejected, Reason: "todo id and positive expected_version are required"},
			Findings:      redacted.findings,
			PolicyVersion: redacted.policyVersion,
		}, nil
	}
	decision := projectstate.DecideTodoWrite(projectstate.TodoWriteFacts{
		IsUpdate:        true,
		ExistingFound:   true,
		ExistingVersion: req.ExpectedVersion,
		ExpectedVersion: req.ExpectedVersion,
		ProjectID:       req.ProjectID,
		ThreadID:        req.ThreadID,
		Ordinal:         req.Ordinal,
		Title:           title,
		Details:         details,
		Status:          req.Status,
		OwnerBotID:      req.OwnerBotID,
		BlockerReason:   blocker,
		PolicyVersion:   redacted.policyVersion,
		Now:             req.Now,
	})
	result := TodoResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.TodoWriteAllowed {
		return result, nil
	}
	now := req.Now.UTC()
	var completedAt *time.Time
	if req.Status.IsTerminal() {
		t := now
		completedAt = &t
	}
	updated, err := s.Todos.Update(ctx, projectstate.Todo{
		ID:                     req.ID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		Ordinal:                req.Ordinal,
		Title:                  title,
		Details:                details,
		Status:                 req.Status,
		OwnerBotID:             req.OwnerBotID,
		BlockerReason:          blocker,
		RedactionPolicyVersion: redacted.policyVersion,
		UpdatedAt:              now,
		CompletedAt:            completedAt,
	}, req.ExpectedVersion)
	if err != nil {
		if errors.Is(err, projectstate.ErrVersionConflict) {
			result.Decision = projectstate.TodoWriteDecision{Kind: projectstate.TodoWriteVersionConflict, Reason: "todo version does not match expected version"}
			return result, nil
		}
		return TodoResult{}, fmt.Errorf("update todo: %w", err)
	}
	result.Todo = updated
	return result, nil
}

func (s Service) ReorderTodos(ctx context.Context, projectID, threadID string, orderedIDs []string, now time.Time) (projectstate.TodoReorderDecision, error) {
	if s.Todos == nil {
		return projectstate.TodoReorderDecision{}, fmt.Errorf("reorder todos: %w: todo store not configured", projectstate.ErrInvalidRequest)
	}
	decision := projectstate.DecideTodoReorder(projectstate.TodoReorderFacts{
		ProjectID:  projectID,
		ThreadID:   threadID,
		OrderedIDs: orderedIDs,
		Now:        now,
	})
	if decision.Kind != projectstate.TodoReorderAllowed {
		return decision, nil
	}
	if err := s.Todos.ReorderByThread(ctx, projectID, threadID, orderedIDs, now.UTC()); err != nil {
		return projectstate.TodoReorderDecision{}, fmt.Errorf("reorder todos: %w", err)
	}
	return decision, nil
}

// AppendHandoverRequest records an immutable thread handover checkpoint.
type AppendHandoverRequest struct {
	ProjectID          string
	ThreadID           string
	AuthorActor        projectstate.Actor
	AuthorID           string
	WorktreeID         string
	BranchName         string
	CommitSHA          string
	Summary            string
	CurrentState       string
	NextStep           string
	OpenRisks          string
	LastVerificationID string
	Now                time.Time
}

type HandoverResult struct {
	Decision      projectstate.HandoverWriteDecision
	Handover      projectstate.Handover
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) AppendHandover(ctx context.Context, req AppendHandoverRequest) (HandoverResult, error) {
	if s.Handovers == nil {
		return HandoverResult{}, fmt.Errorf("append handover: %w: handover store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Summary, req.CurrentState, req.NextStep, req.OpenRisks)
	if err != nil {
		return HandoverResult{}, fmt.Errorf("append handover: redact: %w", err)
	}
	summary, currentState, nextStep, openRisks := redacted.values[0], redacted.values[1], redacted.values[2], redacted.values[3]
	decision := projectstate.DecideHandoverWrite(projectstate.HandoverWriteFacts{
		ProjectID:          req.ProjectID,
		ThreadID:           req.ThreadID,
		AuthorActor:        req.AuthorActor,
		AuthorID:           req.AuthorID,
		WorktreeID:         req.WorktreeID,
		BranchName:         req.BranchName,
		CommitSHA:          req.CommitSHA,
		Summary:            summary,
		CurrentState:       currentState,
		NextStep:           nextStep,
		OpenRisks:          openRisks,
		LastVerificationID: req.LastVerificationID,
		VerificationFound:  true, // verified atomically inside HandoverStore.Append
		PolicyVersion:      redacted.policyVersion,
		Now:                req.Now,
	})
	result := HandoverResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.HandoverWriteAllowed {
		return result, nil
	}
	handoverID, err := s.nextID("handover")
	if err != nil {
		return HandoverResult{}, fmt.Errorf("append handover: %w", err)
	}
	appended, err := s.Handovers.Append(ctx, projectstate.Handover{
		ID:                     handoverID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		AuthorActor:            req.AuthorActor,
		AuthorID:               req.AuthorID,
		WorktreeID:             req.WorktreeID,
		BranchName:             req.BranchName,
		CommitSHA:              req.CommitSHA,
		Summary:                summary,
		CurrentState:           currentState,
		NextStep:               nextStep,
		OpenRisks:              openRisks,
		LastVerificationID:     req.LastVerificationID,
		RedactionPolicyVersion: redacted.policyVersion,
		CreatedAt:              req.Now.UTC(),
	})
	if err != nil {
		if errors.Is(err, projectstate.ErrVerificationNotFound) {
			result.Decision = projectstate.HandoverWriteDecision{Kind: projectstate.HandoverWriteVerificationMissing, Reason: "referenced verification run does not exist in project"}
			return result, nil
		}
		return HandoverResult{}, fmt.Errorf("append handover: %w", err)
	}
	result.Handover = appended
	return result, nil
}

// CreateNoteRequest creates a Markdown note.
type CreateNoteRequest struct {
	ProjectID string
	ThreadID  string
	Slug      string
	Title     string
	Content   string
	Pinned    bool
	Actor     projectstate.Actor
	ActorID   string
	Now       time.Time
}

type NoteResult struct {
	Decision      projectstate.NoteWriteDecision
	Note          projectstate.Note
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) CreateNote(ctx context.Context, req CreateNoteRequest) (NoteResult, error) {
	if s.Notes == nil {
		return NoteResult{}, fmt.Errorf("create note: %w: note store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Title, req.Content)
	if err != nil {
		return NoteResult{}, fmt.Errorf("create note: redact: %w", err)
	}
	title, content := redacted.values[0], redacted.values[1]
	searchBytes := s.Notes.NoteSearchTextBytes(title, content)
	decision := projectstate.DecideNoteWrite(projectstate.NoteWriteFacts{
		ProjectID:       req.ProjectID,
		ThreadID:        req.ThreadID,
		Slug:            req.Slug,
		Title:           title,
		Content:         content,
		SearchTextBytes: searchBytes,
		Actor:           req.Actor,
		ActorID:         req.ActorID,
		PolicyVersion:   redacted.policyVersion,
		Now:             req.Now,
	})
	result := NoteResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.NoteWriteAllowed {
		return result, nil
	}
	noteID, err := s.nextID("note")
	if err != nil {
		return NoteResult{}, fmt.Errorf("create note: %w", err)
	}
	now := req.Now.UTC()
	created, err := s.Notes.Create(ctx, projectstate.Note{
		ID:                     noteID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		Slug:                   req.Slug,
		Title:                  title,
		Content:                content,
		ContentHash:            projectstate.ContentHash(content),
		Pinned:                 req.Pinned,
		AuthorActor:            req.Actor,
		AuthorID:               req.ActorID,
		UpdatedByActor:         req.Actor,
		UpdatedByID:            req.ActorID,
		RedactionPolicyVersion: redacted.policyVersion,
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil {
		return NoteResult{}, fmt.Errorf("create note: %w", err)
	}
	result.Note = created
	return result, nil
}

// UpdateNoteRequest updates an existing Markdown note guarded by ExpectedVersion.
type UpdateNoteRequest struct {
	ID              string
	ProjectID       string
	ThreadID        string
	Slug            string
	Title           string
	Content         string
	Pinned          bool
	ArchivedAt      *time.Time
	Actor           projectstate.Actor
	ActorID         string
	ExpectedVersion int64
	Now             time.Time
}

func (s Service) UpdateNote(ctx context.Context, req UpdateNoteRequest) (NoteResult, error) {
	if s.Notes == nil {
		return NoteResult{}, fmt.Errorf("update note: %w: note store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Title, req.Content)
	if err != nil {
		return NoteResult{}, fmt.Errorf("update note: redact: %w", err)
	}
	title, content := redacted.values[0], redacted.values[1]
	if req.ID == "" || req.ExpectedVersion < 1 {
		return NoteResult{
			Decision:      projectstate.NoteWriteDecision{Kind: projectstate.NoteWriteRejected, Reason: "note id and positive expected_version are required"},
			Findings:      redacted.findings,
			PolicyVersion: redacted.policyVersion,
		}, nil
	}
	searchBytes := s.Notes.NoteSearchTextBytes(title, content)
	decision := projectstate.DecideNoteWrite(projectstate.NoteWriteFacts{
		IsUpdate:        true,
		ExistingFound:   true,
		ExistingVersion: req.ExpectedVersion,
		ExpectedVersion: req.ExpectedVersion,
		ProjectID:       req.ProjectID,
		ThreadID:        req.ThreadID,
		Slug:            req.Slug,
		Title:           title,
		Content:         content,
		SearchTextBytes: searchBytes,
		Actor:           req.Actor,
		ActorID:         req.ActorID,
		PolicyVersion:   redacted.policyVersion,
		Now:             req.Now,
	})
	result := NoteResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.NoteWriteAllowed {
		return result, nil
	}
	var archived *time.Time
	if req.ArchivedAt != nil {
		t := req.ArchivedAt.UTC()
		archived = &t
	}
	updated, err := s.Notes.Update(ctx, projectstate.Note{
		ID:                     req.ID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		Slug:                   req.Slug,
		Title:                  title,
		Content:                content,
		ContentHash:            projectstate.ContentHash(content),
		Pinned:                 req.Pinned,
		ArchivedAt:             archived,
		UpdatedByActor:         req.Actor,
		UpdatedByID:            req.ActorID,
		RedactionPolicyVersion: redacted.policyVersion,
		UpdatedAt:              req.Now.UTC(),
	}, req.ExpectedVersion)
	if err != nil {
		if errors.Is(err, projectstate.ErrVersionConflict) {
			result.Decision = projectstate.NoteWriteDecision{Kind: projectstate.NoteWriteVersionConflict, Reason: "note version does not match expected version"}
			return result, nil
		}
		return NoteResult{}, fmt.Errorf("update note: %w", err)
	}
	result.Note = updated
	return result, nil
}

// RecordVerificationRequest records one verification evidence run.
type RecordVerificationRequest struct {
	ProjectID       string
	ThreadID        string
	WorktreeID      string
	CommitSHA       string
	Kind            projectstate.VerificationKind
	Status          projectstate.VerificationStatus
	Command         string
	ExitCode        *int64
	DurationMS      int64
	Summary         string
	EvidenceRef     string
	RecordedByActor projectstate.Actor
	RecordedByID    string
	StartedAt       time.Time
	FinishedAt      time.Time
}

type VerificationResult struct {
	Decision      projectstate.VerificationWriteDecision
	Run           projectstate.VerificationRun
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) RecordVerification(ctx context.Context, req RecordVerificationRequest) (VerificationResult, error) {
	if s.Verifications == nil {
		return VerificationResult{}, fmt.Errorf("record verification: %w: verification store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.Command, req.Summary, req.EvidenceRef)
	if err != nil {
		return VerificationResult{}, fmt.Errorf("record verification: redact: %w", err)
	}
	command, summary, evidenceRef := redacted.values[0], redacted.values[1], redacted.values[2]
	decision := projectstate.DecideVerificationWrite(projectstate.VerificationWriteFacts{
		ProjectID:       req.ProjectID,
		ThreadID:        req.ThreadID,
		WorktreeID:      req.WorktreeID,
		CommitSHA:       req.CommitSHA,
		Kind:            req.Kind,
		Status:          req.Status,
		Command:         command,
		ExitCode:        req.ExitCode,
		DurationMS:      req.DurationMS,
		Summary:         summary,
		EvidenceRef:     evidenceRef,
		RecordedByActor: req.RecordedByActor,
		RecordedByID:    req.RecordedByID,
		PolicyVersion:   redacted.policyVersion,
		StartedAt:       req.StartedAt,
		FinishedAt:      req.FinishedAt,
	})
	result := VerificationResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.VerificationWriteAllowed {
		return result, nil
	}
	runID, err := s.nextID("verify")
	if err != nil {
		return VerificationResult{}, fmt.Errorf("record verification: %w", err)
	}
	recorded, err := s.Verifications.Record(ctx, projectstate.VerificationRun{
		ID:                     runID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		WorktreeID:             req.WorktreeID,
		CommitSHA:              req.CommitSHA,
		Kind:                   req.Kind,
		Status:                 req.Status,
		Command:                command,
		ExitCode:               req.ExitCode,
		DurationMS:             req.DurationMS,
		Summary:                summary,
		EvidenceRef:            evidenceRef,
		RecordedByActor:        req.RecordedByActor,
		RecordedByID:           req.RecordedByID,
		RedactionPolicyVersion: redacted.policyVersion,
		StartedAt:              req.StartedAt.UTC(),
		FinishedAt:             req.FinishedAt.UTC(),
	})
	if err != nil {
		return VerificationResult{}, fmt.Errorf("record verification: %w", err)
	}
	result.Run = recorded
	return result, nil
}

// PruneVerifications deletes unreferenced verification runs older than
// retention before now.
func (s Service) PruneVerifications(ctx context.Context, projectID string, now time.Time, retention time.Duration) (int64, projectstate.RetentionDecision, error) {
	if s.Verifications == nil {
		return 0, projectstate.RetentionDecision{}, fmt.Errorf("prune verifications: %w: verification store not configured", projectstate.ErrInvalidRequest)
	}
	decision := projectstate.DecideRetentionCutoff(projectstate.RetentionFacts{ProjectID: projectID, Now: now, Retention: retention})
	if decision.Kind != projectstate.RetentionAllowed {
		return 0, decision, nil
	}
	deleted, err := s.Verifications.PruneBefore(ctx, projectID, decision.Cutoff)
	if err != nil {
		return 0, decision, fmt.Errorf("prune verifications: %w", err)
	}
	return deleted, decision, nil
}

// RecordTelemetryRequest records one usage/loop telemetry observation.
type RecordTelemetryRequest struct {
	ProjectID        string
	ThreadID         string
	RunID            string
	SessionID        string
	BotID            string
	HarnessID        string
	ModelID          string
	EventKind        projectstate.TelemetryEventKind
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostMicroUSD     int64
	DurationMS       int64
	HopCount         int64
	ErrorCode        string
	ErrorSummary     string
	ObservedAt       time.Time
}

type TelemetryResult struct {
	Decision      projectstate.TelemetryWriteDecision
	Event         projectstate.TelemetryEvent
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) RecordTelemetry(ctx context.Context, req RecordTelemetryRequest) (TelemetryResult, error) {
	if s.Telemetry == nil {
		return TelemetryResult{}, fmt.Errorf("record telemetry: %w: telemetry store not configured", projectstate.ErrInvalidRequest)
	}
	redacted, err := s.redactAll(req.ErrorSummary)
	if err != nil {
		return TelemetryResult{}, fmt.Errorf("record telemetry: redact: %w", err)
	}
	errorSummary := redacted.values[0]
	decision := projectstate.DecideTelemetryWrite(projectstate.TelemetryWriteFacts{
		ProjectID:        req.ProjectID,
		ThreadID:         req.ThreadID,
		RunID:            req.RunID,
		SessionID:        req.SessionID,
		BotID:            req.BotID,
		HarnessID:        req.HarnessID,
		ModelID:          req.ModelID,
		EventKind:        req.EventKind,
		InputTokens:      req.InputTokens,
		OutputTokens:     req.OutputTokens,
		CacheReadTokens:  req.CacheReadTokens,
		CacheWriteTokens: req.CacheWriteTokens,
		CostMicroUSD:     req.CostMicroUSD,
		DurationMS:       req.DurationMS,
		HopCount:         req.HopCount,
		ErrorCode:        req.ErrorCode,
		ErrorSummary:     errorSummary,
		PolicyVersion:    redacted.policyVersion,
		ObservedAt:       req.ObservedAt,
	})
	result := TelemetryResult{Decision: decision, Findings: redacted.findings, PolicyVersion: redacted.policyVersion}
	if decision.Kind != projectstate.TelemetryWriteAllowed {
		return result, nil
	}
	eventID, err := s.nextID("telemetry")
	if err != nil {
		return TelemetryResult{}, fmt.Errorf("record telemetry: %w", err)
	}
	recorded, err := s.Telemetry.Record(ctx, projectstate.TelemetryEvent{
		ID:                     eventID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		RunID:                  req.RunID,
		SessionID:              req.SessionID,
		BotID:                  req.BotID,
		HarnessID:              req.HarnessID,
		ModelID:                req.ModelID,
		EventKind:              req.EventKind,
		InputTokens:            req.InputTokens,
		OutputTokens:           req.OutputTokens,
		CacheReadTokens:        req.CacheReadTokens,
		CacheWriteTokens:       req.CacheWriteTokens,
		CostMicroUSD:           req.CostMicroUSD,
		DurationMS:             req.DurationMS,
		HopCount:               req.HopCount,
		ErrorCode:              req.ErrorCode,
		ErrorSummary:           errorSummary,
		RedactionPolicyVersion: redacted.policyVersion,
		ObservedAt:             req.ObservedAt.UTC(),
	})
	if err != nil {
		return TelemetryResult{}, fmt.Errorf("record telemetry: %w", err)
	}
	result.Event = recorded
	return result, nil
}

// SummarizeQuotaRequest queries harness usage for a resolved UTC window.
type SummarizeQuotaRequest struct {
	ProjectID string
	HarnessID string
	Window    projectstate.QuotaWindowFacts
}

type QuotaResult struct {
	Window    projectstate.QuotaWindowDecision
	Summaries []projectstate.HarnessQuotaSummary
}

func (s Service) SummarizeQuota(ctx context.Context, req SummarizeQuotaRequest) (QuotaResult, error) {
	if s.Telemetry == nil {
		return QuotaResult{}, fmt.Errorf("summarize quota: %w: telemetry store not configured", projectstate.ErrInvalidRequest)
	}
	window := projectstate.DecideQuotaWindow(req.Window)
	result := QuotaResult{Window: window}
	if window.Kind != projectstate.QuotaWindowValid {
		return result, nil
	}
	summaries, err := s.Telemetry.SummarizeQuota(ctx, projectstate.QuotaFilter{
		ProjectID: req.ProjectID,
		HarnessID: req.HarnessID,
		Since:     window.Since,
		Until:     window.Until,
	})
	if err != nil {
		return QuotaResult{}, fmt.Errorf("summarize quota: %w", err)
	}
	result.Summaries = summaries
	return result, nil
}

func (s Service) PruneTelemetry(ctx context.Context, projectID string, now time.Time, retention time.Duration) (int64, projectstate.RetentionDecision, error) {
	if s.Telemetry == nil {
		return 0, projectstate.RetentionDecision{}, fmt.Errorf("prune telemetry: %w: telemetry store not configured", projectstate.ErrInvalidRequest)
	}
	decision := projectstate.DecideRetentionCutoff(projectstate.RetentionFacts{ProjectID: projectID, Now: now, Retention: retention})
	if decision.Kind != projectstate.RetentionAllowed {
		return 0, decision, nil
	}
	deleted, err := s.Telemetry.PruneBefore(ctx, projectID, decision.Cutoff)
	if err != nil {
		return 0, decision, fmt.Errorf("prune telemetry: %w", err)
	}
	return deleted, decision, nil
}

// UpsertWorktreeRequest inserts or updates a cached worktree in place by
// (ProjectID, CanonicalPath).
type UpsertWorktreeRequest struct {
	ProjectID        string
	ThreadID         string
	ParentWorktreeID string
	Role             projectstate.WorktreeRole
	CanonicalPath    string
	BranchName       string
	BaseBranch       string
	HeadCommitSHA    string
	Dirty            bool
	Availability     projectstate.WorktreeAvailability
	ExpectedVersion  int64
	SyncedAt         time.Time
}

type WorktreeResult struct {
	Decision projectstate.WorktreeCacheWriteDecision
	Worktree projectstate.WorktreeCache
}

func (s Service) UpsertWorktree(ctx context.Context, req UpsertWorktreeRequest) (WorktreeResult, error) {
	if s.WorktreeCache == nil {
		return WorktreeResult{}, fmt.Errorf("upsert worktree: %w: worktree cache store not configured", projectstate.ErrInvalidRequest)
	}
	// Pre-flight validation of shape/bounds; existing row and parent lookup are
	// decided atomically inside WorktreeCacheStore.UpsertWorktree.
	decision := projectstate.DecideWorktreeCacheWrite(projectstate.WorktreeCacheWriteFacts{
		ProjectID:        req.ProjectID,
		ThreadID:         req.ThreadID,
		ParentWorktreeID: req.ParentWorktreeID,
		ParentFound:      true,
		Role:             req.Role,
		CanonicalPath:    req.CanonicalPath,
		BranchName:       req.BranchName,
		BaseBranch:       req.BaseBranch,
		HeadCommitSHA:    req.HeadCommitSHA,
		Availability:     req.Availability,
		SyncedAt:         req.SyncedAt,
	})
	if decision.Kind == projectstate.WorktreeCacheRejected {
		return WorktreeResult{Decision: decision}, nil
	}
	wtID, err := s.nextID("wt")
	if err != nil {
		return WorktreeResult{}, fmt.Errorf("upsert worktree: %w", err)
	}
	stored, err := s.WorktreeCache.UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID:               wtID,
		ProjectID:        req.ProjectID,
		ThreadID:         req.ThreadID,
		ParentWorktreeID: req.ParentWorktreeID,
		Role:             req.Role,
		CanonicalPath:    req.CanonicalPath,
		BranchName:       req.BranchName,
		BaseBranch:       req.BaseBranch,
		HeadCommitSHA:    req.HeadCommitSHA,
		Dirty:            req.Dirty,
		Availability:     req.Availability,
		Version:          1,
		SyncedAt:         req.SyncedAt.UTC(),
	}, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, projectstate.ErrParentWorktreeNotFound):
			return WorktreeResult{Decision: projectstate.WorktreeCacheWriteDecision{Kind: projectstate.WorktreeCacheParentMissing, Reason: "parent_worktree_id does not exist in project"}}, nil
		case errors.Is(err, projectstate.ErrVersionConflict):
			return WorktreeResult{Decision: projectstate.WorktreeCacheWriteDecision{Kind: projectstate.WorktreeCacheVersionConflict, Reason: "worktree version does not match expected version"}}, nil
		default:
			return WorktreeResult{}, fmt.Errorf("upsert worktree: %w", err)
		}
	}
	if stored.Version > 1 {
		decision = projectstate.WorktreeCacheWriteDecision{Kind: projectstate.WorktreeCacheUpdateInPlace, Reason: "existing worktree at canonical_path was updated in place preserving id"}
	}
	return WorktreeResult{Decision: decision, Worktree: stored}, nil
}

// UpsertPullRequestRequest inserts or updates a cached PR/MR in place by
// (ProjectID, Provider, ExternalID). URL is sanitized to scheme://host/path
// (userinfo/query/fragment stripped) and verified free of secret shapes; Title
// is redacted with redaction.Policy.
type UpsertPullRequestRequest struct {
	ProjectID             string
	ThreadID              string
	WorktreeID            string
	Provider              projectstate.PRProvider
	ExternalID            string
	URL                   string
	Title                 string
	HeadBranch            string
	BaseBranch            string
	State                 projectstate.PRState
	CIStatus              projectstate.CIStatus
	HasMergeConflicts     bool
	UnresolvedReviewCount int64
	ExpectedVersion       int64
	SyncedAt              time.Time
}

type PullRequestResult struct {
	Decision      projectstate.PRCacheWriteDecision
	PullRequest   projectstate.PullRequestCache
	Findings      []redaction.Finding
	PolicyVersion string
}

func (s Service) UpsertPullRequest(ctx context.Context, req UpsertPullRequestRequest) (PullRequestResult, error) {
	if s.WorktreeCache == nil {
		return PullRequestResult{}, fmt.Errorf("upsert pull request: %w: worktree cache store not configured", projectstate.ErrInvalidRequest)
	}
	redactedTitle, err := s.redactAll(req.Title)
	if err != nil {
		return PullRequestResult{}, fmt.Errorf("upsert pull request: redact title: %w", err)
	}
	title := redactedTitle.values[0]
	sanitizedURL, urlErr := projectstate.SanitizePRURL(req.URL)
	if urlErr != nil {
		return PullRequestResult{
			Decision:      projectstate.PRCacheWriteDecision{Kind: projectstate.PRCacheRejected, Reason: urlErr.Error()},
			Findings:      redactedTitle.findings,
			PolicyVersion: redactedTitle.policyVersion,
		}, nil
	}
	urlCheck := s.redactor().Redact(sanitizedURL)
	decision := projectstate.DecidePRCacheWrite(projectstate.PRCacheWriteFacts{
		ProjectID:             req.ProjectID,
		ThreadID:              req.ThreadID,
		WorktreeID:            req.WorktreeID,
		WorktreeFound:         true,
		Provider:              req.Provider,
		ExternalID:            req.ExternalID,
		SanitizedURL:          sanitizedURL,
		URLHasRedactionHits:   len(urlCheck.Findings) > 0,
		Title:                 title,
		HeadBranch:            req.HeadBranch,
		BaseBranch:            req.BaseBranch,
		State:                 req.State,
		CIStatus:              req.CIStatus,
		UnresolvedReviewCount: req.UnresolvedReviewCount,
		PolicyVersion:         redactedTitle.policyVersion,
		SyncedAt:              req.SyncedAt,
	})
	result := PullRequestResult{Decision: decision, Findings: redactedTitle.findings, PolicyVersion: redactedTitle.policyVersion}
	if decision.Kind == projectstate.PRCacheRejected {
		return result, nil
	}
	prID, err := s.nextID("pr")
	if err != nil {
		return PullRequestResult{}, fmt.Errorf("upsert pull request: %w", err)
	}
	stored, err := s.WorktreeCache.UpsertPullRequest(ctx, projectstate.PullRequestCache{
		ID:                     prID,
		ProjectID:              req.ProjectID,
		ThreadID:               req.ThreadID,
		WorktreeID:             req.WorktreeID,
		Provider:               req.Provider,
		ExternalID:             req.ExternalID,
		URL:                    sanitizedURL,
		Title:                  title,
		HeadBranch:             req.HeadBranch,
		BaseBranch:             req.BaseBranch,
		State:                  req.State,
		CIStatus:               req.CIStatus,
		HasMergeConflicts:      req.HasMergeConflicts,
		UnresolvedReviewCount:  req.UnresolvedReviewCount,
		RedactionPolicyVersion: redactedTitle.policyVersion,
		Version:                1,
		SyncedAt:               req.SyncedAt.UTC(),
	}, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, projectstate.ErrWorktreeNotFound):
			result.Decision = projectstate.PRCacheWriteDecision{Kind: projectstate.PRCacheWorktreeMissing, Reason: "referenced worktree does not exist in project"}
			return result, nil
		case errors.Is(err, projectstate.ErrVersionConflict):
			result.Decision = projectstate.PRCacheWriteDecision{Kind: projectstate.PRCacheVersionConflict, Reason: "pull request version does not match expected version"}
			return result, nil
		default:
			return PullRequestResult{}, fmt.Errorf("upsert pull request: %w", err)
		}
	}
	if stored.Version > 1 {
		result.Decision = projectstate.PRCacheWriteDecision{Kind: projectstate.PRCacheUpdateInPlace, Reason: "existing pull request was updated in place preserving id"}
	}
	result.PullRequest = stored
	return result, nil
}

// AddCrossLinkRequest creates or idempotently returns a directed cross-link.
type AddCrossLinkRequest struct {
	ProjectID      string
	FromKind       projectstate.LinkEntityKind
	FromID         string
	ToKind         projectstate.LinkEntityKind
	ToID           string
	Relation       projectstate.LinkRelation
	CreatedByActor projectstate.Actor
	CreatedByID    string
	CreatedAt      time.Time
}

type CrossLinkResult struct {
	Decision projectstate.CrossLinkWriteDecision
	Link     projectstate.CrossLink
	Created  bool
}

func (s Service) AddCrossLink(ctx context.Context, req AddCrossLinkRequest) (CrossLinkResult, error) {
	if s.CrossLinks == nil {
		return CrossLinkResult{}, fmt.Errorf("add cross-link: %w: cross-link store not configured", projectstate.ErrInvalidRequest)
	}
	decision := projectstate.DecideCrossLinkWrite(projectstate.CrossLinkWriteFacts{
		ProjectID:      req.ProjectID,
		FromKind:       req.FromKind,
		FromID:         req.FromID,
		ToKind:         req.ToKind,
		ToID:           req.ToID,
		Relation:       req.Relation,
		CreatedByActor: req.CreatedByActor,
		CreatedByID:    req.CreatedByID,
		CreatedAt:      req.CreatedAt,
	})
	if decision.Kind != projectstate.CrossLinkAllowed {
		return CrossLinkResult{Decision: decision}, nil
	}
	linkID, err := s.nextID("link")
	if err != nil {
		return CrossLinkResult{}, fmt.Errorf("add cross-link: %w", err)
	}
	added, err := s.CrossLinks.AddLink(ctx, projectstate.CrossLink{
		ID:             linkID,
		ProjectID:      req.ProjectID,
		FromKind:       req.FromKind,
		FromID:         req.FromID,
		ToKind:         req.ToKind,
		ToID:           req.ToID,
		Relation:       req.Relation,
		CreatedByActor: req.CreatedByActor,
		CreatedByID:    req.CreatedByID,
		CreatedAt:      req.CreatedAt.UTC(),
	})
	if err != nil {
		return CrossLinkResult{}, fmt.Errorf("add cross-link: %w", err)
	}
	return CrossLinkResult{Decision: decision, Link: added.Link, Created: added.Created}, nil
}
