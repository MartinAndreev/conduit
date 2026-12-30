package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	defaultPingInterval = 20 * time.Second
	defaultWriteTimeout = 5 * time.Second
	maxRequestBodyBytes = 1024 * 1024
)

// Options configures optional timing and auth settings on the HTTP/WS Server.
type Options struct {
	TicketTTL      time.Duration
	PingInterval   time.Duration
	WriteTimeout   time.Duration
	Now            func() time.Time
	OriginPatterns []string
}

// Server serves the unified /api/v1 HTTP and WebSocket endpoints on both a Unix
// domain socket (where supported) and loopback TCP.
type Server struct {
	service        *appdaemon.Service
	tickets        *TicketStore
	pingInterval   time.Duration
	writeTimeout   time.Duration
	now            func() time.Time
	originPatterns []string

	httpServer *http.Server

	mu         sync.Mutex
	listeners  []net.Listener
	serveWG    sync.WaitGroup
	wsCtx      context.Context
	wsCancel   context.CancelFunc
	wsWG       sync.WaitGroup
	shuttingDn bool
}

// NewServer constructs an HTTP/WS transport bound to service.
func NewServer(service *appdaemon.Service, opts Options) *Server {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	ping := opts.PingInterval
	if ping <= 0 {
		ping = defaultPingInterval
	}
	writeTO := opts.WriteTimeout
	if writeTO <= 0 {
		writeTO = defaultWriteTimeout
	}
	origins := opts.OriginPatterns
	if len(origins) == 0 {
		origins = []string{"127.0.0.1:*", "localhost:*", "wails.localhost", "wails.localhost:*"}
	}
	wsCtx, wsCancel := context.WithCancel(context.Background())

	s := &Server{
		service:        service,
		tickets:        NewTicketStore(opts.TicketTTL, DefaultMaxActiveTickets, nowFn, nil),
		pingInterval:   ping,
		writeTimeout:   writeTO,
		now:            nowFn,
		originPatterns: origins,
		wsCtx:          wsCtx,
		wsCancel:       wsCancel,
	}
	s.httpServer = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s
}

// Handler returns the daemon's authenticated HTTP/WS router so optional
// authenticated remote listeners (CON-22 Tailscale PWA) can forward verified
// requests without duplicating business logic.
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// Start validates that listenAddr is strictly loopback, binds the loopback TCP
// listener and (when unixSocketPath != "") the private 0600 Unix domain socket,
// and begins serving requests.
func (s *Server) Start(ctx context.Context, unixSocketPath string, listenAddr string) (appdaemon.TransportEndpoints, error) {
	if err := ctx.Err(); err != nil {
		return appdaemon.TransportEndpoints{}, err
	}
	if listenAddr == "" {
		listenAddr = appdaemon.DefaultListenAddr
	}
	if decision := rules.DecideListenAddress(listenAddr); decision.Kind != rules.ListenAllowed {
		return appdaemon.TransportEndpoints{}, fmt.Errorf("invalid daemon listen address %q: %s", listenAddr, decision.Reason)
	}

	tcpLn, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return appdaemon.TransportEndpoints{}, fmt.Errorf("listen loopback tcp %s: %w", listenAddr, err)
	}
	if tcpAddr, ok := tcpLn.Addr().(*net.TCPAddr); !ok || !tcpAddr.IP.IsLoopback() {
		_ = tcpLn.Close()
		return appdaemon.TransportEndpoints{}, fmt.Errorf("bound tcp address %s is not loopback", tcpLn.Addr().String())
	}
	bound := []net.Listener{tcpLn}
	endpoints := appdaemon.TransportEndpoints{
		HTTPURL: "http://" + tcpLn.Addr().String(),
	}

	if unixSocketPath != "" {
		unixLn, err := net.Listen("unix", unixSocketPath)
		if err != nil {
			_ = tcpLn.Close()
			return appdaemon.TransportEndpoints{}, fmt.Errorf("listen unix socket %s: %w", unixSocketPath, err)
		}
		if err := os.Chmod(unixSocketPath, 0o600); err != nil {
			_ = unixLn.Close()
			_ = tcpLn.Close()
			return appdaemon.TransportEndpoints{}, fmt.Errorf("chmod unix socket %s: %w", unixSocketPath, err)
		}
		bound = append(bound, unixLn)
		endpoints.UnixSocket = unixSocketPath
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.listeners = append(s.listeners, bound...)
		return nil
	})

	for _, ln := range bound {
		s.serveWG.Add(1)
		go func(listener net.Listener) {
			defer s.serveWG.Done()
			_ = s.httpServer.Serve(listener)
		}(ln)
	}
	return endpoints, nil
}

