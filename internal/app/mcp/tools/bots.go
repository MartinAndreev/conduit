package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/mcp"
)

// BotMemoryPort is satisfied by internal/app/bots.Service for reading and
// self-updating 2-layer Bot Memory (global + per-project).
type BotMemoryPort interface {
	ReadBotMemory(ctx context.Context, rawBotID string, scope domainbots.MemoryScope, projectID string) (domainbots.BotMemoryDocument, error)
	UpdateBotMemory(ctx context.Context, req appbots.UpdateBotMemoryRequest) (appbots.UpdateBotMemoryResult, error)
}

// BotProfilePort is satisfied by internal/app/bots.Service for Global Home Chat
// updates to user-local SOUL.md and SKILL.md files.
type BotProfilePort interface {
	UpdateBotSoul(ctx context.Context, req appbots.UpdateBotSoulRequest) (appbots.UpdateBotSoulResult, error)
	UpsertUserSkill(ctx context.Context, req appbots.UpsertUserSkillRequest) (domainbots.Skill, string, error)
}

func botTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolReadBotMemory,
				Description:        "Read this bot's own local Bot Memory (global or current project scope).",
				RequiredCapability: mcp.CapBotMemoryRead,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"scope":{"type":"string","enum":["global","project"]},
						"project_id":{"type":"string"}
					},
					"required":["scope"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.BotMemory != nil },
			Execute:       handleReadBotMemory,
		},
		{
			Spec: mcp.ToolSpec{
				Name: mcp.ToolUpdateBotMemory,
				Description: "Update this bot's own local Bot Memory (global or current project scope) with automatic redaction and version history. " +
					"Proactively save durable user preferences/corrections (scope='global') and project decisions/accepted trade-offs (scope='project'). " +
					"Always call conduit_read_bot_memory first, pass expected_version and a short summary, date new bullets ([YYYY-MM-DD]), replace stale lines instead of duplicating, and never store secrets or transient status.",
				RequiredCapability: mcp.CapBotMemoryWrite,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"scope":{"type":"string","enum":["global","project"]},
						"content":{"type":"string"},
						"summary":{"type":"string"},
						"expected_version":{"type":"integer","minimum":0},
						"project_id":{"type":"string"}
					},
					"required":["scope","content"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.BotMemory != nil },
			Execute:       handleUpdateBotMemory,
		},
		{
			Spec: mcp.ToolSpec{
				Name: mcp.ToolUpdateSoul,
				Description: "Update this bot's user-local SOUL.md profile (works in Global Home Chat and project chats). " +
					"Call this immediately when the user gives a standing instruction about how you work, your boundaries, tone, or workflow (e.g. 'never push before I ask'), and briefly confirm what you saved. " +
					"Never modify SOUL.md on your own initiative without a clear user instruction.",
				RequiredCapability: mcp.CapBotUpdateSoul,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"content":{"type":"string"}
					},
					"required":["content"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.BotProfiles != nil },
			Execute:       handleUpdateSoul,
		},
		{
			Spec: mcp.ToolSpec{
				Name: mcp.ToolUpdateSkill,
				Description: "Create or update a SKILL.md skill (Global Home Chat only). " +
					"IMPORTANT: Before updating or overriding a skill, ALWAYS ask the user whether they want " +
					"a private bot-only copy (scope='bot', saved under ~/.conduit/bots/<bot-id>/skills/ and affecting only this bot) " +
					"or an update to the shared global skill (scope='global', saved under ~/.conduit/skills/ and affecting all bots). " +
					"Never overwrite a global skill without explicit user confirmation of scope.",
				RequiredCapability: mcp.CapBotUpdateSkill,
				Scope:              mcp.ToolScopeGlobalHome,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"scope":{"type":"string","enum":["bot","global"],"description":"'bot' saves a private copy only for this bot; 'global' updates the shared skill for all bots. Ask the user first if they have not explicitly specified scope."},
						"id":{"type":"string"},
						"name":{"type":"string"},
						"description":{"type":"string"},
						"slash_command":{"type":"string"},
						"roles":{"type":"array","items":{"type":"string"}},
						"tags":{"type":"array","items":{"type":"string"}},
						"body":{"type":"string"}
					},
					"required":["scope","id","name","description","body"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.BotProfiles != nil },
			Execute:       handleUpdateSkill,
		},
	}
}

