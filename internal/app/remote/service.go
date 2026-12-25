// Package remote implements Conduit's CON-22 optional Tailscale remote access
// listener, revocable device pairing tokens, immediate session revocation on
// disable, mobile PWA serving, and Stage-2 multi-machine descriptors.
package remote

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

const (
	EventRemoteStatusChanged = "remote.status_changed"
	remoteSessionCookieName  = "conduit_remote_session"
	remoteConfigFileName     = "remote-config.json"
)

type storedSession struct {
	session   domain.DeviceSession
	tokenHash string
}

// Config injects all consumer-side ports into the optional Remote Access service.
type Config struct {
	DataDir           string
	InstanceID        string
	MachineName       string
	LocalAuthToken    func() string
	APIHandler        http.Handler
	SPAHandler        http.Handler
	Probe             TailscaleProbe
	Serve             TailscaleServeController
	LANProbe          LANProbe
	CloudflareProbe   CloudflareProbe
	CloudflaredRunner CloudflaredRunner
	TunnelSecrets     TunnelSecretStore
	PairMaxFailures   int
	PairWindow        time.Duration
	PublishLive       func(kind string, payload any)
	Now               func() time.Time
}

// Service manages pluggable remote access strategies (Tailscale, Local Wi-Fi LAN,
// Cloudflare Tunnel), revocable device pairing tokens, brute-force pair rate
// limiting, instant session revocation, and Stage-2 machine descriptors.
type Service struct {
	dataDir        string
	instanceID     string
	machineName    string
	localAuthToken func() string
	apiHandler     http.Handler
	spaHandler     http.Handler
	probe          TailscaleProbe
	serve          TailscaleServeController
	lanProbe       LANProbe
	cfProbe        CloudflareProbe
	cfRunner       CloudflaredRunner
	tunnelSecrets  TunnelSecretStore
	providers      []RemoteTransportProvider
	pairLimiter    *domain.PairRateLimiter
	publishLive    func(kind string, payload any)
	now            func() time.Time

	mu             sync.Mutex
	cfg            domain.Config
	running        bool
	activeProvider domain.ProviderID
	isHTTPS        bool
	listenAddr     string
	accessHost     string
	accessURL      string
	httpsURL       string
	httpsWarning   string
	warning        string
	activeStop     func(ctx context.Context) error
	sessionCtx     context.Context
	sessionCancel  context.CancelFunc
	sessions       []storedSession
}

// NewService constructs a Remote Access service. Remote access starts strictly
// disabled by default unless explicitly enabled via UpdateConfig.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	probe := cfg.Probe
	if probe == nil {
		probe = OSTailscaleProbe{}
	}
	serve := cfg.Serve
	if serve == nil {
		serve = OSTailscaleServeController{}
	}
	lanProbe := cfg.LANProbe
	if lanProbe == nil {
		lanProbe = OSLANProbe{}
	}
	cfProbe := cfg.CloudflareProbe
	if cfProbe == nil {
		cfProbe = OSCloudflareProbe{Secrets: cfg.TunnelSecrets}
	}
	cfRunner := cfg.CloudflaredRunner
	if cfRunner == nil {
		cfRunner = OSCloudflaredRunner{}
	}
	name := strings.TrimSpace(cfg.MachineName)
	if name == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			name = strings.TrimSpace(h)
		} else {
			name = "conduit-local"
		}
	}
	s := &Service{
		dataDir:        strings.TrimSpace(cfg.DataDir),
		instanceID:     strings.TrimSpace(cfg.InstanceID),
		machineName:    name,
		localAuthToken: cfg.LocalAuthToken,
		apiHandler:     cfg.APIHandler,
		spaHandler:     cfg.SPAHandler,
		probe:          probe,
		serve:          serve,
		lanProbe:       lanProbe,
		cfProbe:        cfProbe,
		cfRunner:       cfRunner,
		tunnelSecrets:  cfg.TunnelSecrets,
		providers: []RemoteTransportProvider{
			&tailscaleProvider{probe: probe, serve: serve},
			&lanProvider{probe: lanProbe},
			&cloudflareProvider{probe: cfProbe, runner: cfRunner, secrets: cfg.TunnelSecrets},
			&loopbackTestProvider{},
		},
		pairLimiter: domain.NewPairRateLimiter(cfg.PairMaxFailures, cfg.PairWindow, nowFn),
		publishLive: cfg.PublishLive,
		now:         nowFn,
		cfg:         domain.DefaultConfig(),
	}
	s.loadPersistedConfig()
	return s
}