// Shutdown stops accepting new HTTP/WS connections, allows active WS handlers
// a short bounded grace window to flush daemon.shutting_down and StatusGoingAway,
// and force-closes unresponsive peers so process cleanup retains shutdown budget.
func (s *Server) Shutdown(ctx context.Context) error {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.shuttingDn = true
		return nil
	})

	httpErr := s.httpServer.Shutdown(ctx)

	done := make(chan struct{})
	go func() {
		s.wsWG.Wait()
		s.serveWG.Wait()
		close(done)
	}()

	graceTimer := time.NewTimer(wsShutdownGrace(ctx))
	defer graceTimer.Stop()

	select {
	case <-done:
		s.wsCancel()
		return httpErr
	case <-graceTimer.C:
		s.wsCancel()
	case <-ctx.Done():
		s.wsCancel()
		return errors.Join(httpErr, s.httpServer.Close(), ctx.Err())
	}

	select {
	case <-done:
		return httpErr
	case <-ctx.Done():
		return errors.Join(httpErr, s.httpServer.Close(), ctx.Err())
	}
}

func wsShutdownGrace(ctx context.Context) time.Duration {
	const maxGrace = 300 * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0
		}
		if quarter := remaining / 4; quarter < maxGrace {
			return quarter
		}
	}
	return maxGrace
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/health", s.requireBearer(http.HandlerFunc(s.handleHealth)))
	mux.Handle("GET /api/v1/system/resources", s.requireBearer(http.HandlerFunc(s.handleGetSystemResources)))
	mux.Handle("POST /api/v1/system/resources/evict-session", s.requireBearer(http.HandlerFunc(s.handleEvictResourceSession)))
	mux.Handle("GET /api/v1/system/awake", s.requireBearer(http.HandlerFunc(s.handleGetSystemAwake)))
	mux.Handle("PUT /api/v1/system/awake", s.requireBearer(http.HandlerFunc(s.handleUpdateSystemAwake)))
	mux.Handle("GET /api/v1/storage/retention", s.requireBearer(http.HandlerFunc(s.handleGetStorageRetention)))
	mux.Handle("PUT /api/v1/storage/retention", s.requireBearer(http.HandlerFunc(s.handleUpdateStorageRetention)))
	mux.Handle("POST /api/v1/storage/retention/purge", s.requireBearer(http.HandlerFunc(s.handlePurgeStorageRetention)))
	mux.Handle("GET /api/v1/worktrees/cleanup/candidates", s.requireBearer(http.HandlerFunc(s.handleListWorktreeCleanupCandidates)))
	mux.Handle("GET /api/v1/worktrees/cleanup", s.requireBearer(http.HandlerFunc(s.handleListWorktreeCleanupJobs)))
	mux.Handle("POST /api/v1/worktrees/cleanup", s.requireBearer(http.HandlerFunc(s.handleStartWorktreeCleanup)))
	mux.Handle("GET /api/v1/worktrees/cleanup/{jobId}", s.requireBearer(http.HandlerFunc(s.handleGetWorktreeCleanupJob)))
	mux.Handle("GET /api/v1/startup", s.requireBearer(http.HandlerFunc(s.handleGetStartup)))
	mux.Handle("POST /api/v1/startup/initialize", s.requireBearer(http.HandlerFunc(s.handleStartStartup)))
	mux.Handle("POST /api/v1/startup/cancel", s.requireBearer(http.HandlerFunc(s.handleCancelStartup)))
	mux.Handle("GET /api/v1/projects", s.requireBearer(http.HandlerFunc(s.handleListProjects)))
	mux.Handle("POST /api/v1/projects", s.requireBearer(http.HandlerFunc(s.handleRegisterProject)))
	mux.Handle("DELETE /api/v1/projects/{projectId}", s.requireBearer(http.HandlerFunc(s.handleDeleteProject)))
	mux.Handle("GET /api/v1/projects/last-opened", s.requireBearer(http.HandlerFunc(s.handleLastOpenedProject)))
	mux.Handle("POST /api/v1/projects/open", s.requireBearer(http.HandlerFunc(s.handleOpenProject)))
	registerProjectSettingsControllers(s, mux)
	s.registerBotRoutes(mux)
	s.registerChatRoutes(mux)
	s.registerAssistantRoutes(mux)
	s.registerThreadRoutes(mux)
	(filesQueryController{server: s}).register(mux)
	(filesCommandController{server: s}).register(mux)
	registerTodoControllers(s, mux)
	registerNoteControllers(s, mux)
	registerMemoryControllers(s, mux)
	(inspectorQueryController{server: s}).register(mux)
	registerTerminalControllers(s, mux)
	registerLSPControllers(s, mux)
	registerBrowserControllers(s, mux)
	registerPluginControllers(s, mux)
	registerPanelControllers(s, mux)
	registerVisualControllers(s, mux)
	registerVoiceControllers(s, mux)
	registerKanbanControllers(s, mux)
	registerPullRequestControllers(s, mux)
	registerPMControllers(s, mux)
	registerScheduleControllers(s, mux)
	registerAutomationControllers(s, mux)
	registerRemoteControllers(s, mux)
	registerWatcherControllers(s, mux)
	registerUpdateControllers(s, mux)
	mux.Handle("POST /api/v1/ws-tickets", s.requireBearer(http.HandlerFunc(s.handleIssueWSTicket)))
	mux.Handle("POST /api/v1/shutdown", s.requireBearer(http.HandlerFunc(s.handleShutdown)))
	mux.HandleFunc("GET /api/v1/events", s.handleEventsWS)
	return s.withPanelPages(s.withCORS(mux))
}

