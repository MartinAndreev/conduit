package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// pluginsInstallController installs, updates and removes plugins, and links the
// folder of an author.
type pluginsInstallController struct{ server *Server }

func (c pluginsInstallController) register(mux *http.ServeMux) {
	handle := func(pattern string, handler func(*appplugins.Service, http.ResponseWriter, *http.Request)) {
		mux.Handle(pattern, c.server.requireBearer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			svc := c.server.service.Plugins()
			if svc == nil {
				writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
				return
			}
			handler(svc, w, r)
		})))
	}
	handle("POST /api/v1/plugins/install/preview", c.stage)
	handle("POST /api/v1/plugins/install", c.install)
	handle("POST /api/v1/plugins/install/cancel", c.dropStaged)
	handle("POST /api/v1/plugins/updates/check", c.checkUpdates)
	handle("POST /api/v1/plugins/development", c.link)
	handle("POST /api/v1/plugins/{pluginId}/update", c.update)
	handle("POST /api/v1/plugins/{pluginId}/update/approve", c.approveUpdate)
	handle("DELETE /api/v1/plugins/{pluginId}/update", c.dropUpdate)
	handle("GET /api/v1/plugins/{pluginId}/logs", c.logs)
	handle("DELETE /api/v1/plugins/{pluginId}", c.remove)
}

type stagePluginCommand struct {
	Address string `json:"address" validate:"required,max=1024"`
	Version string `json:"version" validate:"max=256"`
}

func (c pluginsInstallController) stage(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var cmd stagePluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	staged, err := svc.StageInstall(r.Context(), cmd.Address, strings.TrimSpace(cmd.Version))
	writePluginResult(w, staged, err)
}

// installPluginCommand names the files that the user saw. Approve also lets the
// plugin run.
type installPluginCommand struct {
	InstallID   string `json:"install_id" validate:"required,max=128"`
	ContentHash string `json:"content_hash" validate:"required,max=128"`
	Approve     bool   `json:"approve"`
}

func (c pluginsInstallController) install(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var cmd installPluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if cmd.Approve && !c.requireHuman(w, r) {
		return
	}
	snap, err := svc.InstallStaged(r.Context(), cmd.InstallID, cmd.ContentHash, cmd.Approve)
	writePluginResult(w, snap, err)
}

func (c pluginsInstallController) requireHuman(w http.ResponseWriter, r *http.Request) bool {
	if c.server.isHumanRequest(r) {
		return true
	}
	writeError(w, http.StatusForbidden, "human_approval_required", "only a person can approve a plugin")
	return false
}

type cancelInstallCommand struct {
	InstallID string `json:"install_id" validate:"required,max=128"`
}

func (c pluginsInstallController) dropStaged(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var cmd cancelInstallCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	svc.DropStaged(cmd.InstallID)
	w.WriteHeader(http.StatusNoContent)
}

func (c pluginsInstallController) checkUpdates(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	checks := svc.CheckUpdates(r.Context())
	for i := range checks {
		checks[i].Detail = credrules.RedactSecrets(checks[i].Detail)
	}
	writeJSON(w, http.StatusOK, map[string]any{"updates": checks})
}

type updatePluginCommand struct {
	Version string `json:"version" validate:"max=256"`
}

func (c pluginsInstallController) update(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var cmd updatePluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	result, err := svc.Update(r.Context(), r.PathValue("pluginId"), strings.TrimSpace(cmd.Version))
	writePluginResult(w, result, err)
}

func (c pluginsInstallController) approveUpdate(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	if !c.requireHuman(w, r) {
		return
	}
	var cmd trustPluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	snap, err := svc.ApproveUpdate(r.Context(), r.PathValue("pluginId"), cmd.ContentHash)
	writePluginResult(w, snap, err)
}

func (c pluginsInstallController) dropUpdate(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	snap, err := svc.DropUpdate(r.PathValue("pluginId"))
	writePluginResult(w, snap, err)
}

type linkPluginCommand struct {
	Path string `json:"path" validate:"required,max=4096"`
}

func (c pluginsInstallController) link(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var cmd linkPluginCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	snap, err := svc.LinkDevelopment(r.Context(), cmd.Path)
	writePluginResult(w, snap, err)
}

func (c pluginsInstallController) logs(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	logs, err := svc.Logs(r.PathValue("pluginId"))
	writePluginResult(w, logs, err)
}

func (c pluginsInstallController) remove(svc *appplugins.Service, w http.ResponseWriter, r *http.Request) {
	var deleteData bool
	if raw := r.URL.Query().Get("delete_data"); raw != "" {
		var err error
		if deleteData, err = strconv.ParseBool(raw); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "delete_data must be true or false")
			return
		}
	}
	how := appplugins.Removal{DeleteData: deleteData, ByHuman: c.server.isHumanRequest(r)}
	if err := svc.Remove(r.Context(), r.PathValue("pluginId"), how); err != nil {
		writePluginError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writePluginResult(w http.ResponseWriter, result any, err error) {
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// writeInstallError sends the code of a failed install, so the interface can
// word it. It reports whether err was one.
func writeInstallError(w http.ResponseWriter, err error) bool {
	var failed *plugins.InstallError
	if !errors.As(err, &failed) {
		return false
	}
	status := http.StatusUnprocessableEntity
	switch failed.Code {
	case plugins.InstallNotSaved:
		status = http.StatusInternalServerError
	case plugins.InstallAlreadyInstalled, plugins.InstallChangedMeanwhile, plugins.InstallLocallyChanged:
		status = http.StatusConflict
	case plugins.InstallExpired, plugins.InstallNoWaitingUpdate:
		status = http.StatusNotFound
	}
	writeError(w, status, string(failed.Code), credrules.RedactSecrets(err.Error()))
	return true
}
