package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appautomations "github.com/MartinAndreev/conduit/internal/app/automations"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/automations"
)

// registerAutomationControllers registers strictly separated CQRS query and
// command controllers for CON-20 event-driven automations & loop guards.
func registerAutomationControllers(s *Server, mux *http.ServeMux) {
	(automationsQueryController{server: s}).register(mux)
	(automationsCommandController{server: s}).register(mux)
}

type automationsQueryController struct{ server *Server }

func (c automationsQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/automations/rules", c.server.requireBearer(http.HandlerFunc(c.listRules)))
	mux.Handle("GET /api/v1/automations/executions", c.server.requireBearer(http.HandlerFunc(c.listExecutions)))
}

func (c automationsQueryController) listRules(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	rules, err := svc.ListRules(r.Context(), projectID)
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	paused, err := svc.GlobalPaused(r.Context())
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	if rules == nil {
		rules = []automations.Rule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rules":         rules,
		"global_paused": paused,
	})
}

func (c automationsQueryController) listExecutions(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	execs, err := svc.ListExecutions(r.Context(), strings.TrimSpace(q.Get("rule_id")), limit)
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	if execs == nil {
		execs = []automations.Execution{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"executions": execs})
}

type automationsCommandController struct{ server *Server }

func (c automationsCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/automations/rules", c.server.requireBearer(http.HandlerFunc(c.createRule)))
	mux.Handle("PATCH /api/v1/automations/rules/{ruleId}", c.server.requireBearer(http.HandlerFunc(c.updateRule)))
	mux.Handle("POST /api/v1/automations/rules/{ruleId}/trust", c.server.requireBearer(http.HandlerFunc(c.trustRule)))
	mux.Handle("DELETE /api/v1/automations/rules/{ruleId}", c.server.requireBearer(http.HandlerFunc(c.deleteRule)))
	mux.Handle("POST /api/v1/automations/events", c.server.requireBearer(http.HandlerFunc(c.dispatchEvent)))
	mux.Handle("POST /api/v1/automations/dry-run", c.server.requireBearer(http.HandlerFunc(c.dryRunEvent)))
	mux.Handle("POST /api/v1/automations/scan", c.server.requireBearer(http.HandlerFunc(c.scanRepo)))
	mux.Handle("POST /api/v1/automations/pause-all", c.server.requireBearer(http.HandlerFunc(c.pauseAll)))
}

type createAutomationRuleCommand struct {
	Name               string                    `json:"name" validate:"required,max=256"`
	Description        string                    `json:"description" validate:"omitempty,max=4096"`
	ProjectID          string                    `json:"project_id" validate:"omitempty,max=256"`
	TriggerKind        string                    `json:"trigger_kind" validate:"required,oneof=on_task_completed on_ci_failed on_pr_comment on_board_column_changed"`
	Filter             automations.TriggerFilter `json:"filter"`
	TargetBotID        string                    `json:"target_bot_id" validate:"omitempty,max=64"`
	ActionKind         string                    `json:"action_kind" validate:"omitempty,oneof=run_bot_turn notify_thread"`
	PromptTemplate     string                    `json:"prompt_template" validate:"omitempty,max=16384"`
	ExecutionMode      string                    `json:"execution_mode" validate:"omitempty,oneof=read_only action_worktree"`
	Enabled            *bool                     `json:"enabled"`
	CooldownSeconds    int                       `json:"cooldown_seconds" validate:"omitempty,min=0"`
	MaxTriggersPerHour int                       `json:"max_triggers_per_hour" validate:"omitempty,min=1,max=120"`
	MaxChainDepth      int                       `json:"max_chain_depth" validate:"omitempty,min=1,max=8"`
}

