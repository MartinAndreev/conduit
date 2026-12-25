package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
)

func (s *Server) registerBotRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/bots", s.requireBearer(http.HandlerFunc(s.handleListBots)))
	mux.Handle("GET /api/v1/bots/mappings", s.requireBearer(http.HandlerFunc(s.handleGetBotMappings)))
	mux.Handle("PUT /api/v1/bots/mappings", s.requireBearer(http.HandlerFunc(s.handleSetBotMappings)))
	mux.Handle("GET /api/v1/bots/{botId}", s.requireBearer(http.HandlerFunc(s.handleGetBot)))
	(botProfileCommandController{server: s}).register(mux)
	mux.Handle("PUT /api/v1/bots/{botId}/soul", s.requireBearer(http.HandlerFunc(s.handleUpdateBotSoul)))
	mux.Handle("GET /api/v1/bots/{botId}/memory", s.requireBearer(http.HandlerFunc(s.handleReadBotMemory)))
	mux.Handle("PUT /api/v1/bots/{botId}/memory", s.requireBearer(http.HandlerFunc(s.handleUpdateBotMemory)))
	mux.Handle("GET /api/v1/bots/{botId}/memory/history", s.requireBearer(http.HandlerFunc(s.handleListBotMemoryHistory)))
	mux.Handle("POST /api/v1/bots/{botId}/memory/rollback", s.requireBearer(http.HandlerFunc(s.handleRollbackBotMemory)))
	mux.Handle("GET /api/v1/skills", s.requireBearer(http.HandlerFunc(s.handleListSkills)))
	mux.Handle("PUT /api/v1/skills/{skillId}", s.requireBearer(http.HandlerFunc(s.handleUpsertSkill)))
	mux.Handle("GET /api/v1/groups", s.requireBearer(http.HandlerFunc(s.handleListGroups)))
	mux.Handle("GET /api/v1/projects/{projectId}/repo-trust", s.requireBearer(http.HandlerFunc(s.handleInspectRepoTrust)))
	mux.Handle("POST /api/v1/projects/{projectId}/repo-trust/approve", s.requireBearer(http.HandlerFunc(s.handleApproveRepoTrust)))
	mux.Handle("POST /api/v1/projects/{projectId}/repo-trust/revoke", s.requireBearer(http.HandlerFunc(s.handleRevokeRepoTrust)))
}

func (s *Server) requireBotsService(w http.ResponseWriter, mutation bool) appdaemon.BotsService {
	if mutation && s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	b := s.service.Bots()
	if b == nil {
		writeError(w, http.StatusServiceUnavailable, "bots_unavailable", appdaemon.ErrBotsUnavailable.Error())
		return nil
	}
	return b
}

func projectRefFromQuery(r *http.Request) appbots.ProjectRef {
	return appbots.ProjectRef{
		ProjectID: strings.TrimSpace(r.URL.Query().Get("project_id")),
		RepoRoot:  strings.TrimSpace(r.URL.Query().Get("repo_root")),
	}
}

func (s *Server) handleListBots(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	list, err := b.ListBots(r.Context(), projectRefFromQuery(r))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": list})
}

func (s *Server) handleGetBot(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	bot, err := b.GetBot(r.Context(), r.PathValue("botId"), projectRefFromQuery(r))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bot)
}

