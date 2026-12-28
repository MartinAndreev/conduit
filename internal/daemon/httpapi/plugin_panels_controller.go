package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

func registerPanelControllers(s *Server, mux *http.ServeMux) {
	c := panelsController{server: s}
	mux.Handle("POST /api/v1/plugins/{pluginId}/panel-sessions", s.requireBearer(http.HandlerFunc(c.open)))
	mux.Handle("DELETE /api/v1/plugins/{pluginId}/panel-sessions/{sessionId}", s.requireBearer(http.HandlerFunc(c.close)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/panel-sessions/{sessionId}/call", s.requireBearer(http.HandlerFunc(c.call)))
	mux.Handle("POST /api/v1/plugins/{pluginId}/panel-sessions/{sessionId}/check", s.requireBearer(http.HandlerFunc(c.check)))
}

type panelsController struct{ server *Server }

type openPanelCommand struct {
	PanelID    string `json:"panel_id" validate:"omitempty,max=64"`
	RendererID string `json:"renderer_id" validate:"omitempty,max=64"`
	ProjectID  string `json:"project_id" validate:"omitempty,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Path       string `json:"path" validate:"omitempty,max=1024"`
}

type panelSessionResponse struct {
	SessionID   string               `json:"session_id"`
	URL         string               `json:"url"`
	ExpiresAt   time.Time            `json:"expires_at"`
	Kind        plugins.PanelKind    `json:"kind"`
	Methods     []panelMethod        `json:"methods"`
	Permissions []plugins.Permission `json:"permissions"`
}

type panelMethod struct {
	Name   string             `json:"name"`
	Access plugins.AccessMode `json:"access"`
}

type panelCallCommand struct {
	Command string          `json:"command" validate:"required,max=64"`
	Params  json.RawMessage `json:"params"`
}

func (c panelsController) service(w http.ResponseWriter) *appplugins.Service {
	svc := c.server.service.Plugins()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_unavailable", appdaemon.ErrPluginsUnavailable.Error())
	}
	return svc
}

func (c panelsController) open(w http.ResponseWriter, r *http.Request) {
	svc := c.service(w)
	if svc == nil {
		return
	}
	var cmd openPanelCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req := appplugins.OpenPanelRequest{
		PluginID: r.PathValue("pluginId"), PanelID: cmd.PanelID, RendererID: cmd.RendererID,
		ProjectID: cmd.ProjectID, WorktreeID: cmd.WorktreeID, Path: cmd.Path,
	}
	if cmd.ProjectID != "" {
		workbench := c.server.service.Workbench()
		if workbench == nil {
			writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
			return
		}
		root, err := workbench.Queries.Files.Roots.Resolve(r.Context(), cmd.ProjectID, cmd.WorktreeID)
		if err != nil {
			writeWorkspaceError(w, err)
			return
		}
		req.Root = root
	}
	opened, err := svc.OpenPanel(r.Context(), req)
	if err != nil {
		writePanelError(w, err)
		return
	}
	methods := make([]panelMethod, 0, len(opened.Methods))
	for _, method := range opened.Methods {
		methods = append(methods, panelMethod{Name: method.Name, Access: method.Access})
	}
	writeJSON(w, http.StatusCreated, panelSessionResponse{
		SessionID: opened.SessionID, URL: panelPagesPrefix + opened.Ticket + "/" + escapePath(opened.Page), ExpiresAt: opened.ExpiresAt,
		Kind: opened.Kind, Methods: methods, Permissions: opened.Permissions,
	})
}

func (c panelsController) close(w http.ResponseWriter, r *http.Request) {
	svc := c.service(w)
	if svc == nil {
		return
	}
	svc.ClosePanel(r.PathValue("pluginId"), r.PathValue("sessionId"))
	w.WriteHeader(http.StatusNoContent)
}

func (c panelsController) call(w http.ResponseWriter, r *http.Request) {
	svc := c.service(w)
	if svc == nil {
		return
	}
	var cmd panelCallCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	result, err := svc.CallPanel(r.Context(), r.PathValue("pluginId"), r.PathValue("sessionId"), plugins.PanelCommand(cmd.Command), cmd.Params)
	if err != nil {
		writePanelError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (c panelsController) check(w http.ResponseWriter, r *http.Request) {
	svc := c.service(w)
	if svc == nil {
		return
	}
	var cmd panelCallCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := svc.CheckPanel(r.PathValue("pluginId"), r.PathValue("sessionId"), plugins.PanelCommand(cmd.Command)); err != nil {
		writePanelError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var panelErrorStatus = map[appplugins.PanelErrorCode]int{
	appplugins.PanelSessionEnded:       http.StatusGone,
	appplugins.PanelNotFound:           http.StatusNotFound,
	appplugins.PanelFileNotFound:       http.StatusNotFound,
	appplugins.PanelPluginDisabled:     http.StatusConflict,
	appplugins.PanelNoProject:          http.StatusConflict,
	appplugins.PanelCancelled:          http.StatusConflict,
	appplugins.PanelPermissionDenied:   http.StatusForbidden,
	appplugins.PanelMethodNotDeclared:  http.StatusForbidden,
	appplugins.PanelFileProtected:      http.StatusForbidden,
	appplugins.PanelFileTypeRefused:    http.StatusForbidden,
	appplugins.PanelFileNotText:        http.StatusUnprocessableEntity,
	appplugins.PanelTooLarge:           http.StatusRequestEntityTooLarge,
	appplugins.PanelRateLimited:        http.StatusTooManyRequests,
	appplugins.PanelStorageUnavailable: http.StatusServiceUnavailable,
	appplugins.PanelTimedOut:           http.StatusGatewayTimeout,
	appplugins.PanelInternal:           http.StatusInternalServerError,

	appplugins.PanelErrorCode(plugins.CallUnavailable):    http.StatusServiceUnavailable,
	appplugins.PanelErrorCode(plugins.CallFailed):         http.StatusBadGateway,
	appplugins.PanelErrorCode(plugins.CallCrashed):        http.StatusBadGateway,
	appplugins.PanelErrorCode(plugins.CallInvalidAnswer):  http.StatusBadGateway,
	appplugins.PanelErrorCode(plugins.CallAnswerTooLarge): http.StatusBadGateway,
}

func writePanelError(w http.ResponseWriter, err error) {
	var panelErr *appplugins.PanelError
	if !errors.As(err, &panelErr) {
		writePluginError(w, err)
		return
	}
	status, ok := panelErrorStatus[panelErr.Code]
	if !ok {
		status = http.StatusBadRequest
	}
	writeError(w, status, string(panelErr.Code), credrules.RedactSecrets(panelErr.Message))
}

const panelPagesPrefix = "/api/v1/plugin-panels/"

// panelFallbackPolicy is for the answers that have no page.
const panelFallbackPolicy = "default-src 'none'; sandbox"

// withPanelPages serves the files of open panels. An iframe cannot send the
// bearer token, so the ticket in the path is the only key. It stands before the
// router, because the router answers a path with .. by a redirect, and a browser
// follows a redirect out of the folder that the page may load from.
func (s *Server) withPanelPages(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, panelPagesPrefix)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		s.servePanelPage(w, r, rest)
	})
}

func (s *Server) servePanelPage(w http.ResponseWriter, r *http.Request, rest string) {
	header := w.Header()
	header.Set("Content-Security-Policy", panelFallbackPolicy)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
	header.Set("X-DNS-Prefetch-Control", "off")
	// The page has the origin null, and scripts of type module need this header.
	header.Set("Access-Control-Allow-Origin", "*")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "panel files can only be read")
		return
	}
	ticket, name, _ := strings.Cut(rest, "/")
	svc := s.service.Plugins()
	if svc == nil || ticket == "" || name == "" || path.Clean(r.URL.Path) != r.URL.Path {
		writeError(w, http.StatusNotFound, "not_found", "no such panel file")
		return
	}
	host := r.Host
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		host = forwarded
	}
	asset, err := svc.PanelAsset(ticket, name, appplugins.PanelPlace{Host: host, BasePath: panelPagesPrefix + ticket + "/"})
	if err != nil {
		writePanelError(w, err)
		return
	}
	header.Set("Content-Security-Policy", asset.Policy)
	header.Set("Content-Type", panelContentType(asset.Name))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(asset.Content)
	}
}

// panelContentTypes is fixed, because the types of the system differ between
// computers and nosniff makes a wrong one fatal.
var panelContentTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".ts": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8", ".gltf": "model/gltf+json", ".glb": "model/gltf-binary",
	".txt": "text/plain; charset=utf-8", ".csv": "text/csv; charset=utf-8", ".wasm": "application/wasm",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".ico": "image/x-icon", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".mp4": "video/mp4", ".webm": "video/webm",
}

func panelContentType(name string) string {
	if known, ok := panelContentTypes[strings.ToLower(path.Ext(name))]; ok {
		return known
	}
	return "application/octet-stream"
}

func escapePath(name string) string {
	return (&url.URL{Path: name}).EscapedPath()
}
