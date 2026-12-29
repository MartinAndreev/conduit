// Package remote implements Conduit's CON-22 optional Tailscale remote access
// listener, revocable device pairing tokens, immediate session revocation on
// disable, mobile PWA serving, and Stage-2 multi-machine descriptors.
package remote

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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
	remoteSessionsFileName   = "remote-sessions.json"
)

type storedSession struct {
	session     domain.DeviceSession
	tokenHash   string
	pairingHash string
	ctx         context.Context
	cancel      context.CancelFunc
}

type persistedSessionRecord struct {
	Session   domain.DeviceSession `json:"session"`
	TokenHash string               `json:"token_hash"`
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
	s.loadPersistedSessions()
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
	pairExp := now.Add(domain.DefaultPairingTTL)
	preview := rawToken
	if len(preview) > 10 {
		preview = preview[:6] + "••••" + preview[len(preview)-4:]
	}
	sess := domain.DeviceSession{
		ID:               sessID,
		Label:            lbl,
		TokenPreview:     preview,
		Paired:           false,
		CreatedAt:        now,
		LastSeenAt:       now,
		PairingExpiresAt: &pairExp,
	}
	pairHash := domain.HashToken(rawToken)
	sCtx, sCancel := context.WithCancel(context.Background())
	var accessURL string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.sessions = append(s.sessions, storedSession{
			session:     sess,
			pairingHash: pairHash,
			ctx:         sCtx,
			cancel:      sCancel,
		})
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
// remote WS connections belonging to that session (and active ticket streams).
func (s *Service) RevokeSession(ctx context.Context, sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	found := false
	var cancelSess context.CancelFunc
	var cancelStream context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.sessions {
			if s.sessions[i].session.ID == sid {
				s.sessions[i].session.Revoked = true
				s.sessions[i].tokenHash = ""
				s.sessions[i].pairingHash = ""
				cancelSess = s.sessions[i].cancel
				s.sessions[i].cancel = nil
				found = true
				break
			}
		}
		// Rotate shared remote stream context too so any WS opened via a
		// ticket minted by the revoked session is terminated immediately.
		if found && s.sessionCancel != nil {
			cancelStream = s.sessionCancel
			s.sessionCtx, s.sessionCancel = context.WithCancel(context.Background())
		}
		return nil
	})
	if !found {
		return domain.ErrSessionUnknown
	}
	if cancelSess != nil {
		cancelSess()
	}
	if cancelStream != nil {
		cancelStream()
	}
	s.persistSessions()
	s.emit(EventRemoteStatusChanged, s.Status(ctx))
	return nil
}

// RevokeAllSessions revokes every device token and drops all active remote streams.
func (s *Service) RevokeAllSessions(ctx context.Context) error {
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.sessions {
			s.sessions[i].session.Revoked = true
			s.sessions[i].tokenHash = ""
			s.sessions[i].pairingHash = ""
			if s.sessions[i].cancel != nil {
				cancels = append(cancels, s.sessions[i].cancel)
				s.sessions[i].cancel = nil
			}
		}
		if s.sessionCancel != nil {
			cancels = append(cancels, s.sessionCancel)
			s.sessionCtx, s.sessionCancel = context.WithCancel(context.Background())
		}
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
	s.persistSessions()
	s.emit(EventRemoteStatusChanged, s.Status(ctx))
	return nil
}

// Shutdown cleanly stops the remote listener and drops all active remote
// streams during daemon shutdown while preserving persisted paired sessions.
func (s *Service) Shutdown(ctx context.Context) error {
	return s.stopListener(ctx, false)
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
				s.sessions[i].pairingHash = ""
				if s.sessions[i].cancel != nil {
					s.sessions[i].cancel()
					s.sessions[i].cancel = nil
				}
			}
		}
		return nil
	})
	if revokeSessions {
		s.persistSessions()
	}
	if cancelSess != nil {
		cancelSess()
	}
	if stopFn != nil {
		return stopFn(ctx)
	}
	return nil
}