// SetAPIHandler wires the daemon HTTP/WS router after httpapi.NewServer is built.
func (s *Service) SetAPIHandler(h http.Handler) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.apiHandler = h
		return nil
	})
}

// Status returns the full remote access read model, availability across all
// pluggable providers (Tailscale, LAN, Cloudflare), active sessions, and machines.
func (s *Service) Status(ctx context.Context) domain.Status {
	tsInfo := s.probe.Probe(ctx)
	lanInfo := s.lanProbe.ProbeLAN(ctx)
	cfInfo := s.cfProbe.ProbeCloudflare(ctx)
	if s.tunnelSecrets != nil {
		if tok, err := s.tunnelSecrets.GetTunnelToken(ctx); err == nil && strings.TrimSpace(tok) != "" {
			cfInfo.NamedConfigured = true
		}
	}
	avail := make([]domain.ProviderAvailability, 0, 3)
	for _, p := range s.providers {
		if p.ID() == domain.ProviderLoopback {
			continue
		}
		avail = append(avail, p.Probe(ctx))
	}

	var st domain.Status
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		st.Config = s.cfg
		st.ActiveProvider = domain.ProviderIDForTransport(s.cfg.Transport)
		if s.running && s.activeProvider != "" {
			st.ActiveProvider = s.activeProvider
		}
		st.Running = s.running
		st.IsHTTPS = s.isHTTPS
		st.ListenAddr = s.listenAddr
		st.AccessURL = s.accessURL
		st.HTTPSURL = s.httpsURL
		st.HTTPSWarning = s.httpsWarning
		st.Warning = s.warning
		st.Tailscale = tsInfo
		st.LAN = lanInfo
		cfInfo.TunnelMode = s.cfg.NormalizedCloudflareMode()
		cfInfo.Hostname = s.cfg.CloudflareHostname
		if s.running && st.ActiveProvider == domain.ProviderCloudflare {
			cfInfo.TunnelURL = s.accessURL
		}
		st.Cloudflare = cfInfo
		st.Providers = avail
		st.ActiveSessions = s.activeSessionsLocked()
		st.Machines = s.machinesLocked(tsInfo)
		return nil
	})
	return st
}

// ListMachines returns Stage-2 multi-machine descriptors (local machine in v1).
func (s *Service) ListMachines(ctx context.Context) []domain.MachineDescriptor {
	tsInfo := s.probe.Probe(ctx)
	var out []domain.MachineDescriptor
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = s.machinesLocked(tsInfo)
		return nil
	})
	return out
}

// UpdateConfigRequest updates remote access configuration and starts/stops the
// active transport strategy atomically.
type UpdateConfigRequest struct {
	Enabled               *bool                 `json:"enabled,omitempty"`
	Transport             *domain.TransportMode `json:"transport,omitempty"`
	Port                  *int                  `json:"port,omitempty"`
	Hostname              *string               `json:"hostname,omitempty"`
	EnableHTTPS           *bool                 `json:"enable_https,omitempty"`
	RequireDeviceToken    *bool                 `json:"require_device_token,omitempty"`
	AllowedTailscaleUsers []string              `json:"allowed_tailscale_users,omitempty"`
	HasAllowedUsers       bool                  `json:"-"`
	LANBindIP             *string               `json:"lan_bind_ip,omitempty"`
	CloudflareMode        *string               `json:"cloudflare_mode,omitempty"`
	CloudflareHostname    *string               `json:"cloudflare_hostname,omitempty"`
	CloudflareTunnelToken *string               `json:"cloudflare_tunnel_token,omitempty"` // Stored exclusively in OS Keychain.
}

