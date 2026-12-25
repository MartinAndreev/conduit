package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	"github.com/MartinAndreev/conduit/internal/remote"
)

// registerRemoteControllers registers strictly separated CQRS query and command
// controllers for CON-22 optional Tailscale remote access and Stage-2 machine
// discovery.
func registerRemoteControllers(s *Server, mux *http.ServeMux) {
	(remoteQueryController{server: s}).register(mux)
	(remoteCommandController{server: s}).register(mux)
}

type remoteQueryController struct{ server *Server }

func (c remoteQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/remote/status", c.server.requireBearer(http.HandlerFunc(c.getStatus)))
	mux.Handle("GET /api/v1/machines", c.server.requireBearer(http.HandlerFunc(c.listMachines)))
}

func (c remoteQueryController) getStatus(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "remote_unavailable", appdaemon.ErrRemoteUnavailable.Error())
		return
	}
	writeJSON(w, http.StatusOK, svc.Status(r.Context()))
}

func (c remoteQueryController) listMachines(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"machines": []remote.MachineDescriptor{
				{
					MachineID:  "local",
					InstanceID: string(c.server.service.RuntimeInfo().InstanceID),
					Name:       "local",
					Online:     true,
					Self:       true,
				},
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"machines": svc.ListMachines(r.Context())})
}

type remoteCommandController struct{ server *Server }

func (c remoteCommandController) register(mux *http.ServeMux) {
	mux.Handle("PUT /api/v1/remote/config", c.server.requireBearer(http.HandlerFunc(c.updateConfig)))
	mux.Handle("POST /api/v1/remote/tokens", c.server.requireBearer(http.HandlerFunc(c.issueToken)))
	mux.Handle("DELETE /api/v1/remote/sessions/{sessionId}", c.server.requireBearer(http.HandlerFunc(c.revokeSession)))
	mux.Handle("POST /api/v1/remote/sessions/revoke-all", c.server.requireBearer(http.HandlerFunc(c.revokeAll)))
}

type updateRemoteConfigCommand struct {
	Enabled               *bool    `json:"enabled"`
	Transport             *string  `json:"transport" validate:"omitempty,oneof=tailscale0 tsnet lan cloudflare loopback_test"`
	Port                  *int     `json:"port" validate:"omitempty,min=0,max=65535"`
	Hostname              *string  `json:"hostname" validate:"omitempty,max=128"`
	EnableHTTPS           *bool    `json:"enable_https"`
	RequireDeviceToken    *bool    `json:"require_device_token"`
	AllowedTailscaleUsers []string `json:"allowed_tailscale_users"`
	LANBindIP             *string  `json:"lan_bind_ip" validate:"omitempty,max=64"`
	CloudflareMode        *string  `json:"cloudflare_mode" validate:"omitempty,oneof=quick named"`
	CloudflareHostname    *string  `json:"cloudflare_hostname" validate:"omitempty,max=255"`
	CloudflareTunnelToken *string  `json:"cloudflare_tunnel_token" validate:"omitempty,max=4096"`
}

func (c remoteCommandController) updateConfig(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "remote_unavailable", appdaemon.ErrRemoteUnavailable.Error())
		return
	}
	var cmd updateRemoteConfigCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var modePtr *remote.TransportMode
	if cmd.Transport != nil {
		m := remote.TransportMode(*cmd.Transport)
		modePtr = &m
	}
	st, err := svc.UpdateConfig(r.Context(), appremote.UpdateConfigRequest{
		Enabled:               cmd.Enabled,
		Transport:             modePtr,
		Port:                  cmd.Port,
		Hostname:              cmd.Hostname,
		EnableHTTPS:           cmd.EnableHTTPS,
		RequireDeviceToken:    cmd.RequireDeviceToken,
		AllowedTailscaleUsers: cmd.AllowedTailscaleUsers,
		HasAllowedUsers:       cmd.AllowedTailscaleUsers != nil,
		LANBindIP:             cmd.LANBindIP,
		CloudflareMode:        cmd.CloudflareMode,
		CloudflareHostname:    cmd.CloudflareHostname,
		CloudflareTunnelToken: cmd.CloudflareTunnelToken,
	})
	if err != nil {
		writeRemoteAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type issueRemoteTokenCommand struct {
	Label string `json:"label" validate:"omitempty,max=128"`
}

func (c remoteCommandController) issueToken(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "remote_unavailable", appdaemon.ErrRemoteUnavailable.Error())
		return
	}
	var cmd issueRemoteTokenCommand
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &cmd); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	issued, err := svc.IssueDeviceToken(r.Context(), cmd.Label)
	if err != nil {
		writeRemoteAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, issued)
}

func (c remoteCommandController) revokeSession(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "remote_unavailable", appdaemon.ErrRemoteUnavailable.Error())
		return
	}
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if err := svc.RevokeSession(r.Context(), sessionID); err != nil {
		writeRemoteAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": sessionID})
}

func (c remoteCommandController) revokeAll(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Remote()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "remote_unavailable", appdaemon.ErrRemoteUnavailable.Error())
		return
	}
	if err := svc.RevokeAllSessions(r.Context()); err != nil {
		writeRemoteAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked_all": true})
}

func writeRemoteAPIError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, remote.ErrSessionUnknown):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, remote.ErrTailscaleDown):
		writeError(w, http.StatusPreconditionFailed, "tailscale_unavailable", err.Error())
	case errors.Is(err, remote.ErrProviderUnavailable):
		writeError(w, http.StatusPreconditionFailed, "provider_unavailable", err.Error())
	case errors.Is(err, remote.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "remote_error", err.Error())
	}
}
