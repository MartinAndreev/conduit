// Package kanban defines core domain entities, view models, persistence ports,
// and pure rules for Conduit's built-in Turso Kanban board and unified
// multi-project / PMProvider board aggregation (CON-16 / Spec 020).
// It performs no I/O and acquires no locks.
package kanban

import (
	"errors"
	"time"
)

const (
	MaxTitleBytes       = 512
	MaxDescriptionBytes = 16 * 1024
	MaxKeyBytes         = 64
	MaxLabelCount       = 16
	MaxLabelBytes       = 64
)

var (
	ErrNotFound        = errors.New("kanban card not found")
	ErrVersionConflict = errors.New("kanban card version conflict")
	ErrInvalidRequest  = errors.New("invalid kanban card request")
)

// Status represents a canonical Conduit Kanban workflow column.
type Status string

const (
	StatusBacklog    Status = "backlog"
	StatusInProgress Status = "in_progress"
	StatusInReview   Status = "in_review"
	StatusDone       Status = "done"
)

// SourceLocal identifies cards persisted in Conduit's built-in Turso Kanban.
const SourceLocal = "local"

// Card is a durable local Kanban card stored in Turso.
type Card struct {
	ID               string    `json:"id"`
	ProjectID        string    `json:"project_id"`
	Key              string    `json:"key"`
	Title            string    `json:"title"`
	Description      string    `json:"description,omitempty"`
	Status           Status    `json:"status"`
	Priority         int       `json:"priority"`
	Position         int64     `json:"position"`
	Labels           []string  `json:"labels,omitempty"`
	Assignee         string    `json:"assignee,omitempty"`
	LinkedThreadID   string    `json:"linked_thread_id,omitempty"`
	ExternalProvider string    `json:"external_provider,omitempty"`
	ExternalID       string    `json:"external_id,omitempty"`
	ExternalURL      string    `json:"external_url,omitempty"`
	Version          int64     `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// LinkedThreadSummary summarizes the 1:1 Conduit thread attached to a card.
type LinkedThreadSummary struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Slug       string `json:"slug"`
	Status     string `json:"status"`
	BaseBranch string `json:"base_branch,omitempty"`
}

// LinkedPRSummary summarizes the PR/CI status linked to a card's thread.
type LinkedPRSummary struct {
	ExternalID string `json:"external_id,omitempty"`
	Number     int    `json:"number,omitempty"`
	Title      string `json:"title"`
	State      string `json:"state"`
	CIStatus   string `json:"ci_status,omitempty"`
	URL        string `json:"url,omitempty"`
	Draft      bool   `json:"draft,omitempty"`
}

// TodoProgressSummary reports live operational TODO progress inside the card's
// linked thread so humans and bots see work progress at a glance on the board.
type TodoProgressSummary struct {
	Total      int `json:"total"`
	Done       int `json:"done"`
	InProgress int `json:"in_progress"`
	Blocked    int `json:"blocked"`
}

// BoardCard is the enriched card projection returned by Global & Per-Project
// Kanban queries, transparently unifying built-in Turso cards and external
// PMProvider stories (Linear, Jira, ClickUp, GitHub Spec Kit).
type BoardCard struct {
	ID                    string               `json:"id"`
	ProjectID             string               `json:"project_id"`
	ProjectName           string               `json:"project_name"`
	Source                string               `json:"source"`
	Key                   string               `json:"key"`
	Title                 string               `json:"title"`
	Description           string               `json:"description,omitempty"`
	Status                Status               `json:"status"`
	StatusLabel           string               `json:"status_label,omitempty"`
	Priority              int                  `json:"priority"`
	Position              int64                `json:"position"`
	Labels                []string             `json:"labels,omitempty"`
	Assignee              string               `json:"assignee,omitempty"`
	ExternalProvider      string               `json:"external_provider,omitempty"`
	ExternalID            string               `json:"external_id,omitempty"`
	ExternalURL           string               `json:"external_url,omitempty"`
	LinkedThread          *LinkedThreadSummary `json:"linked_thread,omitempty"`
	PR                    *LinkedPRSummary     `json:"pr,omitempty"`
	TodoProgress          *TodoProgressSummary `json:"todo_progress,omitempty"`
	HandoverCount         int                  `json:"handover_count,omitempty"`
	LatestHandoverSummary string               `json:"latest_handover_summary,omitempty"`
	ReadOnly              bool                 `json:"read_only,omitempty"`
	Version               int64                `json:"version,omitempty"`
	CreatedAt             time.Time            `json:"created_at"`
	UpdatedAt             time.Time            `json:"updated_at"`
}

// ColumnSpec describes one canonical Kanban column.
type ColumnSpec struct {
	ID    Status `json:"id"`
	Title string `json:"title"`
}

// BoardProjectSummary describes a project participating in the Kanban board
// (used to render project filters and per-project swimlanes).
type BoardProjectSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CardCount int    `json:"card_count"`
}

// BoardProviderStatus reports external PMProvider sync status without letting
// one unavailable plugin fail the entire Kanban board.
type BoardProviderStatus struct {
	PluginID string `json:"plugin_id"`
	Provider string `json:"provider"`
	Healthy  bool   `json:"healthy"`
	Count    int    `json:"count"`
	Error    string `json:"error,omitempty"`
}

// BoardView is the complete response payload for global or per-project Kanban.
type BoardView struct {
	Scope     string                `json:"scope"`
	ProjectID string                `json:"project_id,omitempty"`
	Columns   []ColumnSpec          `json:"columns"`
	Cards     []BoardCard           `json:"cards"`
	Projects  []BoardProjectSummary `json:"projects"`
	Providers []BoardProviderStatus `json:"providers,omitempty"`
}
