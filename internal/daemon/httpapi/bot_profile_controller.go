package httpapi

import (
	"net/http"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

type upsertBotBodyDTO struct {
	NewID             *string                             `json:"new_id" validate:"omitempty,min=1,max=64"`
	Name              *string                             `json:"name" validate:"omitempty,min=1,max=120"`
	Avatar            *string                             `json:"avatar" validate:"omitempty,max=32"`
	AvatarImage       *string                             `json:"avatar_image" validate:"omitempty,max=131072"`
	Description       *string                             `json:"description" validate:"omitempty,max=500"`
	Role              *domainmcp.Role                     `json:"role" validate:"omitempty,max=64"`
	RecommendedTier   *domainbots.ModelTier               `json:"recommended_tier" validate:"omitempty,oneof=fast balanced reasoning"`
	ProjectScope      *string                             `json:"project_scope" validate:"omitempty,max=256"`
	ExcludedProjects  *[]string                           `json:"excluded_projects" validate:"omitempty,max=128,dive,max=256"`
	AccessPolicy      *string                             `json:"access_policy" validate:"omitempty,oneof=only_you all_threads mentioned_only"`
	WorkspaceWritable  *bool                               `json:"workspace_writable"`
	Enabled            *bool                               `json:"enabled"`
	DeniedCapabilities *[]domainmcp.Capability             `json:"denied_capabilities" validate:"omitempty,max=64,dive,max=64"`
	Skills             *[]domainbots.SkillID               `json:"skills"`
	Groups            *[]domainbots.GroupID               `json:"groups"`
	Schedule          *domainbots.BotScheduleSettings     `json:"schedule"`
	Notifications     *domainbots.BotNotificationSettings `json:"notifications"`
	Soul              *string                             `json:"soul" validate:"omitempty,max=65536"`
	HarnessID           *configuration.HarnessID            `json:"harness_id" validate:"omitempty,max=64"`
	ProviderID          *string                             `json:"provider_id" validate:"omitempty,max=128"`
	ModelID             *string                             `json:"model_id" validate:"omitempty,max=128"`
	Variant             *string                             `json:"variant" validate:"omitempty,oneof=none minimal low medium high xhigh max ultra persistent"`
	SpeedMode           *string                             `json:"speed_mode" validate:"omitempty,oneof=standard fast ultrafast priority flex"`
	ContextWindowTokens *int64                              `json:"context_window_tokens" validate:"omitempty,gte=0,lte=2000000"`
}

type setBotEnabledBodyDTO struct {
	Enabled *bool `json:"enabled" validate:"required"`
}

// botProfileCommandController owns state-mutating bot profile CRUD and enable
// toggle commands with validator/v10 DTO validation.
type botProfileCommandController struct {
	server *Server
}

func (c botProfileCommandController) register(mux *http.ServeMux) {
	s := c.server
	mux.Handle("PUT /api/v1/bots/{botId}", s.requireBearer(http.HandlerFunc(c.upsertBot)))
	mux.Handle("PATCH /api/v1/bots/{botId}/enabled", s.requireBearer(http.HandlerFunc(c.setEnabled)))
	mux.Handle("DELETE /api/v1/bots/{botId}", s.requireBearer(http.HandlerFunc(c.deleteBot)))
}

func (c botProfileCommandController) upsertBot(w http.ResponseWriter, r *http.Request) {
	b := c.server.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body upsertBotBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req := appbots.UpsertUserBotRequest{
		BotID:             r.PathValue("botId"),
		NewID:             body.NewID,
		Name:              body.Name,
		Avatar:            body.Avatar,
		AvatarImage:       body.AvatarImage,
		Description:       body.Description,
		Role:              body.Role,
		RecommendedTier:   body.RecommendedTier,
		ProjectScope:      body.ProjectScope,
		AccessPolicy:      body.AccessPolicy,
		WorkspaceWritable: body.WorkspaceWritable,
		Enabled:           body.Enabled,
		Schedule:          body.Schedule,
		Notifications:     body.Notifications,
		Soul:              body.Soul,
		HarnessID:           body.HarnessID,
		ProviderID:          body.ProviderID,
		ModelID:             body.ModelID,
		Variant:             body.Variant,
		SpeedMode:           body.SpeedMode,
		ContextWindowTokens: body.ContextWindowTokens,
		Project:             projectRefFromQuery(r),
	}
	if body.Skills != nil {
		req.HasSkills = true
		req.Skills = *body.Skills
	}
	if body.Groups != nil {
		req.HasGroups = true
		req.Groups = *body.Groups
	}
	if body.ExcludedProjects != nil {
		req.HasExcludedProjects = true
		req.ExcludedProjects = *body.ExcludedProjects
	}
	if body.DeniedCapabilities != nil {
		req.HasDeniedCapabilities = true
		req.DeniedCapabilities = *body.DeniedCapabilities
	}
	eff, err := b.UpsertUserBot(r.Context(), req)
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eff)
}

func (c botProfileCommandController) setEnabled(w http.ResponseWriter, r *http.Request) {
	b := c.server.requireBotsService(w, true)
	if b == nil {
		return
	}
	var body setBotEnabledBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	eff, err := b.SetBotEnabled(r.Context(), r.PathValue("botId"), *body.Enabled, projectRefFromQuery(r))
	if err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eff)
}

func (c botProfileCommandController) deleteBot(w http.ResponseWriter, r *http.Request) {
	b := c.server.requireBotsService(w, true)
	if b == nil {
		return
	}
	if err := b.DeleteUserBot(r.Context(), r.PathValue("botId")); err != nil {
		writeBotsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