func (s *Server) requireBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := s.service.RuntimeInfo().AuthToken
		decision := rules.DecideBearerAuth(rules.BearerAuthFacts{
			ExpectedToken:       expected,
			AuthorizationHeader: r.Header.Get("Authorization"),
		})
		if decision.Kind != rules.AuthAllowed {
			writeError(w, http.StatusUnauthorized, "unauthorized", decision.Reason)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authenticateWS(r *http.Request) rules.AuthDecision {
	if authHeader := strings.TrimSpace(r.Header.Get("Authorization")); authHeader != "" {
		return rules.DecideBearerAuth(rules.BearerAuthFacts{
			ExpectedToken:       s.service.RuntimeInfo().AuthToken,
			AuthorizationHeader: authHeader,
		})
	}
	return s.tickets.Consume(r.URL.Query().Get("ticket"))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Health())
}

func (s *Server) handleGetStartup(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Startup().State())
}

func (s *Server) handleStartStartup(w http.ResponseWriter, _ *http.Request) {
	state, err := s.service.StartStartup()
	if err != nil {
		switch {
		case errors.Is(err, appdaemon.ErrStartupBusy):
			writeError(w, http.StatusConflict, "startup_busy", err.Error())
		case errors.Is(err, domain.ErrDraining):
			writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
		case errors.Is(err, appdaemon.ErrStartupUnavailable):
			writeError(w, http.StatusServiceUnavailable, "startup_unavailable", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "startup_failed", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, state)
}

func (s *Server) handleCancelStartup(w http.ResponseWriter, _ *http.Request) {
	s.service.Startup().Cancel()
	writeJSON(w, http.StatusAccepted, s.service.Startup().State())
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	catalog, err := s.service.ReadCatalog(r.Context())
	if err != nil && len(catalog.Entries) == 0 {
		writeError(w, http.StatusInternalServerError, "catalog_read_failed", err.Error())
		return
	}
	settingsStore := s.service.ProjectSettings()
	entries := make([]domain.CatalogEntryDTO, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		projDTO := toProjectDTO(entry.Project)
		if settingsStore != nil {
			if cfg := settingsStore.Get(string(entry.Project.ID)); strings.TrimSpace(cfg.DisplayName) != "" {
				projDTO.Name = strings.TrimSpace(cfg.DisplayName)
			}
		}
		entries = append(entries, domain.CatalogEntryDTO{
			Project:   projDTO,
			Directory: toDirectoryDTO(entry.Directory),
		})
	}
	resp := domain.CatalogResponse{Entries: entries}
	if err != nil {
		resp.Warnings = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	pid := strings.TrimSpace(r.PathValue("projectId"))
	if pid == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "projectId is required")
		return
	}
	deleted, err := s.service.UnregisterProject(r.Context(), projectdomain.ID(pid))
	if err != nil {
		if errors.Is(err, domain.ErrDraining) {
			writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "project_unregister_failed", err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": pid})
}

type registerProjectRequest struct {
	Path            string `json:"path"`
	BaseDir         string `json:"base_dir"`
	Name            string `json:"name,omitempty"`
	CreateIfMissing bool   `json:"create_if_missing,omitempty"`
	InitGit         bool   `json:"init_git,omitempty"`
}

func expandProjectPath(rawPath, baseDir string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" || strings.ContainsRune(p, 0) {
		return p, nil
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) && strings.TrimSpace(baseDir) != "" && filepath.IsAbs(baseDir) {
		p = filepath.Join(baseDir, p)
	}
	return filepath.Clean(p), nil
}

func (s *Server) handleRegisterProject(w http.ResponseWriter, r *http.Request) {
	var req registerProjectRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	resolvedPath, err := expandProjectPath(req.Path, req.BaseDir)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	if req.CreateIfMissing && resolvedPath != "" && filepath.IsAbs(resolvedPath) && !strings.ContainsRune(resolvedPath, 0) {
		if _, statErr := os.Stat(resolvedPath); os.IsNotExist(statErr) {
			if mkErr := os.MkdirAll(resolvedPath, 0o755); mkErr != nil {
				writeError(w, http.StatusBadRequest, "project_create_dir_failed", fmt.Sprintf("create project directory: %v", mkErr))
				return
			}
		}
	}
	if req.InitGit && resolvedPath != "" && filepath.IsAbs(resolvedPath) && !strings.ContainsRune(resolvedPath, 0) {
		if info, statErr := os.Stat(resolvedPath); statErr == nil && info.IsDir() {
			if _, gitErr := os.Stat(filepath.Join(resolvedPath, ".git")); os.IsNotExist(gitErr) {
				cmd := exec.CommandContext(r.Context(), "git", "init", resolvedPath)
				if out, runErr := cmd.CombinedOutput(); runErr != nil {
					writeError(w, http.StatusInternalServerError, "project_git_init_failed", fmt.Sprintf("git init failed: %v (%s)", runErr, strings.TrimSpace(string(out))))
					return
				}
			}
		}
	}
	outcome, err := s.service.RegisterLocalProjectWithName(r.Context(), resolvedPath, req.BaseDir, strings.TrimSpace(req.Name))
	if err != nil {
		if errors.Is(err, domain.ErrDraining) {
			writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "project_register_failed", err.Error())
		return
	}
	status := http.StatusOK
	if outcome.Kind == projectdomain.RegistrationAllowed {
		status = http.StatusCreated
	}
	writeJSON(w, status, domain.RegistrationOutcomeDTO{
		Kind:      outcome.Kind,
		Project:   toProjectDTO(outcome.Project),
		Directory: toDirectoryDTO(outcome.Directory),
		Persisted: outcome.Persisted,
		Reason:    outcome.Reason,
	})
}

func (s *Server) handleLastOpenedProject(w http.ResponseWriter, r *http.Request) {
	appID := projectdomain.ApplicationID(r.URL.Query().Get("app"))
	outcome, err := s.service.RestoreLastProject(r.Context(), appID)
	if err != nil {
		if errors.Is(err, projects.ErrInvalidApplication) {
			writeError(w, http.StatusBadRequest, "invalid_application", err.Error())
			return
		}
		if !errors.Is(err, projects.ErrDanglingPreference) {
			writeError(w, http.StatusInternalServerError, "restore_failed", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, domain.RestoreOutcomeDTO{
		Kind:      string(outcome.Kind),
		Project:   toProjectDTO(outcome.Project),
		Directory: toDirectoryDTO(outcome.Directory),
	})
}

type openProjectRequest struct {
	App       projectdomain.ApplicationID `json:"app"`
	ProjectID projectdomain.ID            `json:"project_id"`
}

func (s *Server) handleOpenProject(w http.ResponseWriter, r *http.Request) {
	var req openProjectRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	outcome, err := s.service.RecordOpenedProject(r.Context(), req.App, req.ProjectID)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrDraining):
			writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
		case errors.Is(err, projects.ErrInvalidApplication):
			writeError(w, http.StatusBadRequest, "invalid_application", err.Error())
		case errors.Is(err, projects.ErrUnknownProject):
			writeError(w, http.StatusNotFound, "unknown_project", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "open_project_failed", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, domain.OpenedOutcomeDTO{
		Project:   toProjectDTO(outcome.Project),
		Directory: toDirectoryDTO(outcome.Directory),
		Persisted: outcome.Persisted,
	})
}

type wsTicketResponse struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Server) handleIssueWSTicket(w http.ResponseWriter, _ *http.Request) {
	if s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return
	}
	ticket, expiresAt, err := s.tickets.Issue()
	if err != nil {
		if errors.Is(err, ErrTicketCapacityReached) {
			writeError(w, http.StatusTooManyRequests, "ticket_capacity_reached", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "ticket_issue_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, wsTicketResponse{Ticket: ticket, ExpiresAt: expiresAt})
}

func (s *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusAccepted, map[string]string{"status": string(domain.StateDraining)})
	go func() {
		_ = s.service.Shutdown(context.Background())
	}()
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	authDecision := s.authenticateWS(r)
	if authDecision.Kind != rules.AuthAllowed {
		code := "unauthorized"
		if authDecision.Kind == rules.AuthTicketExpired || authDecision.Kind == rules.AuthTicketUsed {
			code = string(authDecision.Kind)
		}
		writeError(w, http.StatusUnauthorized, code, authDecision.Reason)
		return
	}

	var afterCursor uint64
	if rawAfter := strings.TrimSpace(r.URL.Query().Get("after")); rawAfter != "" {
		parsed, err := strconv.ParseUint(rawAfter, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "after query parameter must be an unsigned integer")
			return
		}
		afterCursor = parsed
	}
	requestedInstance := domain.InstanceID(strings.TrimSpace(r.URL.Query().Get("instance_id")))

	// Atomically check shuttingDn and reserve a wsWG slot BEFORE hijacking via
	// websocket.Accept so wsWG.Add never races with Shutdown's wsWG.Wait.
	err := lockscope.WithMutexLock(&s.mu, func() error {
		if s.shuttingDn {
			return domain.ErrDraining
		}
		s.wsWG.Add(1)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
		return
	}
	defer s.wsWG.Done()

	sub, err := s.service.Bus().Subscribe(eventbus.SubscribeRequest{
		InstanceID:  requestedInstance,
		AfterCursor: afterCursor,
	})
	if err != nil {
		if errors.Is(err, domain.ErrDraining) {
			writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "subscribe_failed", err.Error())
		return
	}
	defer sub.Close()

	// Validate Origin explicitly before upgrading: allow empty origin (CLI),
	// "null" (macOS WKWebView custom wails:// scheme, already authenticated by
	// single-use Bearer-minted WS ticket above), and configured loopback/Wails
	// origins; reject any foreign web origin.
	if rawOrigin := strings.TrimSpace(r.Header.Get("Origin")); rawOrigin != "" && rawOrigin != "null" && !s.isAllowedOrigin(rawOrigin) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "websocket origin is not allowed")
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	// connCtx cancels only on peer disconnect or hard shutdown deadline (s.wsCtx),
	// allowing graceful bus.Close() to deliver daemon.shutting_down + StatusGoingAway.
	connCtx, connCancel := context.WithCancel(s.wsCtx)
	defer connCancel()

	// Hard deadline safety net: if s.wsCtx OR r.Context() (e.g. revoked remote
	// session) cancels, immediately abort the WebSocket connection.
	stopAbort := context.AfterFunc(s.wsCtx, func() { _ = conn.CloseNow() })
	defer stopAbort()
	stopReq := context.AfterFunc(r.Context(), func() {
		connCancel()
		_ = conn.CloseNow()
	})
	defer stopReq()

	// Drain client frames so peer close and pong frames are processed cleanly.
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer connCancel()
		for {
			if _, _, readErr := conn.Read(connCtx); readErr != nil {
				return
			}
		}
	}()

	if err := s.sendInitialWSFrames(connCtx, conn, sub); err == nil {
		s.streamLiveWS(connCtx, connCancel, conn, sub)
	}
	connCancel()
	<-readerDone
}

func (s *Server) sendInitialWSFrames(ctx context.Context, conn *websocket.Conn, sub *eventbus.Subscription) error {
	hello := sub.Hello()
	if err := s.writeControlEnvelope(ctx, conn, hello.InstanceID, domain.KindStreamHello, hello); err != nil {
		return err
	}
	decision := sub.Decision()
	switch decision.Kind {
	case rules.ReplayResyncRequired:
		return s.writeControlEnvelope(ctx, conn, hello.InstanceID, domain.KindStreamResyncRequired, domain.ResyncRequiredPayload{
			InstanceID:   hello.InstanceID,
			HeadCursor:   hello.HeadCursor,
			OldestCursor: hello.OldestCursor,
			Reason:       decision.ReasonCode,
		})
	case rules.ReplayFromBuffer:
		for _, env := range sub.Replay() {
			if err := s.writeEnvelope(ctx, conn, env); err != nil {
				return err
			}
		}
		return s.writeControlEnvelope(ctx, conn, hello.InstanceID, domain.KindStreamReplayEnd, domain.ReplayEndPayload{
			InstanceID: hello.InstanceID,
			HeadCursor: hello.HeadCursor,
		})
	default:
		return s.writeControlEnvelope(ctx, conn, hello.InstanceID, domain.KindStreamReplayEnd, domain.ReplayEndPayload{
			InstanceID: hello.InstanceID,
			HeadCursor: hello.HeadCursor,
		})
	}
}

func (s *Server) streamLiveWS(ctx context.Context, cancelConn context.CancelFunc, conn *websocket.Conn, sub *eventbus.Subscription) {
	pingCtx, stopPing := context.WithCancel(ctx)
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		ticker := time.NewTicker(s.pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-pingCtx.Done():
				return
			case <-ticker.C:
				pCtx, cancel := context.WithTimeout(pingCtx, s.writeTimeout)
				err := conn.Ping(pCtx)
				cancel()
				if err != nil {
					cancelConn()
					_ = conn.CloseNow()
					return
				}
			}
		}
	}()
	defer func() {
		stopPing()
		<-pingDone
	}()

	for {
		env, err := sub.Next(ctx)
		if err != nil {
			switch {
			case errors.Is(err, domain.ErrSlowConsumer):
				_ = conn.Close(websocket.StatusPolicyViolation, "slow_consumer")
			case errors.Is(err, domain.ErrDraining):
				_ = conn.Close(websocket.StatusGoingAway, "daemon_shutting_down")
			case errors.Is(err, context.Canceled):
				_ = conn.CloseNow()
			default:
				_ = conn.Close(websocket.StatusNormalClosure, "stream_closed")
			}
			return
		}
		if err := s.writeEnvelope(ctx, conn, env); err != nil {
			return
		}
	}
}

