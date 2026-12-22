package client

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
)

func (c *Client) OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error) {
	var out domainchat.Conversation
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/chat"
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) OpenThreadDM(ctx context.Context, projectID, threadID, botID string) (domainchat.Conversation, error) {
	var out domainchat.Conversation
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/dm/" + url.PathEscape(botID)
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) OpenGlobalHomeChat(ctx context.Context, botID string) (domainchat.Conversation, error) {
	var out domainchat.Conversation
	path := "/api/v1/bots/" + url.PathEscape(botID) + "/home-chat"
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) ListGlobalHomeChats(ctx context.Context) ([]domainchat.Conversation, error) {
	var out struct {
		Conversations []domainchat.Conversation `json:"conversations"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/bots/home-chats", nil, &out)
	return out.Conversations, err
}

func (c *Client) GetThreadChatSnapshot(ctx context.Context, projectID, threadID string, limit int) (appchat.ThreadSnapshot, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	suffix := ""
	if enc := q.Encode(); enc != "" {
		suffix = "?" + enc
	}
	var out appchat.ThreadSnapshot
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/chat/snapshot" + suffix
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) GetThreadChatSettings(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error) {
	var out domainchat.ThreadSettings
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/chat/settings"
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) UpdateThreadChatSettings(ctx context.Context, req appchat.UpdateThreadSettingsRequest) (domainchat.ThreadSettings, error) {
	var out domainchat.ThreadSettings
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/threads/" + url.PathEscape(req.ThreadID) + "/chat/settings"
	err := c.doJSON(ctx, http.MethodPut, path, req, &out)
	return out, err
}

func (c *Client) SendChatMessage(ctx context.Context, conversationID string, req appchat.SendMessageRequest) (appchat.SendMessageResult, error) {
	var out appchat.SendMessageResult
	body := map[string]any{
		"author_id":        req.AuthorID,
		"content":          req.Content,
		"explicit_targets": req.ExplicitTargets,
		"attachment_ids":   req.AttachmentIDs,
		"workspace_dir":    req.WorkspaceDir,
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(conversationID)+"/messages", body, &out)
	return out, err
}

func (c *Client) ListChatMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]domainchat.Message, error) {
	q := url.Values{}
	if afterSeq > 0 {
		q.Set("after_seq", strconv.FormatInt(afterSeq, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	suffix := ""
	if enc := q.Encode(); enc != "" {
		suffix = "?" + enc
	}
	var out struct {
		Messages []domainchat.Message `json:"messages"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(conversationID)+"/messages"+suffix, nil, &out)
	return out.Messages, err
}

func (c *Client) UploadChatAttachment(ctx context.Context, conversationID, fileName, mediaType string, data []byte) (domainchat.Attachment, error) {
	var out domainchat.Attachment
	body := map[string]string{
		"file_name":   fileName,
		"media_type":  mediaType,
		"data_base64": base64.StdEncoding.EncodeToString(data),
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(conversationID)+"/attachments", body, &out)
	return out, err
}

func (c *Client) CompactConversation(ctx context.Context, conversationID string, keepRecent int) (appchat.CompactResult, error) {
	var out appchat.CompactResult
	body := map[string]any{"keep_recent": keepRecent}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(conversationID)+"/compact", body, &out)
	return out, err
}

func (c *Client) ListSlashCommands(ctx context.Context, mode domainchat.ConversationMode, projectID, prefix string) ([]domainchat.SlashCommandItem, error) {
	q := url.Values{}
	if mode != "" {
		q.Set("mode", string(mode))
	}
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	suffix := ""
	if enc := q.Encode(); enc != "" {
		suffix = "?" + enc
	}
	var out struct {
		Commands []domainchat.SlashCommandItem `json:"commands"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/chat/slash-commands"+suffix, nil, &out)
	return out.Commands, err
}

func (c *Client) PauseThreadChat(ctx context.Context, projectID, threadID, reason string, stop bool) error {
	action := "pause"
	if stop {
		action = "stop"
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/chat/" + action
	return c.doJSON(ctx, http.MethodPost, path, map[string]string{"reason": reason}, nil)
}

func (c *Client) ResumeThreadChat(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error) {
	var out domainchat.ThreadSettings
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/chat/resume"
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) PauseGlobalChat(ctx context.Context, reason string, stop bool) (appchat.GlobalPauseState, error) {
	action := "pause-all"
	if stop {
		action = "stop-all"
	}
	var out struct {
		State appchat.GlobalPauseState `json:"state"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/chat/"+action, map[string]string{"reason": reason}, &out)
	return out.State, err
}

func (c *Client) ResumeGlobalChat(ctx context.Context) (appchat.GlobalPauseState, error) {
	var out appchat.GlobalPauseState
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/chat/resume-all", nil, &out)
	return out, err
}
