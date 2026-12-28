package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

type memorySourceInputDTO struct {
	Kind     string `json:"kind" validate:"required,oneof=spec file event assignment"`
	Path     string `json:"path" validate:"omitempty,max=1024"`
	Ref      string `json:"ref" validate:"omitempty,max=1024"`
	BlobHash string `json:"blob_hash" validate:"omitempty,max=128"`
}

type createMemoryBodyDTO struct {
	Category string                 `json:"category" validate:"required,oneof=decision convention constraint fact gotcha"`
	Content  string                 `json:"content" validate:"required,min=1,max=65536"`
	Sources  []memorySourceInputDTO `json:"sources" validate:"dive"`
}

type approveProposalBodyDTO struct {
	ExpectedVersion int64  `json:"expected_version" validate:"required,gte=1"`
	VersionID       string `json:"version_id" validate:"required,min=1,max=256"`
	ContentHash     string `json:"content_hash" validate:"required,min=1,max=256"`
}

type memoryReasonBodyDTO struct {
	ExpectedVersion int64  `json:"expected_version" validate:"required,gte=1"`
	Reason          string `json:"reason" validate:"omitempty,max=2048"`
}

type deleteMemoryBodyDTO struct {
	ExpectedVersion int64 `json:"expected_version" validate:"required,gte=1"`
}

type mergeProposalItemDTO struct {
	RecordID        string `json:"record_id" validate:"required,min=1,max=256"`
	ExpectedVersion int64  `json:"expected_version" validate:"required,gte=1"`
}

type mergeProposalsBodyDTO struct {
	Proposals []mergeProposalItemDTO `json:"proposals" validate:"required,min=1,max=20,dive"`
	Category  string                 `json:"category" validate:"required,oneof=decision convention constraint fact gotcha"`
	Content   string                 `json:"content" validate:"required,min=1,max=65536"`
	Sources   []memorySourceInputDTO `json:"sources" validate:"dive"`
}

type previewMemoryBodyDTO struct {
	WorktreeID        string   `json:"worktree_id" validate:"omitempty,max=256"`
	Query             string   `json:"query" validate:"omitempty,max=4096"`
	ExplicitRecordIDs []string `json:"explicit_record_ids" validate:"omitempty,max=50"`
	ModelLimit        int64    `json:"model_limit" validate:"omitempty,gte=0,lte=2000000"`
}

type extractMemoryBodyDTO struct {
	ThreadID       string `json:"thread_id" validate:"omitempty,max=256"`
	ConversationID string `json:"conversation_id" validate:"omitempty,max=256"`
}

// memoryQueryController handles read-only Spec 012 Project Memory Inspector queries.
type memoryQueryController struct {
	server *Server
}

// memoryCommandController handles human-initiated Project Memory mutations.
type memoryCommandController struct {
	server *Server
}