// UpdateConfig applies new remote listener settings. Disabling immediately
// terminates all active remote HTTP/WS sessions and stops the active provider.
func (s *Service) UpdateConfig(ctx context.Context, req UpdateConfigRequest) (domain.Status, error) {
	if req.CloudflareTunnelToken != nil {
		if s.tunnelSecrets == nil {
			return s.Status(ctx), fmt.Errorf("%w: OS Keychain unavailable for Cloudflare tunnel token", domain.ErrInvalidConfig)
		}
		tok := strings.TrimSpace(*req.CloudflareTunnelToken)
		if tok == "" {
			_ = s.tunnelSecrets.DeleteTunnelToken(ctx)
		} else if err := s.tunnelSecrets.SetTunnelToken(ctx, tok); err != nil {
			return s.Status(ctx), err
		}
	}

	var next domain.Config
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		next = s.cfg
		if req.Enabled != nil {
			next.Enabled = *req.Enabled
		}
		if req.Transport != nil && strings.TrimSpace(string(*req.Transport)) != "" {
			next.Transport = *req.Transport
		}
		if req.Port != nil {
			next.Port = *req.Port
		}
		if req.Hostname != nil {
			next.Hostname = strings.TrimSpace(*req.Hostname)
		}
		if req.EnableHTTPS != nil {
			next.EnableHTTPS = *req.EnableHTTPS
		}
		if req.RequireDeviceToken != nil {
			next.RequireDeviceToken = *req.RequireDeviceToken
		}
		if req.HasAllowedUsers {
			next.AllowedTailscaleUsers = req.AllowedTailscaleUsers
		}
		if req.LANBindIP != nil {
			next.LANBindIP = strings.TrimSpace(*req.LANBindIP)
		}
		if req.CloudflareMode != nil && strings.TrimSpace(*req.CloudflareMode) != "" {
			next.CloudflareMode = strings.ToLower(strings.TrimSpace(*req.CloudflareMode))
		}
		if req.CloudflareHostname != nil {
			next.CloudflareHostname = strings.TrimSpace(*req.CloudflareHostname)
		}
		return nil
	})

	if !next.Enabled {
		if err := s.stopListener(ctx, true); err != nil {
			return s.Status(ctx), err
		}
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.cfg = next
			s.warning = ""
			return nil
		})
		s.persistConfig(next)
		st := s.Status(ctx)
		s.emit(EventRemoteStatusChanged, st)
		return st, nil
	}

	tsInfo := s.probe.Probe(ctx)
	lanInfo := s.lanProbe.ProbeLAN(ctx)
	cfInfo := s.cfProbe.ProbeCloudflare(ctx)
	hasCFToken := cfInfo.NamedConfigured
	if !hasCFToken && s.tunnelSecrets != nil {
		if tok, err := s.tunnelSecrets.GetTunnelToken(ctx); err == nil && strings.TrimSpace(tok) != "" {
			hasCFToken = true
		}
	}
	dec := domain.DecideRemoteBind(domain.BindFacts{
		Config:             next,
		Tailscale:          tsInfo,
		LAN:                lanInfo,
		Cloudflare:         cfInfo,
		HasCloudflareToken: hasCFToken,
	})
	if dec.Kind != domain.BindAllowed {
		if dec.Provider == domain.ProviderTailscale {
			return s.Status(ctx), fmt.Errorf("%w: %s", domain.ErrTailscaleDown, dec.Reason)
		}
		return s.Status(ctx), fmt.Errorf("%w: %s", domain.ErrProviderUnavailable, dec.Reason)
	}

	strategy := s.strategyForTransport(next.Transport)
	if strategy == nil {
		return s.Status(ctx), fmt.Errorf("%w: unsupported remote transport %q", domain.ErrInvalidConfig, next.Transport)
	}

	// Restart listener cleanly with the selected strategy provider.
	_ = s.stopListener(ctx, false)
	if err := s.startWithStrategy(ctx, next, dec, strategy); err != nil {
		return s.Status(ctx), err
	}
	s.persistConfig(next)
	st := s.Status(ctx)
	s.emit(EventRemoteStatusChanged, st)
	return st, nil
}

// IssueDeviceToken generates a new high-entropy pairing token (shown once) and
// stores only its SHA-256 hash in active sessions.
func (s *Service) IssueDeviceToken(ctx context.Context, label string) (domain.IssuedToken, error) {
	rawToken, err := generateRandomToken()
	if err != nil {
		return domain.IssuedToken{}, err
	}
	sessID, err := id.New("rsess")
	if err != nil {
		return domain.IssuedToken{}, err
	}
	lbl := strings.TrimSpace(label)
	if lbl == "" {
		lbl = "Mobile PWA Device"
	}
	now := s.now().UTC()
	preview := rawToken
	if len(preview) > 10 {
		preview = preview[:6] + "••••" + preview[len(preview)-4:]
	}
	sess := domain.DeviceSession{
		ID:           sessID,
		Label:        lbl,
		TokenPreview: preview,
		CreatedAt:    now,
		LastSeenAt:   now,
	}
	hash := domain.HashToken(rawToken)
	var accessURL string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.sessions = append(s.sessions, storedSession{session: sess, tokenHash: hash})
		accessURL = s.accessURL
		return nil
	})
	pairingURL := ""
	if accessURL != "" {
		pairingURL = accessURL + "/#pair=" + rawToken
	}
	s.emit(EventRemoteStatusChanged, s.Status(ctx))
	return domain.IssuedToken{
		Session:    sess,
		Token:      rawToken,
		PairingURL: pairingURL,
	}, nil
}

