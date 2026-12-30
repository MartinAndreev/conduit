package httpapi

import (
	"errors"
	"net/http"
	"strings"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	creddomain "github.com/MartinAndreev/conduit/internal/credentials"
	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
)

// registerPluginControllers registers strictly separated CQRS query and command
// controllers for the Plugin Platform and OS Keychain Credential Store.
func registerPluginControllers(s *Server, mux *http.ServeMux) {
	(pluginsQueryController{server: s}).register(mux)
	(pluginsCommandController{server: s}).register(mux)
	(pluginsInstallController{server: s}).register(mux)
	(pluginConnectionsController{server: s}).register(mux)
	(credentialsQueryController{server: s}).register(mux)
	(credentialsCommandController{server: s}).register(mux)
}

type pluginsQueryController struct{ server *Server }

func (c pluginsQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/plugins", c.server.requireBearer(http.HandlerFunc(c.list)))
	mux.Handle("GET /api/v1/plugins/{pluginId}", c.server.requireBearer(http.HandlerFunc(c.get)))
	mux.Handle("GET /api/v1/plugins/{pluginId}/languages/{languageId}/grammar", c.server.requireBearer(http.HandlerFunc(c.grammar)))
}

func (c pluginsQueryController) grammar(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	grammar, err := svc.Grammar(r.PathValue("pluginId"), r.PathValue("languageId"))
	switch {
	case errors.Is(err, appplugins.ErrLanguageNotFound):
		writeError(w, http.StatusNotFound, "language_not_found", err.Error())
	case errors.Is(err, appplugins.ErrPluginInactive):
		writeError(w, http.StatusForbidden, "plugin_inactive", err.Error())
	case errors.Is(err, appplugins.ErrGrammarTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "grammar_too_large", err.Error())
	case err != nil:
		writePluginError(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"grammar": grammar})
	}
}

func (c pluginsQueryController) list(w http.ResponseWriter, _ *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugins":  svc.List(),
		"warnings": svc.Warnings(),
	})
}

