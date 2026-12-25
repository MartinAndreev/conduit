package kanban

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// DecisionKind classifies pure Kanban domain rule outcomes.
type DecisionKind string

const (
	DecisionAllowed         DecisionKind = "allowed"
	DecisionInvalid         DecisionKind = "invalid"
	DecisionVersionConflict DecisionKind = "version_conflict"
	DecisionNotFound        DecisionKind = "not_found"
)

// CardDecision is the typed decision returned by Kanban domain rules.
type CardDecision struct {
	Kind               DecisionKind
	Code               string
	Reason             string
	NormalizedStatus   Status
	NormalizedPriority int
	NormalizedLabels   []string
}

// CanonicalColumns returns the 4 ordered Kanban columns.
func CanonicalColumns() []ColumnSpec {
	return []ColumnSpec{
		{ID: StatusBacklog, Title: "Backlog"},
		{ID: StatusInProgress, Title: "In Progress"},
		{ID: StatusInReview, Title: "In Review"},
		{ID: StatusDone, Title: "Done"},
	}
}

// ValidStatus reports whether s is a supported Kanban status column.
func ValidStatus(s Status) bool {
	return s == StatusBacklog || s == StatusInProgress || s == StatusInReview || s == StatusDone
}

// StatusLabel returns the human-readable label for a canonical status.
func StatusLabel(s Status) string {
	switch s {
	case StatusBacklog:
		return "Backlog"
	case StatusInProgress:
		return "In Progress"
	case StatusInReview:
		return "In Review"
	case StatusDone:
		return "Done"
	default:
		return string(s)
	}
}

// NormalizeExternalStatus maps arbitrary Linear/Jira/ClickUp/GitHub status
// names and kinds onto Conduit's 4 canonical Kanban columns.
func NormalizeExternalStatus(rawStatus, rawStatusKind string) Status {
	kind := strings.ToLower(strings.TrimSpace(rawStatusKind))
	name := strings.ToLower(strings.TrimSpace(rawStatus))

	// Check explicit review indicators first before generic "started".
	if strings.Contains(name, "review") || strings.Contains(name, "qa") || strings.Contains(name, "verify") || kind == "in_review" {
		return StatusInReview
	}
	switch kind {
	case "done", "completed", "closed", "merged", "canceled", "cancelled":
		return StatusDone
	case "in_progress", "started", "active":
		return StatusInProgress
	case "backlog", "triage", "unstarted", "todo":
		return StatusBacklog
	}
	switch {
	case strings.Contains(name, "done") || strings.Contains(name, "complete") || strings.Contains(name, "closed") || strings.Contains(name, "merged") || strings.Contains(name, "cancel"):
		return StatusDone
	case strings.Contains(name, "progress") || strings.Contains(name, "doing") || strings.Contains(name, "active") || strings.Contains(name, "wip"):
		return StatusInProgress
	default:
		return StatusBacklog
	}
}

// WriteFacts holds inputs for DecideCardWrite.
type WriteFacts struct {
	IsUpdate        bool
	ExistingFound   bool
	ExistingVersion int64
	ExpectedVersion int64
	ProjectID       string
	Title           string
	Description     string
	Status          Status
	Priority        int
	Position        int64
	Labels          []string
	ExternalURL     string
}

// DecideCardWrite validates creation or update of a local Kanban card.
func DecideCardWrite(f WriteFacts) CardDecision {
	if f.IsUpdate {
		if !f.ExistingFound {
			return CardDecision{Kind: DecisionNotFound, Code: "not_found", Reason: "kanban card does not exist"}
		}
		if f.ExpectedVersion > 0 && f.ExpectedVersion != f.ExistingVersion {
			return CardDecision{
				Kind:   DecisionVersionConflict,
				Code:   "version_conflict",
				Reason: fmt.Sprintf("expected version %d, stored version is %d", f.ExpectedVersion, f.ExistingVersion),
			}
		}
	}

	if strings.TrimSpace(f.ProjectID) == "" {
		return CardDecision{Kind: DecisionInvalid, Code: "missing_project_id", Reason: "project_id is required"}
	}
	title := strings.TrimSpace(f.Title)
	if title == "" {
		return CardDecision{Kind: DecisionInvalid, Code: "missing_title", Reason: "card title is required"}
	}
	if !utf8.ValidString(title) || len(title) > MaxTitleBytes {
		return CardDecision{Kind: DecisionInvalid, Code: "invalid_title", Reason: fmt.Sprintf("card title must be valid UTF-8 <= %d bytes", MaxTitleBytes)}
	}
	if !utf8.ValidString(f.Description) || len(f.Description) > MaxDescriptionBytes {
		return CardDecision{Kind: DecisionInvalid, Code: "invalid_description", Reason: fmt.Sprintf("card description must be valid UTF-8 <= %d bytes", MaxDescriptionBytes)}
	}

	status := f.Status
	if status == "" {
		status = StatusBacklog
	}
	if !ValidStatus(status) {
		return CardDecision{Kind: DecisionInvalid, Code: "invalid_status", Reason: fmt.Sprintf("unsupported status %q", f.Status)}
	}

	priority := f.Priority
	if priority == 0 {
		priority = 3
	}
	if priority < 1 || priority > 4 {
		return CardDecision{Kind: DecisionInvalid, Code: "invalid_priority", Reason: "priority must be between 1 (urgent) and 4 (low)"}
	}
	if f.Position < 0 {
		return CardDecision{Kind: DecisionInvalid, Code: "invalid_position", Reason: "position must be non-negative"}
	}

	cleanLabels := make([]string, 0, len(f.Labels))
	for _, raw := range f.Labels {
		lbl := strings.TrimSpace(raw)
		if lbl == "" {
			continue
		}
		if !utf8.ValidString(lbl) || len(lbl) > MaxLabelBytes {
			return CardDecision{Kind: DecisionInvalid, Code: "invalid_label", Reason: fmt.Sprintf("label exceeds %d bytes", MaxLabelBytes)}
		}
		if !slices.Contains(cleanLabels, lbl) {
			cleanLabels = append(cleanLabels, lbl)
		}
	}
	if len(cleanLabels) > MaxLabelCount {
		return CardDecision{Kind: DecisionInvalid, Code: "too_many_labels", Reason: fmt.Sprintf("at most %d labels allowed", MaxLabelCount)}
	}

	if extURL := strings.TrimSpace(f.ExternalURL); extURL != "" {
		lower := strings.ToLower(extURL)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			return CardDecision{Kind: DecisionInvalid, Code: "invalid_external_url", Reason: "external_url must start with http:// or https://"}
		}
	}

	return CardDecision{
		Kind:               DecisionAllowed,
		Code:               "allowed",
		Reason:             "kanban card write is valid",
		NormalizedStatus:   status,
		NormalizedPriority: priority,
		NormalizedLabels:   cleanLabels,
	}
}