// RevokeSession immediately revokes one remote device token and drops active
// remote WS connections so the revoked device loses access instantaneously.
func (s *Service) RevokeSession(ctx context.Context, sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	found := false
	var cancelOld context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.sessions {
			if s.sessions[i].session.ID == sid {
				s.sessions[i].session.Revoked = true
				s.sessions[i].tokenHash = ""
				found = true
				break
			}
		}
		if found && s.sessionCancel != nil {
			cancelOld = s.sessionCancel
			s.sessionCtx, s.sessionCancel = context.WithCancel(context.Background())
		}
		return nil
	})
	if !found {
		return domain.ErrSessionUnknown
	}
	if cancelOld != nil {
		cancelOld()
	}
	s.emit(EventRemoteStatusChanged, s.Status(ctx))
	return nil
}

// RevokeAllSessions revokes every device token and drops all active remote streams.
func (s *Service) RevokeAllSessions(ctx context.Context) error {
	var cancelOld context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.sessions {
			s.sessions[i].session.Revoked = true
			s.sessions[i].tokenHash = ""
		}
		if s.sessionCancel != nil {
			cancelOld = s.sessionCancel
			s.sessionCtx, s.sessionCancel = context.WithCancel(context.Background())
		}
		return nil
	})
	if cancelOld != nil {
		cancelOld()
	}
	s.emit(EventRemoteStatusChanged, s.Status(ctx))
	return nil
}

// Shutdown cleanly stops the remote listener and drops all remote sessions
// during daemon shutdown.
func (s *Service) Shutdown(ctx context.Context) error {
	return s.stopListener(ctx, true)
}

func (s *Service) strategyForTransport(mode domain.TransportMode) RemoteTransportProvider {
	for _, p := range s.providers {
		if p.MatchesTransport(mode) {
			return p
		}
	}
	return nil
}

func (s *Service) startWithStrategy(
	ctx context.Context,
	cfg domain.Config,
	dec domain.BindDecision,
	strategy RemoteTransportProvider,
) error {
	sessCtx, sessCancel := context.WithCancel(context.Background())
	handler := s.remoteHandler()
	ep, err := strategy.Start(ctx, cfg, dec, handler, sessCtx)
	if err != nil {
		sessCancel()
		return err
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.cfg = cfg
		s.running = true
		s.activeProvider = ep.Provider
		s.isHTTPS = ep.IsHTTPS
		s.listenAddr = ep.ListenAddr
		s.accessHost = ep.AccessHost
		s.accessURL = ep.AccessURL
		s.httpsURL = ep.HTTPSURL
		s.httpsWarning = ep.HTTPSWarning
		s.warning = ep.Warning
		s.activeStop = ep.Stop
		s.sessionCtx = sessCtx
		s.sessionCancel = sessCancel
		return nil
	})
	return nil
}

func (s *Service) stopListener(ctx context.Context, revokeSessions bool) error {
	var (
		stopFn     func(context.Context) error
		cancelSess context.CancelFunc
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		stopFn = s.activeStop
		cancelSess = s.sessionCancel
		s.activeStop = nil
		s.sessionCancel = nil
		s.sessionCtx = nil
		s.running = false
		s.isHTTPS = false
		s.listenAddr = ""
		s.accessHost = ""
		s.accessURL = ""
		s.httpsURL = ""
		s.httpsWarning = ""
		if revokeSessions {
			for i := range s.sessions {
				s.sessions[i].session.Revoked = true
				s.sessions[i].tokenHash = ""
			}
		}
		return nil
	})
	if cancelSess != nil {
		cancelSess()
	}
	if stopFn != nil {
		return stopFn(ctx)
	}
	return nil
}