func (c automationsCommandController) createRule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	var cmd createAutomationRuleCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	created, err := svc.CreateRule(r.Context(), appautomations.CreateRuleRequest{
		Name:               cmd.Name,
		Description:        cmd.Description,
		ProjectID:          cmd.ProjectID,
		TriggerKind:        automations.TriggerKind(cmd.TriggerKind),
		Filter:             cmd.Filter,
		TargetBotID:        cmd.TargetBotID,
		ActionKind:         automations.ActionKind(cmd.ActionKind),
		PromptTemplate:     cmd.PromptTemplate,
		ExecutionMode:      automations.ExecutionMode(cmd.ExecutionMode),
		Enabled:            cmd.Enabled,
		CooldownSeconds:    cmd.CooldownSeconds,
		MaxTriggersPerHour: cmd.MaxTriggersPerHour,
		MaxChainDepth:      cmd.MaxChainDepth,
	})
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type updateAutomationRuleCommand struct {
	Name               *string                    `json:"name" validate:"omitempty,max=256"`
	Description        *string                    `json:"description" validate:"omitempty,max=4096"`
	TriggerKind        *string                    `json:"trigger_kind" validate:"omitempty,oneof=on_task_completed on_ci_failed on_pr_comment on_board_column_changed"`
	Filter             *automations.TriggerFilter `json:"filter"`
	TargetBotID        *string                    `json:"target_bot_id" validate:"omitempty,max=64"`
	ActionKind         *string                    `json:"action_kind" validate:"omitempty,oneof=run_bot_turn notify_thread"`
	PromptTemplate     *string                    `json:"prompt_template" validate:"omitempty,max=16384"`
	ExecutionMode      *string                    `json:"execution_mode" validate:"omitempty,oneof=read_only action_worktree"`
	Enabled            *bool                      `json:"enabled"`
	CooldownSeconds    *int                       `json:"cooldown_seconds" validate:"omitempty,min=0"`
	MaxTriggersPerHour *int                       `json:"max_triggers_per_hour" validate:"omitempty,min=1,max=120"`
	MaxChainDepth      *int                       `json:"max_chain_depth" validate:"omitempty,min=1,max=8"`
}

func (c automationsCommandController) updateRule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	var cmd updateAutomationRuleCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var triggerPtr *automations.TriggerKind
	if cmd.TriggerKind != nil {
		v := automations.TriggerKind(*cmd.TriggerKind)
		triggerPtr = &v
	}
	var actionPtr *automations.ActionKind
	if cmd.ActionKind != nil {
		v := automations.ActionKind(*cmd.ActionKind)
		actionPtr = &v
	}
	var modePtr *automations.ExecutionMode
	if cmd.ExecutionMode != nil {
		v := automations.ExecutionMode(*cmd.ExecutionMode)
		modePtr = &v
	}
	updated, err := svc.UpdateRule(r.Context(), appautomations.UpdateRuleRequest{
		ID:                 ruleID,
		Name:               cmd.Name,
		Description:        cmd.Description,
		TriggerKind:        triggerPtr,
		Filter:             cmd.Filter,
		TargetBotID:        cmd.TargetBotID,
		ActionKind:         actionPtr,
		PromptTemplate:     cmd.PromptTemplate,
		ExecutionMode:      modePtr,
		Enabled:            cmd.Enabled,
		CooldownSeconds:    cmd.CooldownSeconds,
		MaxTriggersPerHour: cmd.MaxTriggersPerHour,
		MaxChainDepth:      cmd.MaxChainDepth,
	})
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

type trustAutomationRuleCommand struct {
	Enable bool `json:"enable"`
}