// ExternalStoryInput is the pure input shape used to merge external PMProvider
// stories onto the Kanban board (Spec 020 Option A: external tool is source of
// truth for status/title while local Conduit thread/TODO/handover overlays stay
// attached).
type ExternalStoryInput struct {
	Provider    string
	ID          string
	Key         string
	Title       string
	Description string
	Status      string
	StatusKind  string
	Priority    int
	Assignee    string
	URL         string
	Labels      []string
	ProjectID   string
	ProjectName string
}

// MergeExternalStories merges external PMProvider stories into existing local
// BoardCards: if a local card is linked to (Provider, ID), the external story
// updates its title/status/url/assignee while retaining local thread/TODO/PR
// links; otherwise a new BoardCard is appended.
func MergeExternalStories(localCards []BoardCard, external []ExternalStoryInput) []BoardCard {
	out := slices.Clone(localCards)
	indexByExternal := make(map[string]int, len(out))
	for i, c := range out {
		if c.ExternalProvider != "" && c.ExternalID != "" {
			indexByExternal[externalKey(c.ExternalProvider, c.ExternalID)] = i
		}
	}

	for idx, ext := range external {
		prov := strings.ToLower(strings.TrimSpace(ext.Provider))
		extID := strings.TrimSpace(ext.ID)
		if prov == "" || extID == "" {
			continue
		}
		normStatus := NormalizeExternalStatus(ext.Status, ext.StatusKind)
		statusLabel := strings.TrimSpace(ext.Status)
		if statusLabel == "" {
			statusLabel = StatusLabel(normStatus)
		}
		prio := ext.Priority
		if prio < 1 || prio > 4 {
			prio = 3
		}
		key := strings.TrimSpace(ext.Key)
		if key == "" {
			key = extID
		}

		if existingIdx, found := indexByExternal[externalKey(prov, extID)]; found {
			c := out[existingIdx]
			c.Source = prov
			c.Key = key
			if strings.TrimSpace(ext.Title) != "" {
				c.Title = strings.TrimSpace(ext.Title)
			}
			if strings.TrimSpace(ext.Description) != "" {
				c.Description = ext.Description
			}
			c.Status = normStatus
			c.StatusLabel = statusLabel
			c.Priority = prio
			if strings.TrimSpace(ext.Assignee) != "" {
				c.Assignee = strings.TrimSpace(ext.Assignee)
			}
			if strings.TrimSpace(ext.URL) != "" {
				c.ExternalURL = strings.TrimSpace(ext.URL)
			}
			if len(ext.Labels) > 0 {
				c.Labels = slices.Clone(ext.Labels)
			}
			out[existingIdx] = c
			continue
		}

		out = append(out, BoardCard{
			ID:               fmt.Sprintf("ext:%s:%s", prov, extID),
			ProjectID:        ext.ProjectID,
			ProjectName:      ext.ProjectName,
			Source:           prov,
			Key:              key,
			Title:            strings.TrimSpace(ext.Title),
			Description:      ext.Description,
			Status:           normStatus,
			StatusLabel:      statusLabel,
			Priority:         prio,
			Position:         int64(10000 + idx),
			Labels:           slices.Clone(ext.Labels),
			Assignee:         strings.TrimSpace(ext.Assignee),
			ExternalProvider: prov,
			ExternalID:       extID,
			ExternalURL:      strings.TrimSpace(ext.URL),
			ReadOnly:         true,
		})
	}
	return out
}

func externalKey(provider, id string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "\x00" + strings.TrimSpace(id)
}
