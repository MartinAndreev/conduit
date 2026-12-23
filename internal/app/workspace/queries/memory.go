package queries

import (
	"context"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory/compose"
)

// ListProjectMemoryQuery queries project memory records for the Inspector.
type ListProjectMemoryQuery struct {
	ProjectID string
	Text      string
	Limit     int
}

// ProjectMemoryItem is a read-model DTO for Project Memory Inspector rows.
type ProjectMemoryItem struct {
	ID        string    `json:"id"`
	Category  string    `json:"category"`
	Status    string    `json:"status"`
	Trust     string    `json:"trust"`
	Content   string    `json:"content"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Approved  bool      `json:"approved"`
}

// MemoryHandler serves read-only Project Memory queries.
type MemoryHandler struct {
	Memory compose.MemoryReader
}

func (h MemoryHandler) ListProjectMemory(ctx context.Context, q ListProjectMemoryQuery) ([]ProjectMemoryItem, error) {
	if h.Memory == nil {
		return []ProjectMemoryItem{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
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
		out = append(out, ProjectMemoryItem{
			ID:        c.Record.ID,
			Category:  string(c.Record.Category),
			Status:    string(c.Record.Status),
			Trust:     string(c.Version.Trust),
			Content:   c.Version.Content,
			Version:   c.Record.Version,
			UpdatedAt: c.VersionCreatedAt,
			Approved:  c.ExactVersionApproved,
		})
	}
	return out, nil
}
