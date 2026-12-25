package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	daemonDomain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type createTerminalRequestDTO struct {
	ThreadID       string `json:"thread_id" validate:"omitempty,max=128"`
	WorktreeID     string `json:"worktree_id" validate:"omitempty,max=128"`
	Name           string `json:"name" validate:"omitempty,max=48"`
	Cwd            string `json:"cwd" validate:"omitempty,max=512"`
	Shell          string `json:"shell" validate:"omitempty,max=256"`
	Cols           int    `json:"cols" validate:"omitempty,min=20,max=400"`
	Rows           int    `json:"rows" validate:"omitempty,min=5,max=150"`
	SharedWithBots *bool  `json:"shared_with_bots"`
}

type terminalInputRequestDTO struct {
	Data string `json:"data" validate:"required,max=65536"`
}

type terminalResizeRequestDTO struct {
	Cols int `json:"cols" validate:"required,min=20,max=400"`
	Rows int `json:"rows" validate:"required,min=5,max=150"`
}

type updateTerminalRequestDTO struct {
	Name           *string `json:"name" validate:"omitempty,max=48"`
	SharedWithBots *bool   `json:"shared_with_bots"`
}

type terminalWSClientMessage struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

type terminalWSServerFrame struct {
	Type       string    `json:"type"`
	TerminalID domain.ID `json:"terminal_id"`
	Seq        uint64    `json:"seq,omitempty"`
	Data       string    `json:"data,omitempty"`
	Status     string    `json:"status,omitempty"`
	ExitCode   *int      `json:"exit_code,omitempty"`
}

// terminalQueryController serves read-only terminal tab listing, output reads,
// and live bidirectional PTY WebSocket streams.
type terminalQueryController struct {
	server *Server
}

// terminalCommandController serves mutating terminal lifecycle commands
// (create, input, resize, update, close).
type terminalCommandController struct {
	server *Server
}

func registerTerminalControllers(s *Server, mux *http.ServeMux) {
	q := terminalQueryController{server: s}
	c := terminalCommandController{server: s}

	mux.Handle("GET /api/v1/projects/{projectId}/terminals", s.requireBearer(http.HandlerFunc(q.listTerminals)))
	mux.Handle("GET /api/v1/terminals/{terminalId}", s.requireBearer(http.HandlerFunc(q.getTerminal)))
	mux.Handle("GET /api/v1/terminals/{terminalId}/output", s.requireBearer(http.HandlerFunc(q.readOutput)))
	mux.HandleFunc("GET /api/v1/terminals/{terminalId}/ws", q.streamTerminalWS)

	mux.Handle("POST /api/v1/projects/{projectId}/terminals", s.requireBearer(http.HandlerFunc(c.createTerminal)))
	mux.Handle("POST /api/v1/terminals/{terminalId}/input", s.requireBearer(http.HandlerFunc(c.writeInput)))
	mux.Handle("POST /api/v1/terminals/{terminalId}/resize", s.requireBearer(http.HandlerFunc(c.resizeTerminal)))
	mux.Handle("PATCH /api/v1/terminals/{terminalId}", s.requireBearer(http.HandlerFunc(c.updateTerminal)))
	mux.Handle("DELETE /api/v1/terminals/{terminalId}", s.requireBearer(http.HandlerFunc(c.closeTerminal)))
}

func (c terminalQueryController) listTerminals(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	q := r.URL.Query()
	items := svc.ListTerminals(r.Context(), appterminal.ListFilter{
		ProjectID:  r.PathValue("projectId"),
		ThreadID:   strings.TrimSpace(q.Get("thread_id")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
	})
	writeJSON(w, http.StatusOK, map[string]any{"terminals": items})
}

func (c terminalQueryController) getTerminal(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	sess, err := svc.GetTerminal(r.Context(), domain.ID(r.PathValue("terminalId")))
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terminal": sess})
}

func (c terminalQueryController) readOutput(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	q := r.URL.Query()
	tailLines := 120
	if raw := strings.TrimSpace(q.Get("tail_lines")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 1000 {
			tailLines = n
		}
	}
	rawMode := q.Get("raw") == "true" || q.Get("raw") == "1"
	snap, err := svc.ReadOutput(r.Context(), appterminal.ReadOutputRequest{
		TerminalID: domain.ID(r.PathValue("terminalId")),
		TailLines:  tailLines,
		Raw:        rawMode,
		Actor:      domain.ActorHuman,
	})
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c terminalCommandController) createTerminal(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	var req createTerminalRequestDTO
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	sess, err := svc.CreateTerminal(r.Context(), appterminal.CreateRequest{
		ProjectID:      r.PathValue("projectId"),
		ThreadID:       req.ThreadID,
		WorktreeID:     req.WorktreeID,
		Name:           req.Name,
		Cwd:            req.Cwd,
		Shell:          req.Shell,
		Cols:           req.Cols,
		Rows:           req.Rows,
		SharedWithBots: req.SharedWithBots,
	})
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"terminal": sess})
}

func (c terminalCommandController) writeInput(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	var req terminalInputRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sess, err := svc.WriteInput(r.Context(), appterminal.WriteInputRequest{
		TerminalID: domain.ID(r.PathValue("terminalId")),
		Data:       req.Data,
		Actor:      domain.ActorHuman,
	})
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terminal": sess})
}