func (c automationsCommandController) trustRule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	var cmd trustAutomationRuleCommand
	if r.ContentLength > 0 {
		if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	updated, err := svc.TrustRule(r.Context(), ruleID, cmd.Enable)
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (c automationsCommandController) deleteRule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	if err := svc.DeleteRule(r.Context(), ruleID); err != nil {
		writeAutomationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": ruleID})
}

type dispatchAutomationEventCommand struct {
	TriggerKind   string `json:"trigger_kind" validate:"required,oneof=on_task_completed on_ci_failed on_pr_comment on_board_column_changed"`
	ProjectID     string `json:"project_id" validate:"omitempty,max=256"`
	ThreadID      string `json:"thread_id" validate:"omitempty,max=256"`
	SourceBotID   string `json:"source_bot_id" validate:"omitempty,max=64"`
	Branch        string `json:"branch" validate:"omitempty,max=256"`
	PRNumber      int    `json:"pr_number" validate:"omitempty,min=0"`
	CardID        string `json:"card_id" validate:"omitempty,max=256"`
	CardTitle     string `json:"card_title" validate:"omitempty,max=512"`
	FromColumn    string `json:"from_column" validate:"omitempty,max=64"`
	ToColumn      string `json:"to_column" validate:"omitempty,max=64"`
	AssignedBotID string `json:"assigned_bot_id" validate:"omitempty,max=64"`
	CISummary     string `json:"ci_summary" validate:"omitempty,max=4096"`
	CommentAuthor string `json:"comment_author" validate:"omitempty,max=256"`
	CommentBody   string `json:"comment_body" validate:"omitempty,max=4096"`
	Success       bool   `json:"success"`
	EntityKey     string `json:"entity_key" validate:"omitempty,max=512"`
	ChainDepth    int    `json:"chain_depth" validate:"omitempty,min=0"`
	DryRun        bool   `json:"dry_run"`
}

func (cmd dispatchAutomationEventCommand) toDomainEvent() automations.Event {
	return automations.Event{
		TriggerKind:   automations.TriggerKind(cmd.TriggerKind),
		ProjectID:     cmd.ProjectID,
		ThreadID:      cmd.ThreadID,
		SourceBotID:   cmd.SourceBotID,
		Branch:        cmd.Branch,
		PRNumber:      cmd.PRNumber,
		CardID:        cmd.CardID,
		CardTitle:     cmd.CardTitle,
		FromColumn:    cmd.FromColumn,
		ToColumn:      cmd.ToColumn,
		AssignedBotID: cmd.AssignedBotID,
		CISummary:     cmd.CISummary,
		CommentAuthor: cmd.CommentAuthor,
		CommentBody:   cmd.CommentBody,
		Success:       cmd.Success,
		EntityKey:     cmd.EntityKey,
		ChainDepth:    cmd.ChainDepth,
	}
}

func (c automationsCommandController) dispatchEvent(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	var cmd dispatchAutomationEventCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if cmd.DryRun {
		results, err := svc.DryRunEvent(r.Context(), cmd.toDomainEvent())
		if err != nil {
			writeAutomationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "results": results})
		return
	}
	execs, err := svc.DispatchEvent(r.Context(), cmd.toDomainEvent())
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	if execs == nil {
		execs = []automations.Execution{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"executions": execs})
}

func (c automationsCommandController) dryRunEvent(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	var cmd dispatchAutomationEventCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	results, err := svc.DryRunEvent(r.Context(), cmd.toDomainEvent())
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "results": results})
}

type scanRepoAutomationsCommand struct {
	ProjectID string `json:"project_id" validate:"required,max=256"`
}

func (c automationsCommandController) scanRepo(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	var cmd scanRepoAutomationsCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	cat, err := c.server.service.ReadCatalog(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "projects_error", err.Error())
		return
	}
	repoRoot := ""
	for _, entry := range cat.Entries {
		if string(entry.Project.ID) == strings.TrimSpace(cmd.ProjectID) {
			repoRoot = entry.Project.CanonicalPath
			break
		}
	}
	if repoRoot == "" {
		writeError(w, http.StatusNotFound, "project_not_found", "registered project not found")
		return
	}
	rules, err := svc.ScanRepoAutomations(r.Context(), cmd.ProjectID, repoRoot)
	if err != nil {
		writeAutomationError(w, err)
		return
	}
	if rules == nil {
		rules = []automations.Rule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

type pauseAllAutomationsCommand struct {
	Paused bool `json:"paused"`
}

func (c automationsCommandController) pauseAll(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Automations()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "automations_unavailable", appdaemon.ErrAutomationsUnavailable.Error())
		return
	}
	var cmd pauseAllAutomationsCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := svc.SetGlobalPaused(r.Context(), cmd.Paused); err != nil {
		writeAutomationError(w, err)
		return
	}
	if schedSvc := c.server.service.Schedules(); schedSvc != nil {
		schedSvc.SetGlobalPaused(cmd.Paused)
	}
	writeJSON(w, http.StatusOK, map[string]any{"global_paused": cmd.Paused})
}

func writeAutomationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, automations.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, automations.ErrUntrustedRule):
		writeError(w, http.StatusForbidden, "untrusted_rule", err.Error())
	case errors.Is(err, automations.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "automations_error", err.Error())
	}
}