// remoteHandler serves the mobile-friendly PWA and enforces strict device-token
// + endpoint allowlist + origin checks on every /api/v1/* request.
func (s *Service) remoteHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if decision := domain.DecideRemotePanelPage(r.Method, r.URL.Path); decision.Kind != domain.PanelPageNo {
			s.serveRemotePanelPage(w, r, decision)
			return
		}

		// Remote CORS strictly limited to the bound remote host (never blanket *.ts.net).
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			var allowedHosts []string
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				if s.accessHost != "" {
					allowedHosts = append(allowedHosts, s.accessHost)
				}
				if s.cfg.Transport == domain.TransportLoopbackTest {
					allowedHosts = append(allowedHosts, "127.0.0.1", "localhost")
				}
				return nil
			})
			if !domain.DecideRemoteOrigin(origin, allowedHosts...) {
				writeRemoteError(w, http.StatusForbidden, "origin_not_allowed", "cross-origin request blocked by remote access policy")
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

		// All other /api/v1/* endpoints MUST pass both endpoint allowlist AND remote auth!
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if allowed, reason := domain.DecideRemoteEndpoint(r.Method, r.URL.Path); !allowed {
				writeRemoteError(w, http.StatusForbidden, "remote_endpoint_forbidden", reason)
				return
			}

			// Single-use WS tickets on /api/v1/events are validated by the daemon's
			// TicketStore.Consume. Never inject the daemon master bearer token when
			// forwarding a ticket-authenticated WebSocket upgrade!
			allowWSTicket := r.URL.Path == "/api/v1/events" && strings.TrimSpace(r.URL.Query().Get("ticket")) != ""
			var (
				matchedSess    *domain.DeviceSession
				perSessionCtx  context.Context
			)
			if !allowWSTicket {
				sess, sctx, err := s.authenticateRequestWithContext(r)
				if err != nil {
					writeRemoteError(w, http.StatusUnauthorized, "remote_unauthorized", err.Error())
					return
				}
				matchedSess = sess
				perSessionCtx = sctx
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

			// Forward authenticated request bound to both the remote listener's
			// revocable stream context and the specific device session context.
			fwdCtx := r.Context()
			if sessCtx != nil {
				var cancel context.CancelFunc
				fwdCtx, cancel = mergeCancel(fwdCtx, sessCtx)
				defer cancel()
			}
			if perSessionCtx != nil {
				var cancel context.CancelFunc
				fwdCtx, cancel = mergeCancel(fwdCtx, perSessionCtx)
				defer cancel()
			}
			fwd := r.Clone(fwdCtx)
			// Remote Origin has already been strictly validated by DecideRemoteOrigin
			// above; delete it before forwarding into the local loopback router so
			// WebSocket upgrades from verified remote origins succeed cleanly.
			fwd.Header.Del("Origin")
			if allowWSTicket {
				// CRITICAL: strip any Authorization header so authenticateWS MUST
				// verify & consume the single-use WS ticket!
				fwd.Header.Del("Authorization")
			} else if s.localAuthToken != nil {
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

// serveRemotePanelPage forwards a file of a plugin panel without the daemon
// token, so the request can reach nothing but what its ticket opens.
func (s *Service) serveRemotePanelPage(w http.ResponseWriter, r *http.Request, decision domain.PanelPageDecision) {
	if decision.Kind != domain.PanelPageAllowed {
		writeRemoteError(w, http.StatusForbidden, "remote_endpoint_forbidden", decision.Reason)
		return
	}
	var apiHandler http.Handler
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		apiHandler = s.apiHandler
		return nil
	})
	if apiHandler == nil {
		writeRemoteError(w, http.StatusServiceUnavailable, "daemon_unavailable", "daemon API handler is unavailable")
		return
	}
	fwd := r.Clone(r.Context())
	for _, name := range []string{"Authorization", "Cookie", "Origin", "X-Forwarded-Host"} {
		fwd.Header.Del(name)
	}
	apiHandler.ServeHTTP(w, fwd)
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
	clientIP := s.remoteClientIP(r)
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
	rawToken := strings.TrimSpace(body.Token)
	tsUser := s.trustedTailscaleUser(r)
	sess, sessionSecret, err := s.exchangePairingToken(rawToken, tsUser, r.RemoteAddr)
	if err != nil {
		s.pairLimiter.RecordFailure(clientIP)
		writeRemoteError(w, http.StatusUnauthorized, "remote_unauthorized", err.Error())
		return
	}
	s.pairLimiter.Reset(clientIP)
	isHTTPS := r.TLS != nil || (s.isCloudflareActive() && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
	http.SetCookie(w, &http.Cookie{
		Name:     remoteSessionCookieName,
		Value:    sessionSecret,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS,
		MaxAge:   int(domain.DefaultSessionTTL.Seconds()),
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"authenticated": true,
		"session":       sess,
		"session_token": sessionSecret,
		"machine_name":  s.machineName,
	})
}

func (s *Service) isCloudflareActive() bool {
	var cf bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cf = s.activeProvider == domain.ProviderCloudflare
		return nil
	})
	return cf
}

func (s *Service) trustedTailscaleUser(r *http.Request) string {
	var trust bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		// Tailscale-User-Login is only trustworthy when injected locally by `tailscale serve`.
		trust = s.isHTTPS && (s.cfg.Transport == domain.TransportTailscaleInterface || s.cfg.Transport == domain.TransportTSNet)
		return nil
	})
	if !trust {
		return ""
	}
	return strings.TrimSpace(r.Header.Get("Tailscale-User-Login"))
}