func (c terminalCommandController) resizeTerminal(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	var req terminalResizeRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sess, err := svc.ResizeTerminal(r.Context(), appterminal.ResizeRequest{
		TerminalID: domain.ID(r.PathValue("terminalId")),
		Cols:       req.Cols,
		Rows:       req.Rows,
	})
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terminal": sess})
}

func (c terminalCommandController) updateTerminal(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	var req updateTerminalRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sess, err := svc.UpdateTerminal(r.Context(), appterminal.UpdateRequest{
		TerminalID:     domain.ID(r.PathValue("terminalId")),
		Name:           req.Name,
		SharedWithBots: req.SharedWithBots,
	})
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terminal": sess})
}

func (c terminalCommandController) closeTerminal(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	closeCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := svc.CloseTerminal(closeCtx, domain.ID(r.PathValue("terminalId"))); err != nil {
		writeTerminalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closed": true})
}

func (c terminalQueryController) streamTerminalWS(w http.ResponseWriter, r *http.Request) {
	s := c.server
	svc := s.service.Terminals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "terminals_unavailable", appdaemon.ErrTerminalsUnavailable.Error())
		return
	}
	if decision := s.authenticateWS(r); decision.Kind != rules.AuthAllowed {
		writeError(w, http.StatusUnauthorized, "unauthorized", decision.Reason)
		return
	}
	if rawOrigin := strings.TrimSpace(r.Header.Get("Origin")); rawOrigin != "" && rawOrigin != "null" && !s.isAllowedOrigin(rawOrigin) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "websocket origin is not allowed")
		return
	}
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		if s.shuttingDn {
			return daemonDomain.ErrDraining
		}
		s.wsWG.Add(1)
		return nil
	}); err != nil {
		writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
		return
	}
	defer s.wsWG.Done()

	termID := domain.ID(r.PathValue("terminalId"))
	sub, err := svc.Subscribe(termID)
	if err != nil {
		writeTerminalError(w, err)
		return
	}
	defer sub.Unsubscribe()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(128 * 1024)

	connCtx, cancelConn := context.WithCancel(s.wsCtx)
	defer cancelConn()
	stopReq := context.AfterFunc(r.Context(), func() {
		cancelConn()
		_ = conn.CloseNow()
	})
	defer stopReq()

	writeFrame := func(frame terminalWSServerFrame) error {
		wCtx, cancel := context.WithTimeout(connCtx, s.writeTimeout)
		defer cancel()
		return wsjson.Write(wCtx, conn, frame)
	}

	// Send initial scrollback snapshot so xterm.js restores screen immediately.
	if err := writeFrame(terminalWSServerFrame{
		Type:       "snapshot",
		TerminalID: termID,
		Seq:        sub.LastSeq,
		Data:       string(sub.Snapshot),
		Status:     string(sub.Session.Status),
		ExitCode:   sub.Session.ExitCode,
	}); err != nil {
		return
	}

	// Reader goroutine handles bidirectional client input + resize frames.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer cancelConn()
		for {
			_, data, rerr := conn.Read(connCtx)
			if rerr != nil {
				return
			}
			var msg terminalWSClientMessage
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "input":
				if msg.Data != "" {
					_, _ = svc.WriteInput(connCtx, appterminal.WriteInputRequest{
						TerminalID: termID,
						Data:       msg.Data,
						Actor:      domain.ActorHuman,
					})
				}
			case "resize":
				if msg.Cols > 0 && msg.Rows > 0 {
					_, _ = svc.ResizeTerminal(connCtx, appterminal.ResizeRequest{
						TerminalID: termID,
						Cols:       msg.Cols,
						Rows:       msg.Rows,
					})
				}
			}
		}
	}()

	for {
		select {
		case <-connCtx.Done():
			<-readDone
			return
		case chunk, ok := <-sub.Chunks:
			if !ok {
				<-readDone
				return
			}
			if chunk.Seq <= sub.LastSeq {
				continue
			}
			if err := writeFrame(terminalWSServerFrame{
				Type:       "output",
				TerminalID: termID,
				Seq:        chunk.Seq,
				Data:       chunk.Text,
			}); err != nil {
				cancelConn()
				<-readDone
				return
			}
		case <-sub.Done:
			sess, _ := svc.GetTerminal(context.Background(), termID)
			_ = writeFrame(terminalWSServerFrame{
				Type:       "exit",
				TerminalID: termID,
				Status:     string(domain.StatusExited),
				ExitCode:   sess.ExitCode,
			})
			_ = conn.Close(websocket.StatusNormalClosure, "terminal_exited")
			cancelConn()
			<-readDone
			return
		}
	}
}

func writeTerminalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "terminal_not_found", err.Error())
	case errors.Is(err, domain.ErrClosed):
		writeError(w, http.StatusConflict, "terminal_closed", err.Error())
	case errors.Is(err, domain.ErrLimitReached):
		writeError(w, http.StatusTooManyRequests, "terminal_limit_reached", err.Error())
	case errors.Is(err, domain.ErrInvalidWorkingDir), errors.Is(err, domain.ErrInvalidDimensions), errors.Is(err, domain.ErrInputTooLarge):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domain.ErrBotAccessDenied), errors.Is(err, domain.ErrCrossProjectAccess):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, domain.ErrPlatformUnsupported):
		writeError(w, http.StatusNotImplemented, "unsupported_platform", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "terminal_error", err.Error())
	}
}