func handleReadBotMemory(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.BotMemory == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Scope     string `json:"scope"`
		ProjectID string `json:"project_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	scope := domainbots.MemoryScope(strings.TrimSpace(args.Scope))
	projectID := ""
	if scope == domainbots.MemoryScopeProject {
		if lease.ScopeKind != mcp.ScopeProjectThread || strings.TrimSpace(lease.ProjectID) == "" {
			return nil, mcp.ErrCrossProjectDenied
		}
		projectID = lease.ProjectID
	} else if scope != domainbots.MemoryScopeGlobal {
		return nil, &ToolError{Code: "invalid_arguments", Message: "scope must be 'global' or 'project'"}
	}
	doc, err := ports.BotMemory.ReadBotMemory(ctx, lease.BotID, scope, projectID)
	if err != nil {
		return nil, mapBotsErr(err)
	}
	return map[string]any{
		"bot_id":       doc.BotID,
		"scope":        doc.Scope,
		"project_id":   doc.ProjectID,
		"version":      doc.Version,
		"content_hash": doc.ContentHash,
		"content":      doc.Content,
	}, nil
}

func handleUpdateBotMemory(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.BotMemory == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Scope           string `json:"scope"`
		Content         string `json:"content"`
		Summary         string `json:"summary"`
		ExpectedVersion *int64 `json:"expected_version"`
		ProjectID       string `json:"project_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	scope := domainbots.MemoryScope(strings.TrimSpace(args.Scope))
	projectID := ""
	if scope == domainbots.MemoryScopeProject {
		if lease.ScopeKind != mcp.ScopeProjectThread || strings.TrimSpace(lease.ProjectID) == "" {
			return nil, mcp.ErrCrossProjectDenied
		}
		projectID = lease.ProjectID
	} else if scope != domainbots.MemoryScopeGlobal {
		return nil, &ToolError{Code: "invalid_arguments", Message: "scope must be 'global' or 'project'"}
	}

	req := appbots.UpdateBotMemoryRequest{
		Actor:          domainbots.MemoryActorBot,
		CallerBotID:    lease.BotID,
		TargetBotID:    lease.BotID,
		Scope:          scope,
		ProjectID:      projectID,
		LeaseScopeKind: lease.ScopeKind,
		LeaseProjectID: lease.ProjectID,
		Content:        args.Content,
		Summary:        args.Summary,
	}
	if args.ExpectedVersion != nil {
		req.HasExpectedVersion = true
		req.ExpectedVersion = *args.ExpectedVersion
	}

	res, err := ports.BotMemory.UpdateBotMemory(ctx, req)
	if err != nil {
		return nil, mapBotsErr(err)
	}
	return map[string]any{
		"decision":     res.Decision.Kind,
		"bot_id":       res.Document.BotID,
		"scope":        res.Document.Scope,
		"project_id":   res.Document.ProjectID,
		"version":      res.Document.Version,
		"content_hash": res.Document.ContentHash,
		"redacted":     len(res.RedactionFindings) > 0,
	}, nil
}

func handleUpdateSoul(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.BotProfiles == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Content string `json:"content"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	res, err := ports.BotProfiles.UpdateBotSoul(ctx, appbots.UpdateBotSoulRequest{
		BotID:   lease.BotID,
		Content: args.Content,
	})
	if err != nil {
		return nil, mapBotsErr(err)
	}
	return res, nil
}

func handleUpdateSkill(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.BotProfiles == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Scope        string   `json:"scope"`
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Description  string   `json:"description"`
		SlashCommand string   `json:"slash_command"`
		Roles        []string `json:"roles"`
		Tags         []string `json:"tags"`
		Body         string   `json:"body"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	scope := domainbots.SkillScope(strings.TrimSpace(args.Scope))
	if scope != domainbots.SkillScopeBot && scope != domainbots.SkillScopeGlobal {
		return nil, &ToolError{
			Code:    "invalid_arguments",
			Message: "scope is required and must be 'bot' (private copy for this bot) or 'global' (shared skill for all bots); ask the user before overwriting a global skill",
		}
	}
	roles := make([]mcp.Role, 0, len(args.Roles))
	for _, r := range args.Roles {
		roles = append(roles, mcp.Role(strings.TrimSpace(r)))
	}
	sk, path, err := ports.BotProfiles.UpsertUserSkill(ctx, appbots.UpsertUserSkillRequest{
		Scope: scope,
		BotID: lease.BotID,
		Skill: domainbots.Skill{
			ID:           domainbots.SkillID(strings.TrimSpace(args.ID)),
			Name:         strings.TrimSpace(args.Name),
			Description:  strings.TrimSpace(args.Description),
			SlashCommand: strings.TrimSpace(args.SlashCommand),
			Roles:        roles,
			Tags:         args.Tags,
			Body:         args.Body,
		},
	})
	if err != nil {
		return nil, mapBotsErr(err)
	}
	return map[string]any{
		"scope":         scope,
		"owner_bot_id":  sk.OwnerBotID,
		"skill_id":      sk.ID,
		"name":          sk.Name,
		"slash_command": sk.SlashCommand,
		"file_path":     path,
	}, nil
}

func mapBotsErr(err error) error {
	switch {
	case errors.Is(err, domainbots.ErrUntrustedRepo):
		return &ToolError{Code: "untrusted_repo", Message: err.Error()}
	case errors.Is(err, domainbots.ErrAccessDenied):
		return mcp.ErrCrossProjectDenied
	case errors.Is(err, domainbots.ErrVersionConflict):
		return &ToolError{Code: "version_conflict", Message: err.Error()}
	case errors.Is(err, domainbots.ErrSizeExceeded):
		return &ToolError{Code: "size_exceeded", Message: err.Error()}
	case errors.Is(err, domainbots.ErrNotFound):
		return &ToolError{Code: "not_found", Message: err.Error()}
	case errors.Is(err, domainbots.ErrInvalidDefinition):
		return &ToolError{Code: "invalid_arguments", Message: err.Error()}
	default:
		return err
	}
}