// remoteHandler serves the mobile-friendly PWA and enforces strict device-token
// + Tailscale authentication on every /api/v1/* endpoint.
func (s *Service) remoteHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Remote CORS strictly limited to tailnet/bound host origins.
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			var host string
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				host = s.accessHost
				return nil
			})
			if !domain.DecideRemoteOrigin(origin, host) {
				writeRemoteError(w, http.StatusForbidden, "origin_not_allowed", "cross-origin request blocked by remote tailscale policy")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-File-Name, X-Conduit-Actor")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// Remote pairing bootstrap endpoints.
		switch r.URL.Path {
		case "/api/v1/bootstrap":
			s.handleRemoteBootstrap(w, r)
			return
		case "/api/v1/remote/pair":
			s.handleRemotePair(w, r)
			return
		case "/api/v1/remote/logout":
			s.handleRemoteLogout(w, r)
			return
		case "/api/v1/remote/me":
			s.handleRemoteMe(w, r)
			return
		}

		// All other /api/v1/* endpoints MUST pass remote auth before touching the daemon!
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			// Single-use WS tickets on /api/v1/events are already authenticated by
			// POST /api/v1/ws-tickets (which required valid remote auth).
			allowWSTicket := r.URL.Path == "/api/v1/events" && strings.TrimSpace(r.URL.Query().Get("ticket")) != ""
			var matchedSess *domain.DeviceSession
			if !allowWSTicket {
				sess, err := s.authenticateRequest(r)
				if err != nil {
					writeRemoteError(w, http.StatusUnauthorized, "remote_unauthorized", err.Error())
					return
				}
				matchedSess = sess
			}

			var (
				apiHandler http.Handler
				sessCtx    context.Context
			)
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				apiHandler = s.apiHandler
				sessCtx = s.sessionCtx
				return nil
			})
			if apiHandler == nil {
				writeRemoteError(w, http.StatusServiceUnavailable, "daemon_unavailable", "daemon API handler is unavailable")
				return
			}

			// Forward authenticated request into the daemon API with the internal
			// local bearer token and bound to the revocable remote session context.
			fwdCtx := r.Context()
			if sessCtx != nil {
				var cancel context.CancelFunc
				fwdCtx, cancel = mergeCancel(r.Context(), sessCtx)
				defer cancel()
			}
			fwd := r.Clone(fwdCtx)
			// Remote Origin has already been strictly validated by DecideRemoteOrigin
			// above; delete it before forwarding into the local loopback router so
			// WebSocket upgrades from verified Tailscale origins succeed cleanly.
			fwd.Header.Del("Origin")
			if s.localAuthToken != nil {
				if tok := s.localAuthToken(); tok != "" {
					fwd.Header.Set("Authorization", "Bearer "+tok)
				}
			}
			if matchedSess != nil {
				fwd.Header.Set("X-Conduit-Remote-Session", matchedSess.ID)
			}
			apiHandler.ServeHTTP(w, fwd)
			return
		}

		// Serve embedded mobile-friendly React PWA assets (index.html, JS/CSS,
		// manifest.webmanifest, sw.js). Never exposes daemon data without auth.
		if s.spaHandler != nil {
			s.spaHandler.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func (s *Service) handleRemoteBootstrap(w http.ResponseWriter, r *http.Request) {
	authenticated := false
	if _, err := s.authenticateRequest(r); err == nil {
		authenticated = true
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"http_url":             "",
		"auth_token":           "",
		"instance_id":          s.instanceID,
		"locale":               "en",
		"mode":                 "remote",
		"remote_authenticated": authenticated,
		"machine_name":         s.machineName,
	})
}

func (s *Service) handleRemotePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeRemoteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	clientIP := remoteClientIP(r)
	if allowed, retryAfter := s.pairLimiter.Check(clientIP); !allowed {
		secs := int(retryAfter.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeRemoteError(w, http.StatusTooManyRequests, "rate_limited", domain.ErrRateLimited.Error())
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeRemoteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON payload")
		return
	}
	sess, err := s.authenticateToken(strings.TrimSpace(body.Token), r.Header.Get("Tailscale-User-Login"), r.RemoteAddr)
	if err != nil {
		s.pairLimiter.RecordFailure(clientIP)
		writeRemoteError(w, http.StatusUnauthorized, "remote_unauthorized", err.Error())
		return
	}
	s.pairLimiter.Reset(clientIP)
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     remoteSessionCookieName,
		Value:    strings.TrimSpace(body.Token),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS,
		MaxAge:   7 * 24 * 3600,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"authenticated": true,
		"session":       sess,
		"machine_name":  s.machineName,
	})
}

func remoteClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if first := strings.TrimSpace(parts[0]); first != "" {
			return first
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Service) handleRemoteLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     remoteSessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"authenticated": false})
}