func (s *Server) writeControlEnvelope(ctx context.Context, conn *websocket.Conn, instanceID domain.InstanceID, kind string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	eventID, err := id.New("ctl")
	if err != nil {
		return err
	}
	return s.writeEnvelope(ctx, conn, domain.Envelope{
		Cursor:         0,
		InstanceID:     instanceID,
		EventID:        eventID,
		Kind:           kind,
		OccurredAt:     s.now(),
		PayloadVersion: domain.EnvelopePayloadVersion,
		Payload:        raw,
	})
}

func (s *Server) writeEnvelope(ctx context.Context, conn *websocket.Conn, env domain.Envelope) error {
	writeCtx, cancel := context.WithTimeout(ctx, s.writeTimeout)
	defer cancel()
	return wsjson.Write(writeCtx, conn, env)
}

func toProjectDTO(p projectdomain.Project) domain.ProjectDTO {
	return domain.ProjectDTO{
		ID:            p.ID,
		Name:          p.Name,
		CanonicalPath: p.CanonicalPath,
	}
}

func toDirectoryDTO(d projectdomain.Directory) domain.DirectoryDTO {
	var cause string
	if d.Cause != nil {
		cause = d.Cause.Error()
	}
	return domain.DirectoryDTO{
		Kind:          d.Kind,
		CanonicalPath: d.CanonicalPath,
		Name:          d.Name,
		Cause:         cause,
	}
}

type apiErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	var body apiErrorBody
	body.Error.Code = code
	body.Error.Message = message
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeJSONBody(r *http.Request, target any) error {
	limited := io.LimitReader(r.Body, maxRequestBodyBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}
	if len(data) > maxRequestBodyBytes {
		return fmt.Errorf("request body exceeds %d bytes", maxRequestBodyBytes)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return errors.New("request body is empty")
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode json body: %w", err)
	}
	return nil
}
