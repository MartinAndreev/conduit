package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/mcp"
)

// PMStoriesPort is the consumer-side read port satisfied by internal/app/pm.Service
// so bots and @assistant can inspect Linear, GitHub Spec Kit, Jira, and ClickUp
// stories and comments before proposing approval-gated `conduit_pm_update` actions.
type PMStoriesPort interface {
	ListStories(ctx context.Context, q apppm.ListStoriesQuery) (apppm.ListStoriesResult, error)
	GetStoryDetail(ctx context.Context, q apppm.GetStoryQuery) (apppm.StoryDetail, error)
}

func pmTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPMListStories,
				Description:        "List stories or specs from an enabled PM provider (linear, speckit, jira, clickup) for the current project.",
				RequiredCapability: mcp.CapPMRead,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"provider":{"type":"string","enum":["linear","speckit","jira","clickup"]},
						"team":{"type":"string"},
						"project_key":{"type":"string"},
						"status":{"type":"string"},
						"query":{"type":"string"},
						"limit":{"type":"integer","minimum":1,"maximum":100},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["provider"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.PM != nil },
			Execute:       handlePMListStories,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPMGetStory,
				Description:        "Read a full story/spec, tasks.md progress, and inline comments from a PM provider (linear, speckit, jira, clickup).",
				RequiredCapability: mcp.CapPMRead,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"provider":{"type":"string","enum":["linear","speckit","jira","clickup"]},
						"story_id":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["provider","story_id"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.PM != nil },
			Execute:       handlePMGetStory,
		},
	}
}

func handlePMListStories(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.PM == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Provider   string `json:"provider"`
		Team       string `json:"team"`
		ProjectKey string `json:"project_key"`
		Status     string `json:"status"`
		Query      string `json:"query"`
		Limit      int    `json:"limit"`
		ProjectID  string `json:"project_id"`
		ThreadID   string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	res, err := ports.PM.ListStories(ctx, apppm.ListStoriesQuery{
		ProjectID:  lease.ProjectID,
		Provider:   strings.TrimSpace(args.Provider),
		Team:       strings.TrimSpace(args.Team),
		ProjectKey: strings.TrimSpace(args.ProjectKey),
		Status:     strings.TrimSpace(args.Status),
		Query:      strings.TrimSpace(args.Query),
		Limit:      clampLimit(args.Limit, defaultListLimit, maxListLimit),
	})
	if err != nil {
		return nil, mapPMErr(err)
	}
	return res, nil
}

func handlePMGetStory(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.PM == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Provider  string `json:"provider"`
		StoryID   string `json:"story_id"`
		ProjectID string `json:"project_id"`
		ThreadID  string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.StoryID) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "story_id is required"}
	}
	detail, err := ports.PM.GetStoryDetail(ctx, apppm.GetStoryQuery{
		ProjectID: lease.ProjectID,
		Provider:  strings.TrimSpace(args.Provider),
		StoryID:   strings.TrimSpace(args.StoryID),
	})
	if err != nil {
		return nil, mapPMErr(err)
	}
	return detail, nil
}

func mapPMErr(err error) error {
	switch {
	case errors.Is(err, apppm.ErrInvalidRequest):
		return &ToolError{Code: "invalid_arguments", Message: err.Error()}
	case errors.Is(err, apppm.ErrProviderNotFound):
		return &ToolError{Code: "provider_unavailable", Message: err.Error()}
	default:
		return err
	}
}
