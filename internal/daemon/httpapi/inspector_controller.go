package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

type quotaRequestDTO struct {
	ProjectID string                       `json:"project_id" validate:"omitempty,max=256"`
	Window    projectstate.QuotaWindowKind `json:"window" validate:"oneof=day month"`
}

// inspectorQueryController handles read-only Project Memory, PR & Story cache,
// verification evidence, cross-link, and Harness Quota telemetry queries.
type inspectorQueryController struct {
	server *Server
}

func (c inspectorQueryController) register(mux *http.ServeMux) {
	s := c.server
	mux.Handle("GET /api/v1/projects/{projectId}/memory", s.requireBearer(http.HandlerFunc(c.listMemory)))
	mux.Handle("GET /api/v1/projects/{projectId}/pull-requests", s.requireBearer(http.HandlerFunc(c.listPullRequests)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/verifications", s.requireBearer(http.HandlerFunc(c.listVerifications)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/links", s.requireBearer(http.HandlerFunc(c.listLinks)))
	mux.Handle("GET /api/v1/telemetry/quota", s.requireBearer(http.HandlerFunc(c.summarizeQuota)))
	mux.Handle("GET /api/v1/harnesses/catalog", s.requireBearer(http.HandlerFunc(c.listHarnessesCatalog)))
}

func (c inspectorQueryController) listMemory(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := wb.Queries.Memory.ListProjectMemory(r.Context(), queries.ListProjectMemoryQuery{
		ProjectID: r.PathValue("projectId"),
		Text:      strings.TrimSpace(r.URL.Query().Get("q")),
		Limit:     limit,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": items})
}

func (c inspectorQueryController) listPullRequests(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.PRs.ListPullRequests(r.Context(), queries.ListPullRequestsQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  strings.TrimSpace(r.URL.Query().Get("thread_id")),
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pull_requests": items})
}

func (c inspectorQueryController) listVerifications(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.PRs.ListVerifications(r.Context(), queries.ListVerificationsQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verifications": items})
}

func (c inspectorQueryController) listLinks(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.PRs.ListThreadLinks(r.Context(), queries.ListThreadLinksQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": items})
}

func (c inspectorQueryController) summarizeQuota(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	q := r.URL.Query()
	win := projectstate.QuotaWindowKind(strings.TrimSpace(q.Get("window")))
	if win == "" {
		win = projectstate.QuotaWindowDay
	}
	dto := quotaRequestDTO{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		Window:    win,
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := wb.Queries.Quota.SummarizeQuota(r.Context(), queries.SummarizeQuotaQuery{
		ProjectID: dto.ProjectID,
		Window:    dto.Window,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c inspectorQueryController) listHarnessesCatalog(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.Harnesses.ListHarnesses(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "harness_catalog_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"harnesses": items})
}
