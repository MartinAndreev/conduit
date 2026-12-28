package httpapi

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	creddomain "github.com/MartinAndreev/conduit/internal/credentials"
	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// pluginConnectionsController manages the named connections of a plugin. Only a
// person changes them, and no answer has a secret.
type pluginConnectionsController struct{ server *Server }

func (c pluginConnectionsController) register(mux *http.ServeMux) {
	const base = "/api/v1/plugins/{pluginId}/connections"
	mux.Handle("GET "+base, c.server.requireBearer(http.HandlerFunc(c.list)))
	mux.Handle("POST "+base, c.server.requireBearer(http.HandlerFunc(c.create)))
	mux.Handle("PUT "+base+"/{connectionId}", c.server.requireBearer(http.HandlerFunc(c.update)))
	mux.Handle("DELETE "+base+"/{connectionId}", c.server.requireBearer(http.HandlerFunc(c.remove)))
	mux.Handle("PUT "+base+"/{connectionId}/access", c.server.requireBearer(http.HandlerFunc(c.setAccess)))
}

func (c pluginConnectionsController) list(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return
	}
	connections, err := svc.Connections(strings.TrimSpace(r.PathValue("pluginId")))
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": connections})
}

// forHuman returns the service for a change, or answers the request itself.
func (c pluginConnectionsController) forHuman(w http.ResponseWriter, r *http.Request) *appplugins.Service {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
		return nil
	}
	if !c.server.isHumanRequest(r) {
		writeError(w, http.StatusForbidden, "human_approval_required", "only a person can change connections")
		return nil
	}
	return svc
}

type connectionCommand struct {
	Name   string         `json:"name" validate:"required,max=160"`
	Fields map[string]any `json:"fields" validate:"max=32"`
	// Secrets has only new values. An empty value removes the secret.
	Secrets map[string]string `json:"secrets" validate:"max=32"`
}

func (c connectionCommand) input() appplugins.ConnectionInput {
	return appplugins.ConnectionInput{Name: strings.TrimSpace(c.Name), Fields: c.Fields, Secrets: c.Secrets}
}

func (c pluginConnectionsController) create(w http.ResponseWriter, r *http.Request) {
	c.put(w, r, func(svc *appplugins.Service, in appplugins.ConnectionInput) (plugins.ConnectionView, error) {
		return svc.CreateConnection(r.Context(), strings.TrimSpace(r.PathValue("pluginId")), in)
	})
}

func (c pluginConnectionsController) update(w http.ResponseWriter, r *http.Request) {
	c.put(w, r, func(svc *appplugins.Service, in appplugins.ConnectionInput) (plugins.ConnectionView, error) {
		return svc.UpdateConnection(r.Context(), strings.TrimSpace(r.PathValue("pluginId")), r.PathValue("connectionId"), in)
	})
}

func (c pluginConnectionsController) put(w http.ResponseWriter, r *http.Request, save func(*appplugins.Service, appplugins.ConnectionInput) (plugins.ConnectionView, error)) {
	svc := c.forHuman(w, r)
	if svc == nil {
		return
	}
	var cmd connectionCommand
	err := decodeAndValidateJSONBody(r, &cmd)
	secrets := slices.Collect(maps.Values(cmd.Secrets))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", credrules.RedactSecrets(err.Error(), secrets...))
		return
	}
	view, err := save(svc, cmd.input())
	if err != nil {
		writeConnectionError(w, err, secrets...)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (c pluginConnectionsController) remove(w http.ResponseWriter, r *http.Request) {
	svc := c.forHuman(w, r)
	if svc == nil {
		return
	}
	if err := svc.DeleteConnection(r.Context(), strings.TrimSpace(r.PathValue("pluginId")), r.PathValue("connectionId")); err != nil {
		writeConnectionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type connectionAccessCommand struct {
	Access string `json:"access" validate:"required,oneof=read write"`
	// Confirmed: the person accepted the warning about what can be lost.
	Confirmed bool `json:"confirmed"`
}

func (c pluginConnectionsController) setAccess(w http.ResponseWriter, r *http.Request) {
	svc := c.forHuman(w, r)
	if svc == nil {
		return
	}
	var cmd connectionAccessCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	view, err := svc.SetConnectionAccess(r.Context(), strings.TrimSpace(r.PathValue("pluginId")), r.PathValue("connectionId"), plugins.AccessMode(cmd.Access), cmd.Confirmed)
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func writeConnectionError(w http.ResponseWriter, err error, secrets ...string) {
	message := credrules.RedactSecrets(err.Error(), secrets...)
	var invalid *appplugins.ConnectionError
	var refused *appplugins.ConnectionAccessError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "connection_"+string(invalid.Decision.Kind), message)
	case errors.As(err, &refused):
		writeError(w, http.StatusForbidden, "connection_access_"+string(refused.Decision.Kind), message)
	case errors.Is(err, appplugins.ErrConnectionNotFound):
		writeError(w, http.StatusNotFound, "connection_not_found", message)
	case errors.Is(err, appplugins.ErrConnectionChanged):
		writeError(w, http.StatusConflict, "connection_changed", message)
	case errors.Is(err, creddomain.ErrUnsupportedPlatform):
		writeError(w, http.StatusServiceUnavailable, "keychain_unavailable", message)
	case errors.Is(err, appplugins.ErrPluginNotFound), errors.Is(err, appplugins.ErrPluginUntrusted):
		writePluginError(w, err)
	default:
		writeError(w, http.StatusBadRequest, "connection_error", message)
	}
}