func (s *Service) handleRemoteMe(w http.ResponseWriter, r *http.Request) {
	sess, err := s.authenticateRequest(r)
	if err != nil {
		writeRemoteError(w, http.StatusUnauthorized, "remote_unauthorized", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"authenticated": true,
		"session":       sess,
		"machine_name":  s.machineName,
		"instance_id":   s.instanceID,
	})
}

func (s *Service) authenticateRequest(r *http.Request) (*domain.DeviceSession, error) {
	token := ""
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		token = strings.TrimSpace(auth[7:])
	}
	if token == "" {
		if cookie, err := r.Cookie(remoteSessionCookieName); err == nil {
			token = strings.TrimSpace(cookie.Value)
		}
	}
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	return s.authenticateToken(token, r.Header.Get("Tailscale-User-Login"), r.RemoteAddr)
}

func (s *Service) authenticateToken(token, tsUser, remoteAddr string) (*domain.DeviceSession, error) {
	providedHash := domain.HashToken(token)
	var (
		matched *domain.DeviceSession
		dec     domain.AuthDecision
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		hashes := make([]string, len(s.sessions))
		for i, st := range s.sessions {
			if !st.session.Revoked {
				hashes[i] = st.tokenHash
			}
		}
		dec = domain.DecideRemoteAuth(domain.AuthFacts{
			Enabled:               s.cfg.Enabled && s.running,
			RequireDeviceToken:    s.cfg.RequireDeviceToken,
			ProvidedTokenHash:     providedHash,
			ActiveTokenHashes:     hashes,
			AllowedTailscaleUsers: s.cfg.AllowedTailscaleUsers,
			TailscaleUserHeader:   tsUser,
		})
		if dec.Kind == domain.AuthAllowed && dec.MatchedIndex >= 0 && dec.MatchedIndex < len(s.sessions) {
			s.sessions[dec.MatchedIndex].session.LastSeenAt = s.now().UTC()
			if remoteAddr != "" {
				s.sessions[dec.MatchedIndex].session.RemoteAddr = remoteAddr
			}
			if dec.TailscaleUser != "" {
				s.sessions[dec.MatchedIndex].session.TailscaleUser = dec.TailscaleUser
			}
			copySess := s.sessions[dec.MatchedIndex].session
			matched = &copySess
		}
		return nil
	})
	if dec.Kind != domain.AuthAllowed {
		return nil, fmt.Errorf("%w: %s", domain.ErrUnauthorized, dec.Reason)
	}
	return matched, nil
}

func (s *Service) activeSessionsLocked() []domain.DeviceSession {
	out := make([]domain.DeviceSession, 0, len(s.sessions))
	for _, st := range s.sessions {
		if !st.session.Revoked {
			out = append(out, st.session)
		}
	}
	return out
}

func (s *Service) machinesLocked(tsInfo domain.TailscaleInfo) []domain.MachineDescriptor {
	endpoint := s.accessURL
	if endpoint == "" && tsInfo.DNSName != "" {
		endpoint = fmt.Sprintf("http://%s:%d", tsInfo.DNSName, s.cfg.Port)
	}
	return []domain.MachineDescriptor{
		{
			MachineID:  "local-" + s.machineName,
			InstanceID: s.instanceID,
			Name:       s.machineName,
			Endpoint:   endpoint,
			Transport:  s.cfg.Transport,
			Online:     true,
			Self:       true,
		},
	}
}

func (s *Service) loadPersistedConfig() {
	if s.dataDir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(s.dataDir, remoteConfigFileName))
	if err != nil {
		return
	}
	var saved domain.Config
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	// Safety invariant: remote listener ALWAYS starts disabled on daemon restart
	// until explicitly re-enabled (or opt-in), preventing surprise open ports.
	saved.Enabled = false
	if saved.Transport == "" {
		saved.Transport = domain.TransportTailscaleInterface
	}
	if saved.Port == 0 {
		saved.Port = domain.DefaultRemotePort
	}
	s.cfg = saved
}

func (s *Service) persistConfig(cfg domain.Config) {
	if s.dataDir == "" {
		return
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(s.dataDir, remoteConfigFileName), data, 0o600)
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func generateRandomToken() (string, error) {
	var buf [24]byte
	if _, err := io.ReadFull(rand.Reader, buf[:]); err != nil {
		return "", fmt.Errorf("generate remote device token: %w", err)
	}
	return "cnd_rem_" + base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func mergeCancel(reqCtx, sessCtx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(reqCtx)
	stop := context.AfterFunc(sessCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func writeRemoteError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}
