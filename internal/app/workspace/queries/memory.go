package queries

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/audit"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/proposals"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memory/render"
)

// ListProjectMemoryQuery queries project memory records for the Inspector.
type ListProjectMemoryQuery struct {
	ProjectID string
	Text      string
	Limit     int
}

// MemorySourceDTO is a UI-friendly projection of memory.RecordSource.
type MemorySourceDTO struct {
	Kind     string `json:"kind"`
	Path     string `json:"path,omitempty"`
	Ref      string `json:"ref,omitempty"`
	BlobHash string `json:"blob_hash,omitempty"`
}

// ProjectMemoryItem is a read-model DTO for Project Memory Inspector rows.
type ProjectMemoryItem struct {
	ID          string            `json:"id"`
	VersionID   string            `json:"version_id"`
	ContentHash string            `json:"content_hash"`
	Category    string            `json:"category"`
	Status      string            `json:"status"`
	Trust       string            `json:"trust"`
	Visibility  string            `json:"visibility"`
	Content     string            `json:"content"`
	Version     int64             `json:"version"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Approved    bool              `json:"approved"`
	Sources     []MemorySourceDTO `json:"sources,omitempty"`
}

// ProposalQueueItem is a read-model DTO for one pending agent proposal in Spec 012's Review Queue.
type ProposalQueueItem struct {
	RecordID    string            `json:"record_id"`
	VersionID   string            `json:"version_id"`
	ContentHash string            `json:"content_hash"`
	Version     int64             `json:"version"`
	Category    string            `json:"category"`
	Status      string            `json:"status"`
	Trust       string            `json:"trust"`
	Visibility  string            `json:"visibility"`
	Content     string            `json:"content"`
	CreatedAt   time.Time         `json:"created_at"`
	NoSource    bool              `json:"no_source"`
	Duplicates  []string          `json:"duplicates,omitempty"`
	MergeHints  []string          `json:"merge_hints,omitempty"`
	Sources     []MemorySourceDTO `json:"sources,omitempty"`
}

// AuditSuggestionItem is a read-model DTO for one pending agent audit suggestion (archive/delete).
type AuditSuggestionItem struct {
	ReviewID      string    `json:"review_id"`
	RecordID      string    `json:"record_id"`
	VersionID     string    `json:"version_id"`
	ContentHash   string    `json:"content_hash"`
	RecordVersion int64     `json:"record_version"`
	Category      string    `json:"category"`
	Status        string    `json:"status"`
	Action        string    `json:"action"`
	Reason        string    `json:"reason"`
	Reviewer      string    `json:"reviewer"`
	ReviewedAt    time.Time `json:"reviewed_at"`
}

// PreviewMemoryQuery runs Spec 012's "What will the agent receive" preview.
type PreviewMemoryQuery struct {
	ProjectID         string
	WorktreeID        string
	Query             string
	ExplicitRecordIDs []string
	ModelLimit        int64
}

// PreviewIncludedItem describes one memory item admitted into the agent prompt.
type PreviewIncludedItem struct {
	RecordID  string   `json:"record_id"`
	VersionID string   `json:"version_id"`
	Mandatory bool     `json:"mandatory"`
	Trust     string   `json:"trust"`
	Mode      string   `json:"mode"`
	Tokens    int64    `json:"tokens"`
	Labels    []string `json:"labels,omitempty"`
}

// PreviewExcludedItem describes one memory item kept out of the agent prompt and why.
type PreviewExcludedItem struct {
	RecordID string `json:"record_id"`
	Stage    string `json:"stage"`
	Kind     string `json:"kind"`
	Reason   string `json:"reason"`
}

// MemoryPreviewResult is the read-model for "What will the agent receive".
type MemoryPreviewResult struct {
	Kind         string                `json:"kind"`
	Reason       string                `json:"reason,omitempty"`
	Tokens       int64                 `json:"tokens"`
	MemoryBudget int64                 `json:"memory_budget"`
	SearchStatus string                `json:"search_status"`
	RenderedText string                `json:"rendered_text"`
	Items        []PreviewIncludedItem `json:"items"`
	Exclusions   []PreviewExcludedItem `json:"exclusions"`
}

// MemoryHandler serves all read-only Project Memory Inspector queries (Spec 012 Task 5.4).
type MemoryHandler struct {
	Roots            WorktreeRootResolver
	Memory           compose.MemoryReader
	ProposalQueue    proposals.QueueReader
	AuditSuggestions audit.SuggestionReader
	Snapshot         compose.SnapshotReader
}

func mapSources(in []memory.RecordSource) []MemorySourceDTO {
	if len(in) == 0 {
		return nil
	}
	out := make([]MemorySourceDTO, 0, len(in))
	for _, s := range in {
		out = append(out, MemorySourceDTO{
			Kind:     string(s.Kind),
			Path:     s.Path,
			Ref:      s.Ref,
			BlobHash: s.BlobHash,
		})
	}
	return out
}

func (h MemoryHandler) ListProjectMemory(ctx context.Context, q ListProjectMemoryQuery) ([]ProjectMemoryItem, error) {
	if h.Memory == nil {
		return []ProjectMemoryItem{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	res, err := h.Memory.SearchRecords(ctx, compose.SearchQuery{
		ProjectID: q.ProjectID,
		Text:      strings.TrimSpace(q.Text),
		ScanLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]ProjectMemoryItem, 0, len(res.Hits))
	for _, hit := range res.Hits {
		c := hit.Candidate
		if c.ContentDeleted {
			continue
		}
		out = append(out, ProjectMemoryItem{
			ID:          c.Record.ID,
			VersionID:   c.Version.ID,
			ContentHash: c.Version.ContentHash,
			Category:    string(c.Record.Category),
			Status:      string(c.Record.Status),
			Trust:       string(c.Version.Trust),
			Visibility:  string(c.Version.Scope.Visibility),
			Content:     c.Version.Content,
			Version:     c.Record.Version,
			UpdatedAt:   c.VersionCreatedAt,
			Approved:    c.ExactVersionApproved,
			Sources:     mapSources(c.Sources),
		})
	}
	return out, nil
}

func (h MemoryHandler) ListProposalQueue(ctx context.Context, projectID string, limit int) ([]ProposalQueueItem, bool, error) {
	if h.ProposalQueue == nil || strings.TrimSpace(projectID) == "" {
		return []ProposalQueueItem{}, false, nil
	}
	if limit <= 0 || limit > proposals.MaxQueuePageSize {
		limit = 50
	}
	svc := proposals.Service{Queue: h.ProposalQueue}
	q, err := svc.ReviewQueue(ctx, proposals.QueueRequest{
		ProjectID: projectID,
		After:     records.ProposalPosition{},
		Limit:     limit,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]ProposalQueueItem, 0, len(q.Entries))
	for _, entry := range q.Entries {
		it := entry.Item
		out = append(out, ProposalQueueItem{
			RecordID:    it.Record.ID,
			VersionID:   it.Record.CurrentVersionID,
			ContentHash: it.ContentHash,
			Version:     it.Record.Version,
			Category:    string(it.Record.Category),
			Status:      string(it.Record.Status),
			Trust:       string(it.Trust),
			Visibility:  string(it.Scope.Visibility),
			Content:     it.Content,
			CreatedAt:   it.Record.CreatedAt,
			NoSource:    entry.NoSource,
			Duplicates:  entry.Duplicates,
			MergeHints:  entry.MergeHints,
			Sources:     mapSources(it.Sources),
		})
	}
	hasMore := !q.Next.CreatedAt.IsZero() && q.Next.RecordID != ""
	return out, hasMore, nil
}

func (h MemoryHandler) ListAuditSuggestions(ctx context.Context, projectID string, limit int) ([]AuditSuggestionItem, bool, error) {
	if h.AuditSuggestions == nil || strings.TrimSpace(projectID) == "" {
		return []AuditSuggestionItem{}, false, nil
	}
	if limit <= 0 || limit > audit.MaxPendingPageSize {
		limit = 50
	}
	svc := audit.Service{Suggestions: h.AuditSuggestions}
	pending, err := svc.PendingSuggestions(ctx, audit.PendingRequest{
		ProjectID: projectID,
		Limit:     limit,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]AuditSuggestionItem, 0, len(pending.Suggestions))
	for _, s := range pending.Suggestions {
		out = append(out, AuditSuggestionItem{
			ReviewID:      s.ReviewID,
			RecordID:      s.Record.ID,
			VersionID:     s.VersionID,
			ContentHash:   s.ContentHash,
			RecordVersion: s.Record.Version,
			Category:      string(s.Record.Category),
			Status:        string(s.Record.Status),
			Action:        string(s.Action),
			Reason:        s.Reason,
			Reviewer:      s.Reviewer,
			ReviewedAt:    s.ReviewedAt,
		})
	}
	hasMore := !pending.Next.ReviewedAt.IsZero() && pending.Next.ReviewID != ""
	return out, hasMore, nil
}

type noopSnapshotReader struct{}

func (noopSnapshotReader) ObserveFiles(_ context.Context, _ compose.SnapshotRef, paths []string) ([]compose.FileObservation, error) {
	out := make([]compose.FileObservation, len(paths))
	for i := range paths {
		out[i] = compose.FileObservation{Observation: memory.SourceUnreadable}
	}
	return out, nil
}

func (h MemoryHandler) PreviewAgentContext(ctx context.Context, q PreviewMemoryQuery) (MemoryPreviewResult, error) {
	if h.Memory == nil {
		return MemoryPreviewResult{Kind: string(compose.ComposedEmpty), Items: []PreviewIncludedItem{}, Exclusions: []PreviewExcludedItem{}}, nil
	}
	snapReader := h.Snapshot
	var snapRef compose.SnapshotRef
	if root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID); err == nil && strings.TrimSpace(root) != "" {
		snapRef = compose.SnapshotRef(root)
	}
	if snapReader == nil || snapRef == "" {
		snapReader = noopSnapshotReader{}
		snapRef = compose.SnapshotRef("/preview")
	}

	composer, err := compose.New(h.Memory, snapReader, redaction.Policy{})
	if err != nil {
		return MemoryPreviewResult{}, err
	}
	marker, err := render.NewMarker(rand.Reader)
	if err != nil {
		return MemoryPreviewResult{}, err
	}
	modelLimit := q.ModelLimit
	if modelLimit <= 0 {
		modelLimit = 200000
	}

	comp, err := composer.ComposeContext(ctx, compose.Request{
		ProjectID:         q.ProjectID,
		Snapshot:          snapRef,
		ExplicitRecordIDs: q.ExplicitRecordIDs,
		Query:             strings.TrimSpace(q.Query),
		ScanLimit:         200,
		ModelLimitKnown:   true,
		ModelLimit:        modelLimit,
		Marker:            marker,
	})
	if err != nil {
		return MemoryPreviewResult{}, err
	}

	items := make([]PreviewIncludedItem, 0, len(comp.Items))
	for _, it := range comp.Items {
		labels := make([]string, 0, len(it.Labels))
		for _, lbl := range it.Labels {
			labels = append(labels, string(lbl))
		}
		items = append(items, PreviewIncludedItem{
			RecordID:  it.RecordID,
			VersionID: it.VersionID,
			Mandatory: it.Mandatory,
			Trust:     string(it.Trust),
			Mode:      string(it.Mode),
			Tokens:    it.Tokens,
			Labels:    labels,
		})
	}
	exclusions := make([]PreviewExcludedItem, 0, len(comp.Exclusions))
	for _, ex := range comp.Exclusions {
		exclusions = append(exclusions, PreviewExcludedItem{
			RecordID: ex.RecordID,
			Stage:    string(ex.Stage),
			Kind:     string(ex.Kind),
			Reason:   ex.Reason,
		})
	}

	return MemoryPreviewResult{
		Kind:         string(comp.Kind),
		Reason:       comp.Reason,
		Tokens:       comp.Tokens,
		MemoryBudget: comp.MemoryBudget,
		SearchStatus: string(comp.Search.Status),
		RenderedText: comp.Part.Text,
		Items:        items,
		Exclusions:   exclusions,
	}, nil
}