func registerMemoryControllers(s *Server, mux *http.ServeMux) {
	q := memoryQueryController{server: s}
	cmd := memoryCommandController{server: s}

	mux.Handle("GET /api/v1/projects/{projectId}/memory", s.requireBearer(http.HandlerFunc(q.listMemory)))
	mux.Handle("GET /api/v1/projects/{projectId}/memory/proposals", s.requireBearer(http.HandlerFunc(q.listProposals)))
	mux.Handle("GET /api/v1/projects/{projectId}/memory/suggestions", s.requireBearer(http.HandlerFunc(q.listSuggestions)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/preview", s.requireBearer(http.HandlerFunc(q.previewContext)))

	mux.Handle("POST /api/v1/projects/{projectId}/memory", s.requireBearer(http.HandlerFunc(cmd.createRecord)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/extract", s.requireBearer(http.HandlerFunc(cmd.extractMemories)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/merge", s.requireBearer(http.HandlerFunc(cmd.mergeProposals)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/{recordId}/approve", s.requireBearer(http.HandlerFunc(cmd.approveProposal)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/{recordId}/reject", s.requireBearer(http.HandlerFunc(cmd.rejectProposal)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/{recordId}/archive", s.requireBearer(http.HandlerFunc(cmd.archiveRecord)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/{recordId}/delete", s.requireBearer(http.HandlerFunc(cmd.deleteRecord)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/suggestions/{reviewId}/confirm", s.requireBearer(http.HandlerFunc(cmd.confirmSuggestion)))
	mux.Handle("POST /api/v1/projects/{projectId}/memory/suggestions/{reviewId}/dismiss", s.requireBearer(http.HandlerFunc(cmd.dismissSuggestion)))
}

func writeMemoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, commands.ErrMemoryUnavailable):
		writeError(w, http.StatusServiceUnavailable, "memory_unavailable", err.Error())
	case errors.Is(err, commands.ErrMemoryConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, commands.ErrMemoryNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, commands.ErrMemoryInvalidDecision):
		writeError(w, http.StatusUnprocessableEntity, "memory_refused", err.Error())
	default:
		writeProjectStateError(w, err)
	}
}

func mapSourceInputs(in []memorySourceInputDTO) []memory.RecordSource {
	if len(in) == 0 {
		return nil
	}
	out := make([]memory.RecordSource, 0, len(in))
	for _, s := range in {
		out = append(out, memory.RecordSource{
			Kind:     memory.SourceKind(s.Kind),
			Path:     s.Path,
			Ref:      s.Ref,
			BlobHash: s.BlobHash,
		})
	}
	return out
}

func (c memoryQueryController) listMemory(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	limit := 100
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
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": items})
}

func (c memoryQueryController) listProposals(w http.ResponseWriter, r *http.Request) {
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
	items, hasMore, err := wb.Queries.Memory.ListProposalQueue(r.Context(), r.PathValue("projectId"), limit)
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": items, "has_more": hasMore})
}

func (c memoryQueryController) listSuggestions(w http.ResponseWriter, r *http.Request) {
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
	items, hasMore, err := wb.Queries.Memory.ListAuditSuggestions(r.Context(), r.PathValue("projectId"), limit)
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": items, "has_more": hasMore})
}

func (c memoryQueryController) previewContext(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	var body previewMemoryBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := wb.Queries.Memory.PreviewAgentContext(r.Context(), queries.PreviewMemoryQuery{
		ProjectID:         r.PathValue("projectId"),
		WorktreeID:        body.WorktreeID,
		Query:             body.Query,
		ExplicitRecordIDs: body.ExplicitRecordIDs,
		ModelLimit:        body.ModelLimit,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c memoryCommandController) requireWritable(w http.ResponseWriter) *commands.MemoryHandler {
	if c.server.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return nil
	}
	return &wb.Commands.Memory
}

func (c memoryCommandController) createRecord(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body createMemoryBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.CreateRecord(r.Context(), commands.CreateMemoryCommand{
		ProjectID: r.PathValue("projectId"),
		Category:  memory.RecordCategory(body.Category),
		Content:   body.Content,
		Sources:   mapSourceInputs(body.Sources),
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"record_id":    res.RecordID,
		"version_id":   res.VersionID,
		"content_hash": res.ContentHash,
		"status":       res.Status,
	})
}

func (c memoryCommandController) approveProposal(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body approveProposalBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.ApproveProposal(r.Context(), commands.ApproveProposalCommand{
		ProjectID:       r.PathValue("projectId"),
		RecordID:        r.PathValue("recordId"),
		ExpectedVersion: body.ExpectedVersion,
		VersionID:       body.VersionID,
		ContentHash:     body.ContentHash,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "active",
		"record_version": res.RecordVersion,
	})
}

func (c memoryCommandController) rejectProposal(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body memoryReasonBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.RejectProposal(r.Context(), commands.RejectProposalCommand{
		ProjectID:       r.PathValue("projectId"),
		RecordID:        r.PathValue("recordId"),
		ExpectedVersion: body.ExpectedVersion,
		Reason:          body.Reason,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "rejected",
		"record_version": res.RecordVersion,
	})
}

func (c memoryCommandController) archiveRecord(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body memoryReasonBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.ArchiveRecord(r.Context(), commands.ArchiveMemoryCommand{
		ProjectID:       r.PathValue("projectId"),
		RecordID:        r.PathValue("recordId"),
		ExpectedVersion: body.ExpectedVersion,
		Reason:          body.Reason,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "archived",
		"record_version": res.RecordVersion,
	})
}

func (c memoryCommandController) deleteRecord(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body deleteMemoryBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.DeleteRecord(r.Context(), commands.DeleteMemoryCommand{
		ProjectID:       r.PathValue("projectId"),
		RecordID:        r.PathValue("recordId"),
		ExpectedVersion: body.ExpectedVersion,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":        true,
		"record_version": res.RecordVersion,
		"receipts_count": len(res.Receipts),
	})
}

func (c memoryCommandController) mergeProposals(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body mergeProposalsBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	props := make([]records.MergedProposal, 0, len(body.Proposals))
	for _, p := range body.Proposals {
		props = append(props, records.MergedProposal{
			RecordID:        p.RecordID,
			ExpectedVersion: p.ExpectedVersion,
		})
	}
	res, err := h.MergeProposals(r.Context(), commands.MergeProposalsCommand{
		ProjectID: r.PathValue("projectId"),
		Proposals: props,
		Category:  memory.RecordCategory(body.Category),
		Content:   body.Content,
		Sources:   mapSourceInputs(body.Sources),
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"record_id":    res.RecordID,
		"version_id":   res.VersionID,
		"content_hash": res.ContentHash,
		"applied":      res.Applied,
	})
}

func (c memoryCommandController) confirmSuggestion(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body memoryReasonBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.ConfirmSuggestion(r.Context(), commands.ConfirmSuggestionCommand{
		ProjectID:       r.PathValue("projectId"),
		ReviewID:        r.PathValue("reviewId"),
		ExpectedVersion: body.ExpectedVersion,
		Reason:          body.Reason,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"applied": res.Applied,
		"action":  res.Action,
	})
}

func (c memoryCommandController) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body memoryReasonBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := h.DismissSuggestion(r.Context(), commands.DismissSuggestionCommand{
		ProjectID:       r.PathValue("projectId"),
		ReviewID:        r.PathValue("reviewId"),
		ExpectedVersion: body.ExpectedVersion,
		Reason:          body.Reason,
	})
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dismissed":    true,
		"action":       res.Action,
		"dismissal_id": res.DismissalID,
	})
}

func (c memoryCommandController) extractMemories(w http.ResponseWriter, r *http.Request) {
	chatSvc := c.server.service.Chat()
	if chatSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "chat_unavailable", "chat service is not configured")
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var body extractMemoryBodyDTO
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	threadID := strings.TrimSpace(body.ThreadID)
	convID := strings.TrimSpace(body.ConversationID)
	if threadID == "" && convID == "" {
		if threadsSvc := c.server.service.Threads(); threadsSvc != nil {
			if listed, err := threadsSvc.ListThreads(r.Context(), domainthreads.ThreadFilter{
				ProjectID: projectID,
				Limit:     1,
			}); err == nil && len(listed) > 0 {
				threadID = listed[0].ID
			}
		}
	}
	if threadID == "" && convID == "" {
		writeError(w, http.StatusBadRequest, "no_thread", "no threads found in this project to extract memories from")
		return
	}
	res, err := chatSvc.ExtractThreadMemories(r.Context(), appchat.ExtractThreadMemoriesRequest{
		ProjectID:      projectID,
		ThreadID:       threadID,
		ConversationID: convID,
		Trigger:        "manual",
	})
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