func (s *Service) remoteClientIP(r *http.Request) string {
	if s.isCloudflareActive() {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			if first := strings.TrimSpace(parts[0]); first != "" {
				return first
			}
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Service) exchangePairingToken(rawToken, tsUser, remoteAddr string) (*domain.DeviceSession, string, error) {
	if rawToken == "" {
		return nil, "", fmt.Errorf("%w: pairing token is required", domain.ErrUnauthorized)
	}
	providedHash := domain.HashToken(rawToken)
	now := s.now().UTC()
	newSecret, err := generateRandomToken()
	if err != nil {
		return nil, "", err
	}
	newHash := domain.HashToken(newSecret)
	sessionExp := now.Add(domain.DefaultSessionTTL)

	var matched *domain.DeviceSession
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if !s.cfg.Enabled || !s.running {
			return nil
		}
		for i := range s.sessions {
			st := &s.sessions[i]
			if st.session.Revoked || st.pairingHash == "" {
				continue
			}
			if st.session.PairingExpiresAt != nil && now.After(*st.session.PairingExpiresAt) {
				st.pairingHash = ""
				continue
			}
			if len(providedHash) == len(st.pairingHash) &&
				subtle.ConstantTimeCompare([]byte(providedHash), []byte(st.pairingHash)) == 1 {
				// Consume single-use pairing token and mint a fresh device session secret.
				st.pairingHash = ""
				st.tokenHash = newHash
				st.session.Paired = true
				st.session.PairingExpiresAt = nil
				st.session.ExpiresAt = &sessionExp
				st.session.LastSeenAt = now
				if remoteAddr != "" {
					st.session.RemoteAddr = remoteAddr
				}
				if tsUser != "" {
					st.session.TailscaleUser = tsUser
				}
				if st.ctx == nil {
					st.ctx, st.cancel = context.WithCancel(context.Background())
				}
				cp := st.session
				matched = &cp
				return nil
			}
		}
		return nil
	})
	if matched == nil {
		return nil, "", fmt.Errorf("%w: invalid, expired, or already-used pairing token", domain.ErrUnauthorized)
	}
	s.persistSessions()
	s.emit(EventRemoteStatusChanged, s.Status(context.Background()))
	return matched, newSecret, nil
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
	sess, _, err := s.authenticateRequestWithContext(r)
	return sess, err
}

func (s *Service) authenticateRequestWithContext(r *http.Request) (*domain.DeviceSession, context.Context, error) {
	token := ""
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		token = strings.TrimSpace(auth[7:])
	}
	if token == "" {
		if cookie, err := r.Cookie(remoteSessionCookieName); err == nil {
			token = strings.TrimSpace(cookie.Value)
		}
	}
	// Never accept bearer/session secrets in URL query parameters (prevents log/referrer leaks).
	return s.authenticateTokenWithContext(token, s.trustedTailscaleUser(r), r.RemoteAddr)
}

func (s *Service) authenticateTokenWithContext(token, tsUser, remoteAddr string) (*domain.DeviceSession, context.Context, error) {
	providedHash := domain.HashToken(token)
	now := s.now().UTC()
	var (
		matched *domain.DeviceSession
		sctx    context.Context
		dec     domain.AuthDecision
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		hashes := make([]string, len(s.sessions))
		for i, st := range s.sessions {
			if st.session.Revoked || st.tokenHash == "" {
				continue
			}
			if st.session.ExpiresAt != nil && now.After(*st.session.ExpiresAt) {
				continue
			}
			hashes[i] = st.tokenHash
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
			st := &s.sessions[dec.MatchedIndex]
			st.session.LastSeenAt = now
			if remoteAddr != "" {
				st.session.RemoteAddr = remoteAddr
			}
			if dec.TailscaleUser != "" {
				st.session.TailscaleUser = dec.TailscaleUser
			}
			copySess := st.session
			matched = &copySess
			sctx = st.ctx
		}
		return nil
	})
	if dec.Kind != domain.AuthAllowed {
		return nil, nil, fmt.Errorf("%w: %s", domain.ErrUnauthorized, dec.Reason)
	}
	return matched, sctx, nil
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
	target := filepath.Join(s.dataDir, remoteConfigFileName)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err == nil {
		_ = os.Rename(tmp, target)
	}
}

func (s *Service) loadPersistedSessions() {
	if s.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, remoteSessionsFileName))
	if err != nil {
		return
	}
	var records []persistedSessionRecord
	if json.Unmarshal(raw, &records) != nil {
		return
	}
	now := s.now().UTC()
	loaded := make([]storedSession, 0, len(records))
	for _, rec := range records {
		if rec.Session.Revoked || rec.TokenHash == "" {
			continue
		}
		if rec.Session.ExpiresAt != nil && now.After(*rec.Session.ExpiresAt) {
			continue
		}
		sCtx, sCancel := context.WithCancel(context.Background())
		loaded = append(loaded, storedSession{
			session:   rec.Session,
			tokenHash: rec.TokenHash,
			ctx:       sCtx,
			cancel:    sCancel,
		})
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.sessions = loaded
		return nil
	})
}

func (s *Service) persistSessions() {
	if s.dataDir == "" {
		return
	}
	now := s.now().UTC()
	var records []persistedSessionRecord
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, st := range s.sessions {
			if st.session.Revoked || st.tokenHash == "" {
				continue
			}
			if st.session.ExpiresAt != nil && now.After(*st.session.ExpiresAt) {
				continue
			}
			records = append(records, persistedSessionRecord{
				Session:   st.session,
				TokenHash: st.tokenHash,
			})
		}
		return nil
	})
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return
	}
	target := filepath.Join(s.dataDir, remoteSessionsFileName)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err == nil {
		_ = os.Rename(tmp, target)
	}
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
