package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
)

// maxAttachmentUploadBodyBytes bounds JSON/base64 or raw attachment upload HTTP bodies.
const maxAttachmentUploadBodyBytes = 16 * 1024 * 1024

func (s *Server) registerChatRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/chat", s.requireBearer(http.HandlerFunc(s.handleOpenGroupChat)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/chat/snapshot", s.requireBearer(http.HandlerFunc(s.handleGetThreadChatSnapshot)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/chat/settings", s.requireBearer(http.HandlerFunc(s.handleGetThreadChatSettings)))
	mux.Handle("PUT /api/v1/projects/{projectId}/threads/{threadId}/chat/settings", s.requireBearer(http.HandlerFunc(s.handleUpdateThreadChatSettings)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/chat/pause", s.requireBearer(http.HandlerFunc(s.handlePauseThreadChat)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/chat/stop", s.requireBearer(http.HandlerFunc(s.handleStopThreadChat)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/chat/resume", s.requireBearer(http.HandlerFunc(s.handleResumeThreadChat)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/dm/{botId}", s.requireBearer(http.HandlerFunc(s.handleOpenThreadDM)))

	mux.Handle("GET /api/v1/bots/home-chats", s.requireBearer(http.HandlerFunc(s.handleListGlobalHomeChats)))
	mux.Handle("POST /api/v1/bots/{botId}/home-chat", s.requireBearer(http.HandlerFunc(s.handleOpenGlobalHomeChat)))

	mux.Handle("GET /api/v1/conversations/{conversationId}", s.requireBearer(http.HandlerFunc(s.handleGetConversation)))
	mux.Handle("GET /api/v1/conversations/{conversationId}/model", s.requireBearer(http.HandlerFunc(s.handleGetConversationModel)))
	mux.Handle("PUT /api/v1/conversations/{conversationId}/model", s.requireBearer(http.HandlerFunc(s.handleSetConversationModel)))
	mux.Handle("DELETE /api/v1/conversations/{conversationId}/model", s.requireBearer(http.HandlerFunc(s.handleResetConversationModel)))
	mux.Handle("GET /api/v1/conversations/{conversationId}/context", s.requireBearer(http.HandlerFunc(s.handleGetConversationContext)))
	mux.Handle("GET /api/v1/conversations/{conversationId}/messages", s.requireBearer(http.HandlerFunc(s.handleListMessages)))
	mux.Handle("POST /api/v1/conversations/{conversationId}/messages", s.requireBearer(http.HandlerFunc(s.handleSendMessage)))
	mux.Handle("POST /api/v1/conversations/{conversationId}/stop", s.requireBearer(http.HandlerFunc(s.handleStopConversation)))
	mux.Handle("POST /api/v1/conversations/{conversationId}/attachments", s.requireBearer(http.HandlerFunc(s.handleUploadAttachment)))
	mux.Handle("POST /api/v1/conversations/{conversationId}/compact", s.requireBearer(http.HandlerFunc(s.handleCompactConversation)))
	mux.Handle("POST /api/v1/conversations/{conversationId}/suggest-prompt", s.requireBearer(http.HandlerFunc(s.handleSuggestNextPrompt)))
	mux.Handle("GET /api/v1/attachments/{attachmentId}", s.requireBearer(http.HandlerFunc(s.handleDownloadAttachment)))

	mux.Handle("GET /api/v1/chat/defaults", s.requireBearer(http.HandlerFunc(s.handleGetChatDefaults)))
	mux.Handle("PUT /api/v1/chat/defaults", s.requireBearer(http.HandlerFunc(s.handleUpdateChatDefaults)))
	mux.Handle("GET /api/v1/chat/slash-commands", s.requireBearer(http.HandlerFunc(s.handleListSlashCommands)))
	mux.Handle("POST /api/v1/chat/pause-all", s.requireBearer(http.HandlerFunc(s.handlePauseGlobalChat)))
	mux.Handle("POST /api/v1/chat/stop-all", s.requireBearer(http.HandlerFunc(s.handleStopGlobalChat)))
	mux.Handle("POST /api/v1/chat/resume-all", s.requireBearer(http.HandlerFunc(s.handleResumeGlobalChat)))
}

func (s *Server) requireChatService(w http.ResponseWriter, mutation bool) appdaemon.ChatService {
	if mutation && s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	c := s.service.Chat()
	if c == nil {
		writeError(w, http.StatusServiceUnavailable, "chat_unavailable", appdaemon.ErrChatUnavailable.Error())
		return nil
	}
	return c
}

func (s *Server) handleOpenGroupChat(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	conv, err := c.OpenGroupChat(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleOpenThreadDM(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	conv, err := c.OpenThreadDM(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"), r.PathValue("botId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleListGlobalHomeChats(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	list, err := c.ListGlobalHomeConversations(r.Context())
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": list})
}

func (s *Server) handleOpenGlobalHomeChat(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	conv, err := c.OpenGlobalHomeChat(r.Context(), r.PathValue("botId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	conv, err := c.GetConversation(r.Context(), r.PathValue("conversationId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleGetConversationModel(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	view, err := c.GetConversationModel(r.Context(), r.PathValue("conversationId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSetConversationModel(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var req appchat.SetConversationModelRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req.ConversationID = r.PathValue("conversationId")
	view, err := c.SetConversationModel(r.Context(), req)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleResetConversationModel(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	view, err := c.ResetConversationModel(r.Context(), r.PathValue("conversationId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleGetConversationContext(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	view, err := c.GetConversationContext(r.Context(), r.PathValue("conversationId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleGetThreadChatSnapshot(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	snap, err := c.GetThreadSnapshot(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"), limit)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleGetThreadChatSettings(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	st, err := c.GetThreadSettings(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateThreadChatSettings(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var req appchat.UpdateThreadSettingsRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req.ProjectID = r.PathValue("projectId")
	req.ThreadID = r.PathValue("threadId")
	st, err := c.UpdateThreadSettings(r.Context(), req)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePauseThreadChat(w http.ResponseWriter, r *http.Request) {
	s.handleThreadPauseOrStop(w, r, false)
}

func (s *Server) handleStopThreadChat(w http.ResponseWriter, r *http.Request) {
	s.handleThreadPauseOrStop(w, r, true)
}

func (s *Server) handleStopConversation(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	canceled, err := c.StopConversation(r.Context(), r.PathValue("conversationId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation_id": r.PathValue("conversationId"),
		"canceled_turns":  canceled,
	})
}

func (s *Server) handleThreadPauseOrStop(w http.ResponseWriter, r *http.Request, cancelActive bool) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		_ = decodeJSONBody(r, &body)
	}
	st, canceled, err := c.PauseThread(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"), body.Reason, cancelActive)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":       st,
		"canceled_turns": canceled,
	})
}

func (s *Server) handleResumeThreadChat(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	st, err := c.ResumeThread(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePauseGlobalChat(w http.ResponseWriter, r *http.Request) {
	s.handleGlobalPauseOrStop(w, r, false)
}

func (s *Server) handleStopGlobalChat(w http.ResponseWriter, r *http.Request) {
	s.handleGlobalPauseOrStop(w, r, true)
}

func (s *Server) handleGlobalPauseOrStop(w http.ResponseWriter, r *http.Request, cancelActive bool) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		_ = decodeJSONBody(r, &body)
	}
	state, canceled := c.PauseGlobal(body.Reason, cancelActive)
	writeJSON(w, http.StatusOK, map[string]any{
		"state":          state,
		"canceled_turns": canceled,
	})
}

func (s *Server) handleResumeGlobalChat(w http.ResponseWriter, _ *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	writeJSON(w, http.StatusOK, c.ResumeGlobal())
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	rawBefore := strings.TrimSpace(r.URL.Query().Get("before_seq"))
	rawTail := strings.TrimSpace(r.URL.Query().Get("tail"))
	if rawBefore != "" || rawTail == "1" || strings.EqualFold(rawTail, "true") {
		var beforeSeq int64
		if rawBefore != "" {
			parsed, err := strconv.ParseInt(rawBefore, 10, 64)
			if err != nil || parsed < 0 {
				writeError(w, http.StatusBadRequest, "invalid_request", "before_seq must be a non-negative integer")
				return
			}
			beforeSeq = parsed
		}
		msgs, hasMore, err := c.ListMessagesPage(r.Context(), r.PathValue("conversationId"), beforeSeq, limit)
		if err != nil {
			writeChatError(w, err)
			return
		}
		var oldestSeq int64
		if len(msgs) > 0 {
			oldestSeq = msgs[0].Sequence
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"messages":   msgs,
			"has_more":   hasMore,
			"oldest_seq": oldestSeq,
		})
		return
	}

	var afterSeq int64
	if raw := strings.TrimSpace(r.URL.Query().Get("after_seq")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "after_seq must be a non-negative integer")
			return
		}
		afterSeq = parsed
	}
	msgs, err := c.ListMessages(r.Context(), r.PathValue("conversationId"), afterSeq, limit)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var body struct {
		AuthorID        string   `json:"author_id"`
		Content         string   `json:"content"`
		ExplicitTargets []string `json:"explicit_targets"`
		AttachmentIDs   []string `json:"attachment_ids"`
		WorkspaceDir    string   `json:"workspace_dir"`
		Async           bool     `json:"async"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := c.SendMessage(r.Context(), appchat.SendMessageRequest{
		ConversationID:  r.PathValue("conversationId"),
		AuthorID:        body.AuthorID,
		Content:         body.Content,
		ExplicitTargets: body.ExplicitTargets,
		AttachmentIDs:   body.AttachmentIDs,
		WorkspaceDir:    body.WorkspaceDir,
		Async:           body.Async,
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	limited := io.LimitReader(r.Body, maxAttachmentUploadBodyBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if len(raw) > maxAttachmentUploadBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "upload exceeds maximum allowed HTTP body size")
		return
	}

	var fileName, mediaType string
	var payload []byte
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "application/json") {
		var body struct {
			FileName   string `json:"file_name"`
			MediaType  string `json:"media_type"`
			DataBase64 string `json:"data_base64"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(body.DataBase64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "data_base64 must be valid base64")
			return
		}
		fileName = body.FileName
		mediaType = body.MediaType
		payload = decoded
	} else {
		fileName = strings.TrimSpace(r.Header.Get("X-File-Name"))
		if fileName == "" {
			fileName = strings.TrimSpace(r.URL.Query().Get("file_name"))
		}
		mediaType = strings.TrimSpace(r.Header.Get("Content-Type"))
		payload = raw
	}

	att, err := c.UploadAttachment(r.Context(), appchat.UploadAttachmentRequest{
		ConversationID: r.PathValue("conversationId"),
		FileName:       fileName,
		MediaType:      mediaType,
		Data:           payload,
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, att)
}

func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	att, data, err := c.ReadAttachment(r.Context(), r.PathValue("attachmentId"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	if att.MediaType != "" {
		w.Header().Set("Content-Type", att.MediaType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleCompactConversation(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, true)
	if c == nil {
		return
	}
	var body struct {
		KeepRecent   int              `json:"keep_recent"`
		BotID        domainbots.BotID `json:"bot_id"`
		TargetBotID  domainbots.BotID `json:"target_bot_id"`
		SummaryBotID domainbots.BotID `json:"summary_bot_id"`
		WorkspaceDir string           `json:"workspace_dir"`
		Announce     *bool            `json:"announce"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	targetBot := body.BotID
	if targetBot == "" {
		targetBot = body.TargetBotID
	}
	announce := true
	if body.Announce != nil {
		announce = *body.Announce
	}
	res, err := c.CompactConversation(r.Context(), appchat.CompactRequest{
		ConversationID: r.PathValue("conversationId"),
		KeepRecent:     body.KeepRecent,
		TargetBotID:    targetBot,
		Explicit:       true,
		SummaryBotID:   body.SummaryBotID,
		WorkspaceDir:   body.WorkspaceDir,
		Announce:       announce,
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSuggestNextPrompt(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	res, err := c.SuggestNextPrompt(r.Context(), appchat.SuggestNextPromptRequest{
		ConversationID: r.PathValue("conversationId"),
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListSlashCommands(w http.ResponseWriter, r *http.Request) {
	c := s.requireChatService(w, false)
	if c == nil {
		return
	}
	q := r.URL.Query()
	items, err := c.ListSlashCommands(r.Context(), appchat.SlashPaletteRequest{
		Mode:      domainchat.ConversationMode(strings.TrimSpace(q.Get("mode"))),
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		RepoRoot:  strings.TrimSpace(q.Get("repo_root")),
		Prefix:    strings.TrimSpace(q.Get("prefix")),
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": items})
}

func writeChatError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainchat.ErrNotFound), errors.Is(err, domainbots.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainchat.ErrPaused):
		writeError(w, http.StatusConflict, "chat_paused", err.Error())
	case errors.Is(err, domainchat.ErrHopLimitReached):
		writeError(w, http.StatusConflict, "hop_limit_reached", err.Error())
	case errors.Is(err, domainchat.ErrConcurrencyLimit):
		writeError(w, http.StatusTooManyRequests, "concurrency_limit", err.Error())
	case errors.Is(err, domainchat.ErrAttachmentTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", err.Error())
	case errors.Is(err, domainchat.ErrUnsupportedImage):
		writeError(w, http.StatusUnprocessableEntity, "unsupported_image", err.Error())
	case errors.Is(err, domainchat.ErrUnsupportedFile):
		writeError(w, http.StatusUnprocessableEntity, "unsupported_file", err.Error())
	case errors.Is(err, domainbots.ErrUnresolvedMapping):
		writeError(w, http.StatusUnprocessableEntity, "unresolved_bot_mapping", err.Error())
	case errors.Is(err, domainchat.ErrIsolationViolation):
		writeError(w, http.StatusForbidden, "isolation_violation", err.Error())
	case errors.Is(err, domainchat.ErrUnknownSlash):
		writeError(w, http.StatusBadRequest, "unknown_slash_command", err.Error())
	case errors.Is(err, domainchat.ErrUnknownTarget):
		writeError(w, http.StatusBadRequest, "unknown_target", err.Error())
	case errors.Is(err, domainchat.ErrInvalidRequest), errors.Is(err, domainbots.ErrInvalidDefinition):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "chat_error", err.Error())
	}
}