func (c pluginsQueryController) get(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("pluginId"))
	snap, err := svc.Get(pluginID)
	if err != nil {
		if errors.Is(err, appplugins.ErrPluginNotFound) {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type pluginsCommandController struct{ server *Server }

func (c pluginsCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/plugins/reload", c.server.requireBearer(http.HandlerFunc(c.reload)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/trust", c.server.requireBearer(http.HandlerFunc(c.trust)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/revoke", c.server.requireBearer(http.HandlerFunc(c.revoke)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/enable", c.server.requireBearer(http.HandlerFunc(c.enable)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/disable", c.server.requireBearer(http.HandlerFunc(c.disable)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/start", c.server.requireBearer(http.HandlerFunc(c.start)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/stop", c.server.requireBearer(http.HandlerFunc(c.stop)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/restart", c.server.requireBearer(http.HandlerFunc(c.restart)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/agents", c.server.requireBearer(http.HandlerFunc(c.agentStarts)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/health", c.server.requireBearer(http.HandlerFunc(c.health)))
}

type agentStartsCommand struct {
	Allowed *bool `json:"allowed" validate:"required"`
}

// agentStarts lets a plugin start agents or stops it. Anyone may stop it, but
// only a person may let it go on.
func (c pluginsCommandController) agentStarts(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	var cmd agentStartsCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if *cmd.Allowed && !c.server.isHumanRequest(r) {
		writeError(w, http.StatusForbidden, "human_approval_required", "only a person can let a plugin start agents")
		return
	}
	snap, err := svc.SetAgentStarts(r.PathValue("pluginId"), *cmd.Allowed)
	writePluginResult(w, snap, err)
}

type reloadPluginsCommand struct {
	WorkspaceRoot string `json:"workspace_root" validate:"omitempty,max=1024"`
}

func (c pluginsCommandController) reload(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	var cmd reloadPluginsCommand
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	res, err := svc.Reload(r.Context(), strings.TrimSpace(cmd.WorkspaceRoot))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reload_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// trustPluginCommand names the files that the user saw in the summary.
type trustPluginCommand struct {
	ContentHash string `json:"content_hash" validate:"required,max=128"`
}

func (c pluginsCommandController) trust(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	if !c.server.isHumanRequest(r) {
		writeError(w, http.StatusForbidden, "human_approval_required", "only a person can approve a plugin")
		return
	}
	var cmd trustPluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	snap, err := svc.Approve(r.Context(), strings.TrimSpace(r.PathValue("pluginId")), cmd.ContentHash)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) revoke(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	snap, err := svc.Revoke(r.Context(), strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) enable(w http.ResponseWriter, r *http.Request) {
	c.setEnabled(w, r, true)
}

func (c pluginsCommandController) disable(w http.ResponseWriter, r *http.Request) {
	c.setEnabled(w, r, false)
}

func (c pluginsCommandController) setEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("pluginId"))
	snap, err := svc.SetEnabled(r.Context(), pluginID, enabled)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) start(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	snap, err := svc.Start(r.Context(), strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) stop(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	snap, err := svc.Stop(r.Context(), strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) restart(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	snap, err := svc.Restart(r.Context(), strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c pluginsCommandController) health(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	snap, err := svc.HealthCheck(r.Context(), strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func writePluginError(w http.ResponseWriter, err error) {
	if errors.Is(err, appplugins.ErrPluginNotFound) {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	if errors.Is(err, appplugins.ErrPluginUntrusted) {
		writeError(w, http.StatusForbidden, "plugin_untrusted", err.Error())
		return
	}
	if errors.Is(err, appplugins.ErrRemovalNeedsHuman) {
		writeError(w, http.StatusForbidden, "human_approval_required", err.Error())
		return
	}
	if errors.Is(err, appplugins.ErrPluginChanged) {
		writeError(w, http.StatusConflict, "plugin_changed", err.Error())
		return
	}
	if writeInstallError(w, err) {
		return
	}
	writeError(w, http.StatusBadRequest, "plugin_error", credrules.RedactSecrets(err.Error()))
}

type credentialsQueryController struct{ server *Server }

func (c credentialsQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/credentials", c.server.requireBearer(http.HandlerFunc(c.list)))
	mux.Handle("GET /api/v1/credentials/oauth/{flowId}", c.server.requireBearer(http.HandlerFunc(c.oauthStatus)))
}

func (c credentialsQueryController) oauthStatus(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	flowID := strings.TrimSpace(r.PathValue("flowId"))
	view, err := svc.GetOAuthStatus(flowID)
	if err != nil {
		if errors.Is(err, appcredentials.ErrOAuthFlowNotFound) {
			writeError(w, http.StatusNotFound, "oauth_flow_not_found", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "oauth_status_error", credrules.RedactSecrets(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (c credentialsQueryController) list(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	items, err := svc.ListStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "credentials_error", credrules.RedactSecrets(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backend":     svc.BackendName(),
		"credentials": items,
	})
}

type credentialsCommandController struct{ server *Server }

func (c credentialsCommandController) register(mux *http.ServeMux) {
	mux.Handle("PUT /api/v1/credentials/{provider}", c.server.requireBearer(http.HandlerFunc(c.save)))
	mux.Handle("DELETE /api/v1/credentials/{provider}", c.server.requireBearer(http.HandlerFunc(c.remove)))
	mux.Handle("POST /api/v1/credentials/{provider}/oauth/start", c.server.requireBearer(http.HandlerFunc(c.startOAuth)))
	mux.Handle("POST /api/v1/credentials/oauth/{flowId}/cancel", c.server.requireBearer(http.HandlerFunc(c.cancelOAuth)))
}

type startOAuthCommand struct {
	ResourceURL string `json:"resource_url" validate:"omitempty,max=512"`
	ClientID    string `json:"client_id" validate:"omitempty,max=256"`
	Scope       string `json:"scope" validate:"omitempty,max=512"`
	OpenBrowser *bool  `json:"open_browser"`
}

func (c credentialsCommandController) startOAuth(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	provider := strings.TrimSpace(r.PathValue("provider"))
	var cmd startOAuthCommand
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", credrules.RedactSecrets(err.Error()))
			return
		}
	}
	view, err := svc.StartOAuth(r.Context(), appcredentials.StartOAuthRequest{
		Provider:    provider,
		ResourceURL: cmd.ResourceURL,
		ClientID:    cmd.ClientID,
		Scope:       cmd.Scope,
		OpenBrowser: cmd.OpenBrowser,
	})
	if err != nil {
		if errors.Is(err, appcredentials.ErrOAuthUnavailable) || errors.Is(err, creddomain.ErrUnsupportedPlatform) {
			writeError(w, http.StatusServiceUnavailable, "oauth_unavailable", credrules.RedactSecrets(err.Error()))
			return
		}
		writeError(w, http.StatusBadRequest, "oauth_start_failed", credrules.RedactSecrets(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (c credentialsCommandController) cancelOAuth(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	flowID := strings.TrimSpace(r.PathValue("flowId"))
	view, err := svc.CancelOAuth(flowID)
	if err != nil {
		if errors.Is(err, appcredentials.ErrOAuthFlowNotFound) {
			writeError(w, http.StatusNotFound, "oauth_flow_not_found", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "oauth_cancel_failed", credrules.RedactSecrets(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type saveCredentialCommand struct {
	Account string `json:"account" validate:"omitempty,max=160"`
	Secret  string `json:"secret" validate:"required,min=6,max=8192"`
}

func (c credentialsCommandController) save(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	provider := strings.TrimSpace(r.PathValue("provider"))
	var cmd saveCredentialCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", credrules.RedactSecrets(err.Error(), cmd.Secret))
		return
	}
	desc, err := svc.SaveToken(r.Context(), provider, cmd.Account, cmd.Secret)
	if err != nil {
		if errors.Is(err, creddomain.ErrUnsupportedPlatform) {
			writeError(w, http.StatusServiceUnavailable, "keychain_unavailable", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "credential_save_failed", credrules.RedactSecrets(err.Error(), cmd.Secret))
		return
	}
	writeJSON(w, http.StatusOK, desc)
}

func (c credentialsCommandController) remove(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Credentials()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "credentials_unavailable", appdaemon.ErrCredentialsUnavailable.Error())
		return
	}
	provider := strings.TrimSpace(r.PathValue("provider"))
	desc, err := svc.DeleteToken(r.Context(), provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "credential_delete_failed", credrules.RedactSecrets(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, desc)
}
