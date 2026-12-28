package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
)

func buildProjectQuery(projectID, repoRoot string) string {
	q := url.Values{}
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	if repoRoot != "" {
		q.Set("repo_root", repoRoot)
	}
	if encoded := q.Encode(); encoded != "" {
		return "?" + encoded
	}
	return ""
}

func (c *Client) ListBots(ctx context.Context, projectID, repoRoot string) ([]domainbots.EffectiveBotProfile, error) {
	var out struct {
		Bots []domainbots.EffectiveBotProfile `json:"bots"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots"+buildProjectQuery(projectID, repoRoot), nil, &out)
	return out.Bots, err
}

func (c *Client) GetBot(ctx context.Context, botID, projectID, repoRoot string) (domainbots.EffectiveBotProfile, error) {
	var out domainbots.EffectiveBotProfile
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots/"+url.PathEscape(botID)+buildProjectQuery(projectID, repoRoot), nil, &out)
	return out, err
}

func (c *Client) UpdateBotSoul(ctx context.Context, botID, content string) (appbots.UpdateBotSoulResult, error) {
	var out appbots.UpdateBotSoulResult
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/bots/"+url.PathEscape(botID)+"/soul", map[string]string{"content": content}, &out)
	return out, err
}

func (c *Client) ReadBotMemory(ctx context.Context, botID string, scope domainbots.MemoryScope, projectID string) (domainbots.BotMemoryDocument, error) {
	q := url.Values{}
	q.Set("scope", string(scope))
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	var out domainbots.BotMemoryDocument
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots/"+url.PathEscape(botID)+"/memory?"+q.Encode(), nil, &out)
	return out, err
}

func (c *Client) UpdateBotMemory(ctx context.Context, botID string, scope domainbots.MemoryScope, projectID, content, summary string) (appbots.UpdateBotMemoryResult, error) {
	var out appbots.UpdateBotMemoryResult
	body := map[string]any{
		"scope":      scope,
		"project_id": projectID,
		"content":    content,
		"summary":    summary,
	}
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/bots/"+url.PathEscape(botID)+"/memory", body, &out)
	return out, err
}

func (c *Client) ListBotMemoryHistory(ctx context.Context, botID string, scope domainbots.MemoryScope, projectID string, limit int) ([]domainbots.BotMemoryRevision, error) {
	q := url.Values{}
	q.Set("scope", string(scope))
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out struct {
		Revisions []domainbots.BotMemoryRevision `json:"revisions"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots/"+url.PathEscape(botID)+"/memory/history?"+q.Encode(), nil, &out)
	return out.Revisions, err
}

func (c *Client) RollbackBotMemory(ctx context.Context, botID string, scope domainbots.MemoryScope, projectID string, targetVersion int64, summary string) (appbots.UpdateBotMemoryResult, error) {
	var out appbots.UpdateBotMemoryResult
	body := map[string]any{
		"scope":          scope,
		"project_id":     projectID,
		"target_version": targetVersion,
		"summary":        summary,
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/bots/"+url.PathEscape(botID)+"/memory/rollback", body, &out)
	return out, err
}

func (c *Client) ListSkills(ctx context.Context, projectID, repoRoot string) ([]domainbots.Skill, error) {
	var out struct {
		Skills []domainbots.Skill `json:"skills"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/skills"+buildProjectQuery(projectID, repoRoot), nil, &out)
	return out.Skills, err
}

func (c *Client) ListGroups(ctx context.Context, projectID, repoRoot string) ([]domainbots.BotGroup, error) {
	var out struct {
		Groups []domainbots.BotGroup `json:"groups"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/groups"+buildProjectQuery(projectID, repoRoot), nil, &out)
	return out.Groups, err
}

func (c *Client) GetLocalMappings(ctx context.Context) (domainbots.LocalMappingConfig, error) {
	var out domainbots.LocalMappingConfig
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots/mappings", nil, &out)
	return out, err
}

func (c *Client) SetLocalMappings(ctx context.Context, cfg domainbots.LocalMappingConfig) (domainbots.LocalMappingConfig, error) {
	var out domainbots.LocalMappingConfig
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/bots/mappings", cfg, &out)
	return out, err
}

func (c *Client) InspectRepoTrust(ctx context.Context, projectID, repoRoot string) (appbots.RepoTrustInspection, error) {
	var out appbots.RepoTrustInspection
	q := ""
	if repoRoot != "" {
		q = "?repo_root=" + url.QueryEscape(repoRoot)
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID)+"/repo-trust"+q, nil, &out)
	return out, err
}

func (c *Client) ApproveRepoTrust(ctx context.Context, projectID, repoRoot, manifestHash string, allowWrite, allowShell, allowAutoTriggers bool) (appbots.RepoTrustInspection, error) {
	var out appbots.RepoTrustInspection
	body := map[string]any{
		"repo_root":           repoRoot,
		"manifest_hash":       manifestHash,
		"allow_write":         allowWrite,
		"allow_shell":         allowShell,
		"allow_auto_triggers": allowAutoTriggers,
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(projectID)+"/repo-trust/approve", body, &out)
	return out, err
}

func (c *Client) RevokeRepoTrust(ctx context.Context, projectID, repoRoot string) (appbots.RepoTrustInspection, error) {
	var out appbots.RepoTrustInspection
	q := ""
	if repoRoot != "" {
		q = "?repo_root=" + url.QueryEscape(repoRoot)
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(projectID)+"/repo-trust/revoke"+q, nil, &out)
	return out, err
}