func (s *Server) handleUpdateBotSoul(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := b.UpdateBotSoul(r.Context(), appbots.UpdateBotSoulRequest{
		BotID:   r.PathValue("botId"),
		Content: body.Content,
	})
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReadBotMemory(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	scope := domainbots.MemoryScope(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = domainbots.MemoryScopeGlobal
	}
	doc, err := b.ReadBotMemory(r.Context(), r.PathValue("botId"), scope, r.URL.Query().Get("project_id"))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleUpdateBotMemory(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body struct {
		Scope           domainbots.MemoryScope `json:"scope"`
		ProjectID       string                 `json:"project_id"`
		Content         string                 `json:"content"`
		Summary         string                 `json:"summary"`
		ExpectedVersion *int64                 `json:"expected_version"`
		ExpectedHash    *string                `json:"expected_hash"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req := appbots.UpdateBotMemoryRequest{
		Actor:       domainbots.MemoryActorHuman,
		TargetBotID: r.PathValue("botId"),
		Scope:       body.Scope,
		ProjectID:   body.ProjectID,
		Content:     body.Content,
		Summary:     body.Summary,
	}
	if body.ExpectedVersion != nil {
		req.HasExpectedVersion = true
		req.ExpectedVersion = *body.ExpectedVersion
	}
	if body.ExpectedHash != nil {
		req.HasExpectedHash = true
		req.ExpectedHash = *body.ExpectedHash
	}
	res, err := b.UpdateBotMemory(r.Context(), req)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListBotMemoryHistory(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	scope := domainbots.MemoryScope(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = domainbots.MemoryScopeGlobal
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be a positive integer")
			return
		}
		limit = parsed
	}
	revs, err := b.ListBotMemoryHistory(r.Context(), r.PathValue("botId"), scope, r.URL.Query().Get("project_id"), limit)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (s *Server) handleRollbackBotMemory(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body struct {
		Scope         domainbots.MemoryScope `json:"scope"`
		ProjectID     string                 `json:"project_id"`
		TargetVersion int64                  `json:"target_version"`
		Summary       string                 `json:"summary"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := b.RollbackBotMemory(r.Context(), appbots.RollbackBotMemoryRequest{
		BotID:         r.PathValue("botId"),
		Scope:         body.Scope,
		ProjectID:     body.ProjectID,
		TargetVersion: body.TargetVersion,
		Summary:       body.Summary,
	})
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	botID := strings.TrimSpace(r.URL.Query().Get("bot_id"))
	list, err := b.ListSkillsForBot(r.Context(), botID, projectRefFromQuery(r))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": list})
}

func (s *Server) handleUpsertSkill(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var sk domainbots.Skill
	if err := decodeJSONBody(r, &sk); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sk.ID = domainbots.SkillID(r.PathValue("skillId"))
	saved, path, err := b.UpsertUserSkill(r.Context(), appbots.UpsertUserSkillRequest{Skill: sk})
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skill": saved, "file_path": path})
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	list, err := b.ListGroups(r.Context(), projectRefFromQuery(r))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": list})
}

func (s *Server) handleGetBotMappings(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	cfg, err := b.GetLocalMappings(r.Context())
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSetBotMappings(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var cfg domainbots.LocalMappingConfig
	if err := decodeJSONBody(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	saved, err := b.SetLocalMappings(r.Context(), cfg)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleInspectRepoTrust(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, false)
	if b == nil {
		return
	}
	ref := appbots.ProjectRef{
		ProjectID: r.PathValue("projectId"),
		RepoRoot:  strings.TrimSpace(r.URL.Query().Get("repo_root")),
	}
	insp, err := b.InspectRepoTrust(r.Context(), ref)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, insp)
}

func (s *Server) handleApproveRepoTrust(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body struct {
		RepoRoot          string `json:"repo_root"`
		ManifestHash      string `json:"manifest_hash"`
		AllowWrite        bool   `json:"allow_write"`
		AllowShell        bool   `json:"allow_shell"`
		AllowAutoTriggers bool   `json:"allow_auto_triggers"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	insp, err := b.ApproveRepoTrust(r.Context(), appbots.ApproveRepoTrustRequest{
		Project: appbots.ProjectRef{
			ProjectID: r.PathValue("projectId"),
			RepoRoot:  strings.TrimSpace(body.RepoRoot),
		},
		ManifestHash:      body.ManifestHash,
		AllowWrite:        body.AllowWrite,
		AllowShell:        body.AllowShell,
		AllowAutoTriggers: body.AllowAutoTriggers,
	})
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, insp)
}

func (s *Server) handleRevokeRepoTrust(w http.ResponseWriter, r *http.Request) {
	b := s.requireBotsService(w, true)
	if b == nil {
		return
	}
	ref := appbots.ProjectRef{
		ProjectID: r.PathValue("projectId"),
		RepoRoot:  strings.TrimSpace(r.URL.Query().Get("repo_root")),
	}
	insp, err := b.RevokeRepoTrust(r.Context(), ref)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, insp)
}

func writeBotsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainbots.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainbots.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, domainbots.ErrUntrustedRepo):
		writeError(w, http.StatusForbidden, "untrusted_repo", err.Error())
	case errors.Is(err, domainbots.ErrAccessDenied):
		writeError(w, http.StatusForbidden, "access_denied", err.Error())
	case errors.Is(err, domainbots.ErrSizeExceeded):
		writeError(w, http.StatusRequestEntityTooLarge, "size_exceeded", err.Error())
	case errors.Is(err, domainbots.ErrSymlinkEscape):
		writeError(w, http.StatusBadRequest, "symlink_escape", err.Error())
	case errors.Is(err, domainbots.ErrInvalidDefinition):
		writeError(w, http.StatusBadRequest, "invalid_definition", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "bots_error", err.Error())
	}
}
