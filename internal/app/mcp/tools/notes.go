package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

func noteTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolNotesRead,
				Description:        "Read, list, or search Markdown notes in the current project.",
				RequiredCapability: mcp.CapNotesRead,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"action":{"type":"string","enum":["get","list","search"]},
						"id":{"type":"string"},
						"slug":{"type":"string"},
						"query":{"type":"string"},
						"thread_only":{"type":"boolean"},
						"include_archived":{"type":"boolean"},
						"limit":{"type":"integer","minimum":1,"maximum":100},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["action"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.NoteStore != nil },
			Execute:       handleNotesRead,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolNotesWrite,
				Description:        "Create or update a Markdown note in the current project (cross-thread protected).",
				RequiredCapability: mcp.CapNotesWrite,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"action":{"type":"string","enum":["create","update"]},
						"id":{"type":"string"},
						"slug":{"type":"string"},
						"title":{"type":"string"},
						"content":{"type":"string"},
						"pinned":{"type":"boolean"},
						"project_wide":{"type":"boolean"},
						"expected_version":{"type":"integer"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["action","title","content"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.NoteStore != nil && p.ProjectWriter != nil },
			Execute:       handleNotesWrite,
		},
	}
}

func handleNotesRead(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.NoteStore == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Action          string `json:"action"`
		ID              string `json:"id"`
		Slug            string `json:"slug"`
		Query           string `json:"query"`
		ThreadOnly      bool   `json:"thread_only"`
		IncludeArchived bool   `json:"include_archived"`
		Limit           int    `json:"limit"`
		ProjectID       string `json:"project_id"`
		ThreadID        string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	switch args.Action {
	case "get":
		var (
			note projectstate.Note
			err  error
		)
		switch {
		case strings.TrimSpace(args.ID) != "":
			note, err = ports.NoteStore.GetByID(ctx, lease.ProjectID, strings.TrimSpace(args.ID))
		case strings.TrimSpace(args.Slug) != "":
			note, err = ports.NoteStore.GetBySlug(ctx, lease.ProjectID, strings.TrimSpace(args.Slug))
		default:
			return nil, &ToolError{Code: "invalid_arguments", Message: "notes_read get requires id or slug"}
		}
		if err != nil {
			if errors.Is(err, projectstate.ErrNotFound) {
				return nil, &ToolError{Code: "not_found", Message: "note not found in current project"}
			}
			return nil, err
		}
		return map[string]any{"note": note}, nil

	case "list":
		limit := clampLimit(args.Limit, defaultListLimit, maxListLimit)
		filter := projectstate.NoteFilter{
			ProjectID:       lease.ProjectID,
			IncludeArchived: args.IncludeArchived,
			Limit:           limit + 1,
		}
		if args.ThreadOnly {
			filter.ThreadID = lease.ThreadID
		}
		notes, err := ports.NoteStore.List(ctx, filter)
		if err != nil {
			return nil, err
		}
		truncated := false
		if len(notes) > limit {
			notes = notes[:limit]
			truncated = true
		}
		return map[string]any{"notes": notes, "truncated": truncated}, nil

	case "search":
		if strings.TrimSpace(args.Query) == "" {
			return nil, &ToolError{Code: "invalid_arguments", Message: "notes_read search requires query"}
		}
		limit := clampLimit(args.Limit, defaultListLimit, maxListLimit)
		res, err := ports.NoteStore.Search(ctx, projectstate.NoteSearchQuery{
			ProjectID:       lease.ProjectID,
			Text:            args.Query,
			IncludeArchived: args.IncludeArchived,
			ScanLimit:       defaultSearchScanLimit,
		})
		if err != nil {
			return nil, err
		}
		hits := res.Hits
		truncated := false
		if len(hits) > limit {
			hits = hits[:limit]
			truncated = true
		}
		return map[string]any{
			"hits":               hits,
			"scan_limit_reached": res.LimitReached,
			"truncated":          truncated,
		}, nil

	default:
		return nil, &ToolError{Code: "invalid_arguments", Message: "action must be get, list, or search"}
	}
}

func handleNotesWrite(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.NoteStore == nil || ports.ProjectWriter == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Action          string `json:"action"`
		ID              string `json:"id"`
		Slug            string `json:"slug"`
		Title           string `json:"title"`
		Content         string `json:"content"`
		Pinned          bool   `json:"pinned"`
		ProjectWide     bool   `json:"project_wide"`
		ExpectedVersion int64  `json:"expected_version"`
		ProjectID       string `json:"project_id"`
		ThreadID        string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	switch args.Action {
	case "create":
		threadID := lease.ThreadID
		if args.ProjectWide {
			threadID = ""
		}
		res, err := ports.ProjectWriter.CreateNote(ctx, projectsvc.CreateNoteRequest{
			ProjectID: lease.ProjectID,
			ThreadID:  threadID,
			Slug:      strings.TrimSpace(args.Slug),
			Title:     args.Title,
			Content:   args.Content,
			Pinned:    args.Pinned,
			Actor:     projectstate.ActorBot,
			ActorID:   lease.BotID,
			Now:       ports.now(),
		})
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if res.Decision.Kind != projectstate.NoteWriteAllowed {
			return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
		}
		return map[string]any{"note": res.Note, "redaction_findings": len(res.Findings)}, nil

	case "update":
		if strings.TrimSpace(args.ID) == "" {
			return nil, &ToolError{Code: "invalid_arguments", Message: "notes_write update requires id"}
		}
		existing, err := ports.NoteStore.GetByID(ctx, lease.ProjectID, strings.TrimSpace(args.ID))
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if existing.ThreadID != "" && existing.ThreadID != lease.ThreadID {
			return nil, fmt.Errorf("%w: note belongs to another thread", mcp.ErrScopeDenied)
		}
		slug := strings.TrimSpace(args.Slug)
		if slug == "" {
			slug = existing.Slug
		}
		res, err := ports.ProjectWriter.UpdateNote(ctx, projectsvc.UpdateNoteRequest{
			ID:              existing.ID,
			ProjectID:       lease.ProjectID,
			ThreadID:        existing.ThreadID,
			Slug:            slug,
			Title:           args.Title,
			Content:         args.Content,
			Pinned:          args.Pinned,
			ArchivedAt:      existing.ArchivedAt,
			Actor:           projectstate.ActorBot,
			ActorID:         lease.BotID,
			ExpectedVersion: args.ExpectedVersion,
			Now:             ports.now(),
		})
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if res.Decision.Kind != projectstate.NoteWriteAllowed {
			return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
		}
		return map[string]any{"note": res.Note, "redaction_findings": len(res.Findings)}, nil

	default:
		return nil, &ToolError{Code: "invalid_arguments", Message: "action must be create or update"}
	}
}
