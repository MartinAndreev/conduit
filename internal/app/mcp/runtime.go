// Package mcp composes Conduit's internal capability-scoped MCP session
// runtime: per-process flocked runtime directories (through the Transport port),
// ephemeral per-session leases with kernel peer-PID + start-time ancestry
// binding, sliding idle TTLs, immediate revocation, policy enforcement via
// internal/mcp/rules, and redacted audit event journaling.
package mcp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/protocol"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	DefaultIdleTTL           = 30 * time.Minute
	DefaultMaxAbsoluteTTL    = 24 * time.Hour
	DefaultMaxAuthConns      = 4
	DefaultMaxPreAuthConns   = 8
	DefaultPreAuthTimeout    = 1 * time.Second
	DefaultAuditMaxTextBytes = 16 * 1024
	DefaultAuditWriteTimeout = 2 * time.Second
	defaultReapInterval      = 30 * time.Second
	pidAttachWaitBudget      = 250 * time.Millisecond

	EventToolCallStarted   = "mcp.tool_call.started"
	EventToolCallCompleted = "mcp.tool_call.completed"
	EventToolCallDenied    = "mcp.tool_call.denied"
)

// Config configures one owner process's MCP Runtime.
type Config struct {
	DataDir                string
	Transport              Transport
	Registry               *tools.Registry
	Events                 events.Appender
	PublishLive            func(kind string, payload any)
	Redactor               redaction.Redactor
	Now                    func() time.Time
	NewID                  func(prefix string) (string, error)
	Random                 io.Reader
	HomeDir                func() (string, error)
	DefaultIdleTTL         time.Duration
	MaxAbsoluteTTL         time.Duration
	MaxAuthConns           int
	MaxPreAuthConns        int
	PreAuthTimeout         time.Duration
	PolicyErrorAsToolError bool
}

// Runtime owns the per-process flocked runtime directory and all active
// per-session MCP leases for one Conduit process (`conduit run` or `conduit daemon`).
type Runtime struct {
	transport              Transport
	ownerRoot              OwnerRoot
	registry               *tools.Registry
	events                 events.Appender
	publishLive            func(kind string, payload any)
	redactor               redaction.Redactor
	now                    func() time.Time
	newID                  func(prefix string) (string, error)
	random                 io.Reader
	homeDir                func() (string, error)
	defaultIdleTTL         time.Duration
	maxAbsoluteTTL         time.Duration
	maxAuthConns           int
	maxPreAuthConns        int
	preAuthTimeout         time.Duration
	policyErrorAsToolError bool

	reaperCancel context.CancelFunc
	reaperDone   chan struct{}

	mu     sync.Mutex
	closed bool
	leases map[domain.LeaseID]*activeLease
	// toolWatchers has one channel for each connected session.
	toolWatchers map[chan struct{}]struct{}
}

// OpenLeaseRequest describes one ephemeral MCP session lease to mint.
type OpenLeaseRequest struct {
	BotID                    string
	Role                     domain.Role
	ScopeKind                domain.ScopeKind
	ProjectID                string
	ThreadID                 string
	WorktreeID               string
	RunID                    string
	AttemptID                string
	BaseCommit               string
	SessionID                string
	ExtraAllowedCapabilities []domain.Capability
	DeniedCapabilities       []domain.Capability
	ExtraApprovalRequired    []domain.Capability
	RequireActiveTurn        bool
	RunTimeout               time.Duration
	RequireHarnessPID        bool
}

// LeaseHandle controls one active per-session MCP lease and its private socket.
type LeaseHandle struct {
	rt    *Runtime
	lease *activeLease
}

type activeLease struct {
	rt                *Runtime
	spec              domain.SessionLease
	token             string
	endpoint          SessionEndpoint
	requireHarnessPID bool
	maxDeadline       time.Time
	preAuthSem        chan struct{}

	leaseCtx    context.Context
	leaseCancel context.CancelFunc
	pidReady    chan struct{}

	mu             sync.Mutex
	revoked        bool
	revokedReason  string
	expiresAt      time.Time
	harnessPID     int
	harnessStart   int64
	pidClosed      bool
	activeIntentID string
	adapterTurnID  string
	authConns      map[net.Conn]struct{}

	acceptWG sync.WaitGroup
	connWG   sync.WaitGroup
}

// NewRuntime initializes the per-process flocked MCP runtime directory through
// cfg.Transport and starts the background expired-lease reaper.
func NewRuntime(cfg Config) (*Runtime, error) {
	if cfg.Transport == nil {
		return nil, errors.New("app/mcp: transport port is required")
	}
	if cfg.Registry == nil {
		return nil, errors.New("app/mcp: tool registry is required")
	}
	ownerRoot, err := cfg.Transport.OpenOwnerRoot(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	newIDFn := cfg.NewID
	if newIDFn == nil {
		newIDFn = id.New
	}
	randReader := cfg.Random
	if randReader == nil {
		randReader = rand.Reader
	}
	homeFn := cfg.HomeDir
	if homeFn == nil {
		homeFn = os.UserHomeDir
	}
	red := cfg.Redactor
	if red == nil {
		red = redaction.Policy{}
	}
	idleTTL := cfg.DefaultIdleTTL
	if idleTTL <= 0 {
		idleTTL = DefaultIdleTTL
	}
	maxTTL := cfg.MaxAbsoluteTTL
	if maxTTL <= 0 {
		maxTTL = DefaultMaxAbsoluteTTL
	}
	maxConns := cfg.MaxAuthConns
	if maxConns <= 0 {
		maxConns = DefaultMaxAuthConns
	}
	maxPreAuth := cfg.MaxPreAuthConns
	if maxPreAuth <= 0 {
		maxPreAuth = DefaultMaxPreAuthConns
	}
	preAuth := cfg.PreAuthTimeout
	if preAuth <= 0 {
		preAuth = DefaultPreAuthTimeout
	}

	reaperCtx, reaperCancel := context.WithCancel(context.Background())
	rt := &Runtime{
		transport:              cfg.Transport,
		ownerRoot:              ownerRoot,
		registry:               cfg.Registry,
		events:                 cfg.Events,
		publishLive:            cfg.PublishLive,
		redactor:               red,
		now:                    nowFn,
		newID:                  newIDFn,
		random:                 randReader,
		homeDir:                homeFn,
		defaultIdleTTL:         idleTTL,
		maxAbsoluteTTL:         maxTTL,
		maxAuthConns:           maxConns,
		maxPreAuthConns:        maxPreAuth,
		preAuthTimeout:         preAuth,
		policyErrorAsToolError: cfg.PolicyErrorAsToolError,
		reaperCancel:           reaperCancel,
		reaperDone:             make(chan struct{}),
		leases:                 make(map[domain.LeaseID]*activeLease),
		toolWatchers:           make(map[chan struct{}]struct{}),
	}
	go rt.runReaper(reaperCtx)
	return rt, nil
}

func (r *Runtime) BaseRoot() string          { return r.ownerRoot.BaseRoot() }
func (r *Runtime) OwnerDir() string          { return r.ownerRoot.OwnerDir() }
func (r *Runtime) Registry() *tools.Registry { return r.registry }

// ToolsChanged tells all connected sessions to list their tools again.
func (r *Runtime) ToolsChanged() {
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		for watcher := range r.toolWatchers {
			select {
			case watcher <- struct{}{}:
			default:
			}
		}
		return nil
	})
}

func (r *Runtime) watchTools() (changed chan struct{}, stop func()) {
	changed = make(chan struct{}, 1)
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		r.toolWatchers[changed] = struct{}{}
		return nil
	})
	return changed, func() {
		_ = lockscope.WithMutexLock(&r.mu, func() error {
			delete(r.toolWatchers, changed)
			return nil
		})
	}
}

// OpenLease validates role/scope, mints a 256-bit ephemeral token, binds a
// private per-session 0700 dir and 0600 socket, and starts serving.
func (r *Runtime) OpenLease(ctx context.Context, req OpenLeaseRequest) (*LeaseHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	roleSpec, ok := rules.RolePolicy(req.Role)
	if !ok {
		return nil, fmt.Errorf("%w: unknown or empty bot role %q", domain.ErrInvalidLease, req.Role)
	}
	if !domain.ValidScopeKind(req.ScopeKind) {
		return nil, fmt.Errorf("%w: invalid scope kind %q", domain.ErrInvalidLease, req.ScopeKind)
	}
	if req.ScopeKind == domain.ScopeProjectThread && strings.TrimSpace(req.ProjectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required for project_thread scope", domain.ErrInvalidLease)
	}
	botID := strings.TrimSpace(req.BotID)
	if botID == "" {
		botID = "@" + string(req.Role)
	}

	allowed := slices.Clone(roleSpec.Allowed)
	if req.ScopeKind == domain.ScopeGlobalHome {
		allowed = append(allowed, rules.GlobalHomeCapabilities()...)
	}
	for _, cap := range req.ExtraAllowedCapabilities {
		if cap == domain.CapPRMerge || cap == "" {
			continue
		}
		if req.Role == domain.RoleAssistant && cap == domain.CapTerminalExec {
			continue
		}
		if !slices.Contains(allowed, cap) {
			allowed = append(allowed, cap)
		}
	}
	deniedCaps := slices.Clone(req.DeniedCapabilities)
	if req.Role == domain.RoleAssistant && !slices.Contains(deniedCaps, domain.CapTerminalExec) {
		deniedCaps = append(deniedCaps, domain.CapTerminalExec)
	}
	approvalReq := slices.Clone(roleSpec.ApprovalRequired)
	for _, cap := range req.ExtraApprovalRequired {
		if cap != "" && !slices.Contains(approvalReq, cap) {
			approvalReq = append(approvalReq, cap)
		}
	}

	rawLeaseID, err := r.newID("mcplease")
	if err != nil {
		return nil, fmt.Errorf("allocate mcp lease id: %w", err)
	}
	token, err := generateToken(r.random)
	if err != nil {
		return nil, err
	}
	shortDir, err := generateShortHex(r.random, 4)
	if err != nil {
		return nil, err
	}

	now := r.now()
	ttl := r.defaultIdleTTL
	if req.RunTimeout > 0 {
		candidate := req.RunTimeout + 5*time.Minute
		if candidate > ttl {
			ttl = candidate
		}
	}
	if ttl > r.maxAbsoluteTTL {
		ttl = r.maxAbsoluteTTL
	}
	expiresAt := now.Add(ttl)
	maxDeadline := now.Add(r.maxAbsoluteTTL)

	var alreadyClosed bool
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		alreadyClosed = r.closed
		return nil
	})
	if alreadyClosed {
		return nil, errors.New("app/mcp: runtime is shut down")
	}

	ep, err := r.ownerRoot.OpenSessionEndpoint(shortDir)
	if err != nil {
		return nil, err
	}

	leaseCtx, leaseCancel := context.WithCancel(context.Background())
	al := &activeLease{
		rt: r,
		spec: domain.SessionLease{
			ID: domain.LeaseID(rawLeaseID),
			SessionIdentity: domain.SessionIdentity{
				BotID:      botID,
				Role:       req.Role,
				ScopeKind:  req.ScopeKind,
				ProjectID:  strings.TrimSpace(req.ProjectID),
				ThreadID:   strings.TrimSpace(req.ThreadID),
				WorktreeID: strings.TrimSpace(req.WorktreeID),
				RunID:      strings.TrimSpace(req.RunID),
				AttemptID:  strings.TrimSpace(req.AttemptID),
				BaseCommit: strings.TrimSpace(req.BaseCommit),
				SessionID:  strings.TrimSpace(req.SessionID),
			},
			AllowedCapabilities:          allowed,
			DeniedCapabilities:           deniedCaps,
			ApprovalRequiredCapabilities: approvalReq,
			RequireActiveTurn:            req.RequireActiveTurn,
			CreatedAt:                    now,
			ExpiresAt:                    expiresAt,
		},
		token:             token,
		endpoint:          ep,
		requireHarnessPID: req.RequireHarnessPID,
		maxDeadline:       maxDeadline,
		preAuthSem:        make(chan struct{}, r.maxPreAuthConns),
		leaseCtx:          leaseCtx,
		leaseCancel:       leaseCancel,
		pidReady:          make(chan struct{}),
		expiresAt:         expiresAt,
		authConns:         make(map[net.Conn]struct{}),
	}

	err = lockscope.WithMutexLock(&r.mu, func() error {
		if r.closed {
			return errors.New("app/mcp: runtime is shut down")
		}
		r.leases[al.spec.ID] = al
		return nil
	})
	if err != nil {
		leaseCancel()
		_ = ep.Close()
		return nil, err
	}

	al.acceptWG.Add(1)
	go al.acceptLoop()

	return &LeaseHandle{rt: r, lease: al}, nil
}

// Shutdown stops the reaper, revokes all active leases concurrently within ctx,
// and closes the flocked owner directory.
func (r *Runtime) Shutdown(ctx context.Context) error {
	var snapshot []*activeLease
	var alreadyClosed bool
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		if r.closed {
			alreadyClosed = true
			return nil
		}
		r.closed = true
		snapshot = make([]*activeLease, 0, len(r.leases))
		for _, al := range r.leases {
			snapshot = append(snapshot, al)
		}
		r.leases = make(map[domain.LeaseID]*activeLease)
		return nil
	})
	if alreadyClosed {
		return nil
	}

	r.reaperCancel()
	<-r.reaperDone

	var wg sync.WaitGroup
	errs := make([]error, len(snapshot))
	for i, al := range snapshot {
		wg.Add(1)
		go func(idx int, item *activeLease) {
			defer wg.Done()
			errs[idx] = item.revoke(ctx, "runtime_shutdown")
		}(i, al)
	}
	wg.Wait()

	rootErr := r.ownerRoot.Close()
	return errors.Join(append(errs, rootErr)...)
}

// Close satisfies io.Closer for daemon shutdown registration.
func (r *Runtime) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return r.Shutdown(ctx)
}

func (r *Runtime) runReaper(ctx context.Context) {
	defer close(r.reaperDone)
	ticker := time.NewTicker(defaultReapInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reapExpired()
		}
	}
}

func (r *Runtime) reapExpired() {
	now := r.now()
	var expired []*activeLease
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		for id, al := range r.leases {
			var exp time.Time
			_ = lockscope.WithMutexLock(&al.mu, func() error {
				exp = al.expiresAt
				return nil
			})
			if now.After(exp) {
				expired = append(expired, al)
				delete(r.leases, id)
			}
		}
		return nil
	})
	for _, al := range expired {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = al.revoke(ctx, "session_expired")
		cancel()
	}
}

// --- LeaseHandle methods ---

func (h *LeaseHandle) Lease() domain.SessionLease {
	var spec domain.SessionLease
	_ = lockscope.WithMutexLock(&h.lease.mu, func() error {
		spec = h.lease.spec
		spec.ExpiresAt = h.lease.expiresAt
		return nil
	})
	return spec
}

func (h *LeaseHandle) SocketPath() string  { return h.lease.endpoint.SocketPath() }
func (h *LeaseHandle) SessionDir() string  { return h.lease.endpoint.SessionDir() }
func (h *LeaseHandle) RuntimeRoot() string { return h.rt.ownerRoot.BaseRoot() }
func (h *LeaseHandle) OwnerPID() int       { return os.Getpid() }
func (h *LeaseHandle) Token() string       { return h.lease.token }

// ServerConfig builds the provider.MCPServerConfig for injecting `conduit mcp-bridge`
// into a harness session, including a lease-owned 0600 Claude mcp.json inside
// the session directory.
func (h *LeaseHandle) ServerConfig(conduitBinaryPath string) (provider.MCPServerConfig, error) {
	if !filepath.IsAbs(conduitBinaryPath) {
		return provider.MCPServerConfig{}, errors.New("mcp bridge executable path must be absolute")
	}
	if err := h.rt.rejectPathInsideConduitDir(conduitBinaryPath); err != nil {
		return provider.MCPServerConfig{}, err
	}
	args := []string{
		"mcp-bridge",
		"--socket", h.SocketPath(),
		"--owner-pid", strconv.Itoa(os.Getpid()),
		"--token-env", domain.DefaultTokenEnv,
	}
	env := map[string]string{
		domain.DefaultTokenEnv: h.lease.token,
	}
	claudePayload, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"conduit": map[string]any{
				"command": conduitBinaryPath,
				"args":    args,
				"env":     env,
			},
		},
	})
	if err != nil {
		return provider.MCPServerConfig{}, err
	}
	cfgPath, err := h.lease.endpoint.WriteSessionFile("mcp.json", claudePayload)
	if err != nil {
		return provider.MCPServerConfig{}, err
	}
	return provider.MCPServerConfig{
		Name:           "conduit",
		Command:        conduitBinaryPath,
		Args:           args,
		Env:            env,
		RuntimeRoot:    h.RuntimeRoot(),
		SessionDir:     h.SessionDir(),
		ConfigFilePath: cfgPath,
	}, nil
}

// AttachHarnessPID binds kernel peer-PID + start-time ancestry checks to the
// spawned harness root PID.
func (h *LeaseHandle) AttachHarnessPID(pid int) {
	if pid <= 0 {
		return
	}
	startTime, _ := h.rt.transport.ProcessStartTime(pid)
	_ = lockscope.WithMutexLock(&h.lease.mu, func() error {
		h.lease.harnessPID = pid
		h.lease.harnessStart = startTime
		if !h.lease.pidClosed {
			h.lease.pidClosed = true
			close(h.lease.pidReady)
		}
		return nil
	})
}

func (h *LeaseHandle) BindTurn(intentID string) {
	now := h.rt.now()
	_ = lockscope.WithMutexLock(&h.lease.mu, func() error {
		if h.lease.revoked {
			return nil
		}
		h.lease.activeIntentID = strings.TrimSpace(intentID)
		h.lease.adapterTurnID = ""
		nextExp := now.Add(h.rt.defaultIdleTTL)
		if nextExp.After(h.lease.maxDeadline) {
			nextExp = h.lease.maxDeadline
		}
		if nextExp.After(h.lease.expiresAt) {
			h.lease.expiresAt = nextExp
		}
		return nil
	})
}

func (h *LeaseHandle) AttachAdapterTurnID(intentID, adapterTurnID string) {
	_ = lockscope.WithMutexLock(&h.lease.mu, func() error {
		if h.lease.activeIntentID == strings.TrimSpace(intentID) {
			h.lease.adapterTurnID = strings.TrimSpace(adapterTurnID)
		}
		return nil
	})
}

func (h *LeaseHandle) UnbindTurn(intentID string) {
	_ = lockscope.WithMutexLock(&h.lease.mu, func() error {
		if intentID == "" || h.lease.activeIntentID == strings.TrimSpace(intentID) {
			h.lease.activeIntentID = ""
			h.lease.adapterTurnID = ""
		}
		return nil
	})
}

func (h *LeaseHandle) Revoke(reason string) error {
	_ = lockscope.WithMutexLock(&h.rt.mu, func() error {
		delete(h.rt.leases, h.lease.spec.ID)
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return h.lease.revoke(ctx, reason)
}

func (r *Runtime) rejectPathInsideConduitDir(p string) error {
	home, err := r.homeDir()
	if err != nil || home == "" {
		return nil
	}
	conduitDir := filepath.Clean(filepath.Join(home, ".conduit"))
	clean := filepath.Clean(p)
	if isSubpath(clean, conduitDir) {
		return fmt.Errorf("mcp bridge executable %q must not live inside ~/.conduit", p)
	}
	if resolvedConduit, err := filepath.EvalSymlinks(conduitDir); err == nil {
		if resolvedBin, err := filepath.EvalSymlinks(clean); err == nil && isSubpath(resolvedBin, resolvedConduit) {
			return fmt.Errorf("mcp bridge executable %q resolves inside ~/.conduit", p)
		}
	}
	return nil
}

func isSubpath(target, parent string) bool {
	rel, err := filepath.Rel(parent, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// --- activeLease connection lifecycle & MCP handler ---

func (a *activeLease) revoke(ctx context.Context, reason string) error {
	var conns []net.Conn
	var alreadyRevoked bool
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		if a.revoked {
			alreadyRevoked = true
			return nil
		}
		a.revoked = true
		a.revokedReason = reason
		a.activeIntentID = ""
		a.adapterTurnID = ""
		if !a.pidClosed {
			a.pidClosed = true
			close(a.pidReady)
		}
		for c := range a.authConns {
			conns = append(conns, c)
		}
		a.authConns = make(map[net.Conn]struct{})
		return nil
	})
	if alreadyRevoked {
		return nil
	}

	a.leaseCancel()
	epErr := a.endpoint.Close()
	for _, c := range conns {
		_ = c.Close()
	}

	drained := make(chan struct{})
	go func() {
		a.acceptWG.Wait()
		a.connWG.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-ctx.Done():
	}
	return epErr
}

func (a *activeLease) acceptLoop() {
	defer a.acceptWG.Done()
	for {
		conn, err := a.endpoint.Listener().Accept()
		if err != nil {
			return
		}
		// Bounded pre-auth concurrency cap (CON-4 Spec #4): drop excess
		// unauthenticated connections immediately before spawning goroutines.
		select {
		case a.preAuthSem <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		a.connWG.Add(1)
		go func(c net.Conn) {
			defer a.connWG.Done()
			a.handleConn(c)
		}(conn)
	}
}

func (a *activeLease) handleConn(conn net.Conn) {
	defer conn.Close()
	preAuthReleased := false
	releasePreAuth := func() {
		if !preAuthReleased {
			preAuthReleased = true
			<-a.preAuthSem
		}
	}
	defer releasePreAuth()

	// Step 1: Kernel peer UID + PID query outside any mutex.
	creds, err := a.rt.transport.PeerIdentity(conn)
	if err != nil {
		_ = a.rt.transport.WriteAuthResponse(conn, AuthResponse{OK: false, Code: "peer_denied", Message: "peer identity unavailable"}, a.rt.preAuthTimeout)
		return
	}

	// Step 2: Bounded auth handshake read within 1s pre-auth budget.
	req, err := a.rt.transport.ReadAuthRequest(conn, a.rt.preAuthTimeout)
	if err != nil {
		_ = a.rt.transport.WriteAuthResponse(conn, AuthResponse{OK: false, Code: "unauthorized", Message: "invalid auth handshake"}, a.rt.preAuthTimeout)
		return
	}

	// Step 3: Snapshot harnessPID / start time under mutex, then run the
	// blocking kernel ancestry walk strictly OUTSIDE a.mu (Correctness #2).
	var snapPID int
	var snapStart int64
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		snapPID = a.harnessPID
		snapStart = a.harnessStart
		return nil
	})
	if a.requireHarnessPID && snapPID == 0 {
		timer := time.NewTimer(pidAttachWaitBudget)
		select {
		case <-a.pidReady:
		case <-a.leaseCtx.Done():
		case <-timer.C:
		}
		timer.Stop()
		_ = lockscope.WithMutexLock(&a.mu, func() error {
			snapPID = a.harnessPID
			snapStart = a.harnessStart
			return nil
		})
	}

	peerPIDAuth := true
	if a.requireHarnessPID {
		peerPIDAuth = creds.PIDVerified && snapPID > 0 && a.rt.transport.IsDescendantOf(creds.PID, snapPID, snapStart)
	}

	// Step 4: Atomically re-verify state and claim an authenticated slot under a.mu.
	var decision rules.SessionAuthDecision
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		if a.requireHarnessPID && (a.harnessPID != snapPID || a.harnessStart != snapStart) {
			peerPIDAuth = false
		}
		decision = rules.DecideSessionAuth(rules.SessionAuthFacts{
			LeaseFound:        true,
			LeaseRevoked:      a.revoked,
			Now:               a.rt.now(),
			LeaseExpiresAt:    a.expiresAt,
			PeerUIDVerified:   creds.UIDVerified,
			PeerUIDMatches:    creds.UID == uint32(os.Getuid()),
			PeerPIDRequired:   a.requireHarnessPID,
			PeerPIDAuthorized: peerPIDAuth,
			ExpectedToken:     a.token,
			PresentedToken:    req.Token,
			ActiveAuthConns:   len(a.authConns),
			MaxAuthConns:      a.rt.maxAuthConns,
		})
		if decision.Kind == rules.SessionAuthAllowed {
			a.authConns[conn] = struct{}{}
		}
		return nil
	})
	releasePreAuth()

	if decision.Kind != rules.SessionAuthAllowed {
		_ = a.rt.transport.WriteAuthResponse(conn, AuthResponse{
			OK:      false,
			Code:    string(decision.Kind),
			Message: decision.Reason,
		}, a.rt.preAuthTimeout)
		return
	}
	defer func() {
		_ = lockscope.WithMutexLock(&a.mu, func() error {
			delete(a.authConns, conn)
			return nil
		})
	}()

	if err := a.rt.transport.WriteAuthResponse(conn, AuthResponse{OK: true}, a.rt.preAuthTimeout); err != nil {
		return
	}

	toolsChanged, stopWatching := a.rt.watchTools()
	defer stopWatching()
	srv := protocol.NewServer(a, protocol.Options{
		Info:         protocol.ServerInfo{Name: "conduit-mcp", Version: buildinfo.Version()},
		ToolsChanged: toolsChanged,
	})
	_ = srv.ServeConn(a.leaseCtx, conn)
}

func (a *activeLease) snapshotState() (spec domain.SessionLease, revoked bool, expiresAt time.Time, activeIntentID, adapterTurnID string) {
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		spec = a.spec
		spec.ExpiresAt = a.expiresAt
		revoked = a.revoked
		expiresAt = a.expiresAt
		activeIntentID = a.activeIntentID
		adapterTurnID = a.adapterTurnID
		return nil
	})
	return
}

func (a *activeLease) ListTools(_ context.Context) ([]protocol.ToolDefinition, error) {
	spec, revoked, expiresAt, _, _ := a.snapshotState()
	if revoked {
		return nil, &protocol.RPCError{
			Code:    domain.CodeSessionRevoked,
			Message: domain.ErrSessionRevoked.Error(),
			Data:    map[string]any{"code": "session_revoked"},
		}
	}
	if a.rt.now().After(expiresAt) {
		return nil, &protocol.RPCError{
			Code:    domain.CodeSessionExpired,
			Message: domain.ErrSessionExpired.Error(),
			Data:    map[string]any{"code": "session_expired"},
		}
	}
	ports := a.rt.registry.Ports()
	entries := a.rt.registry.Entries()
	defs := make([]protocol.ToolDefinition, 0, len(entries))
	for _, entry := range entries {
		portAvail := entry.PortAvailable == nil || entry.PortAvailable(ports)
		vis := rules.DecideToolVisibility(rules.ToolVisibilityFacts{
			Tool:                     entry.Spec,
			PortAvailable:            portAvail,
			LeaseScopeKind:           spec.ScopeKind,
			LeaseProjectID:           spec.ProjectID,
			LeaseThreadID:            spec.ThreadID,
			LeaseAllowedCapabilities: spec.AllowedCapabilities,
			LeaseDeniedCapabilities:  spec.DeniedCapabilities,
		})
		if vis.Kind != rules.VisibilityShown {
			continue
		}
		defs = append(defs, protocol.ToolDefinition{
			Name:        string(entry.Spec.Name),
			Description: entry.Spec.Description,
			InputSchema: entry.Spec.InputSchema,
		})
	}
	return defs, nil
}

func (a *activeLease) CallTool(ctx context.Context, params protocol.CallToolParams) (protocol.CallToolResult, error) {
	start := a.rt.now()
	callID, err := a.rt.newID("mcpcall")
	if err != nil {
		callID = fmt.Sprintf("mcpcall-%d", start.UnixNano())
	}

	spec, revoked, expiresAt, activeIntentID, adapterTurnID := a.snapshotState()
	toolName := domain.ToolName(strings.TrimSpace(params.Name))

	entry, found := a.rt.registry.Lookup(toolName)
	toolSpec := entry.Spec
	if !found {
		if toolName == domain.ToolPRMerge {
			toolSpec = domain.ToolSpec{
				Name:               domain.ToolPRMerge,
				RequiredCapability: domain.CapPRMerge,
				Scope:              domain.ToolScopeProject,
				Forbidden:          true,
			}
		} else {
			a.recordAudit(auditInput{
				callID: callID, lease: spec, intentID: activeIntentID, adapterTurnID: adapterTurnID,
				toolName: toolName, decisionKind: "unknown_tool", status: "denied", errorCode: "unknown_tool",
				rawArgs: string(params.Arguments), rawResult: "unknown tool", duration: a.rt.now().Sub(start),
				eventKind: EventToolCallDenied,
			})
			return protocol.CallToolResult{}, &protocol.RPCError{
				Code:    protocol.CodeInvalidParams,
				Message: fmt.Sprintf("unknown tool: %s", toolName),
				Data:    map[string]any{"code": "unknown_tool"},
			}
		}
	}

	hints := entry.TargetHints(params.Arguments)
	decision := rules.DecideMCPCall(rules.MCPCallFacts{
		Now:                               start,
		Tool:                              toolSpec,
		LeaseFound:                        true,
		LeaseRevoked:                      revoked,
		LeaseExpiresAt:                    expiresAt,
		LeaseRole:                         spec.Role,
		LeaseScopeKind:                    spec.ScopeKind,
		LeaseProjectID:                    spec.ProjectID,
		LeaseThreadID:                     spec.ThreadID,
		LeaseWorktreeID:                   spec.WorktreeID,
		LeaseAllowedCapabilities:          spec.AllowedCapabilities,
		LeaseDeniedCapabilities:           spec.DeniedCapabilities,
		LeaseApprovalRequiredCapabilities: spec.ApprovalRequiredCapabilities,
		RequireActiveTurn:                 spec.RequireActiveTurn,
		ActiveIntentID:                    activeIntentID,
		RequestedProjectID:                hints.ProjectID,
		RequestedThreadID:                 hints.ThreadID,
		RequestedWorktreeID:               hints.WorktreeID,
	})

	switch decision.Kind {
	case rules.CallAllowed:
	case rules.CallApprovalRequired:
		actionArgs := params.Arguments
		rationale := ""
		if entry.ValidateApprovalArgs != nil {
			cleaned, rat, valErr := entry.ValidateApprovalArgs(params.Arguments)
			if valErr != nil {
				return a.handleExecutionError(callID, spec, activeIntentID, adapterTurnID, toolName, decision.Kind, params.Arguments, valErr, a.rt.now().Sub(start))
			}
			actionArgs = cleaned
			rationale = rat
		}
		pending, appErr := tools.RequestApprovalForCall(ctx, a.rt.registry.Ports(), spec, toolName, actionArgs, rationale)
		if appErr != nil {
			errCode := "approval_gate_unavailable"
			if te, ok := tools.IsToolError(appErr); ok {
				errCode = te.Code
			}
			a.recordAudit(auditInput{
				callID: callID, lease: spec, intentID: activeIntentID, adapterTurnID: adapterTurnID,
				toolName: toolName, decisionKind: string(decision.Kind), status: "tool_error", errorCode: errCode,
				rawArgs: string(params.Arguments), rawResult: appErr.Error(), duration: a.rt.now().Sub(start),
				eventKind: EventToolCallCompleted,
			})
			return toolErrorResult(errCode, appErr.Error()), nil
		}
		encoded, encErr := tools.EncodeBoundedResponse(pending)
		if encErr != nil {
			return toolErrorResult("result_too_large", encErr.Error()), nil
		}
		a.recordAudit(auditInput{
			callID: callID, lease: spec, intentID: activeIntentID, adapterTurnID: adapterTurnID,
			toolName: toolName, decisionKind: string(decision.Kind), status: "pending_approval",
			rawArgs: string(params.Arguments), rawResult: encoded, duration: a.rt.now().Sub(start),
			eventKind: EventToolCallCompleted,
		})
		return protocol.CallToolResult{
			Content:           []protocol.ContentItem{{Type: "text", Text: encoded}},
			StructuredContent: pending,
			IsError:           false,
		}, nil

	default:
		a.recordAudit(auditInput{
			callID: callID, lease: spec, intentID: activeIntentID, adapterTurnID: adapterTurnID,
			toolName: toolName, decisionKind: string(decision.Kind), status: "denied", errorCode: decision.Code,
			rawArgs: string(params.Arguments), rawResult: decision.Reason, duration: a.rt.now().Sub(start),
			eventKind: EventToolCallDenied,
		})
		return a.policyDenialResult(decision)
	}

	if a.rt.publishLive != nil {
		a.rt.publishLive(EventToolCallStarted, map[string]any{
			"call_id":    callID,
			"lease_id":   spec.ID,
			"project_id": spec.ProjectID,
			"thread_id":  spec.ThreadID,
			"bot_id":     spec.BotID,
			"tool_name":  toolName,
		})
	}

	val, execErr := entry.Execute(ctx, a.rt.registry.Ports(), spec, params.Arguments)
	if execErr != nil {
		return a.handleExecutionError(callID, spec, activeIntentID, adapterTurnID, toolName, decision.Kind, params.Arguments, execErr, a.rt.now().Sub(start))
	}

	var (
		structuredVal any = val
		extraContent  []protocol.ContentItem
	)
	switch rich := val.(type) {
	case tools.RichResult:
		structuredVal = rich.Metadata
		extraContent = rich.Content
	case *tools.RichResult:
		if rich != nil {
			structuredVal = rich.Metadata
			extraContent = rich.Content
		}
	}

	encoded, encErr := tools.EncodeBoundedResponse(structuredVal)
	if encErr != nil {
		return a.handleExecutionError(callID, spec, activeIntentID, adapterTurnID, toolName, decision.Kind, params.Arguments, encErr, a.rt.now().Sub(start))
	}

	const maxMediaBytes = 4 * 1024 * 1024
	mediaTotal := 0
	for _, item := range extraContent {
		mediaTotal += len(item.Data) + len(item.Text)
	}
	if mediaTotal > maxMediaBytes {
		return a.handleExecutionError(callID, spec, activeIntentID, adapterTurnID, toolName, decision.Kind, params.Arguments, fmt.Errorf("%w: media content %d bytes exceeds limit %d", domain.ErrResultTooLarge, mediaTotal, maxMediaBytes), a.rt.now().Sub(start))
	}

	a.recordAudit(auditInput{
		callID: callID, lease: spec, intentID: activeIntentID, adapterTurnID: adapterTurnID,
		toolName: toolName, decisionKind: string(decision.Kind), status: "ok",
		rawArgs: string(params.Arguments), rawResult: encoded, duration: a.rt.now().Sub(start),
		eventKind: EventToolCallCompleted,
	})
	content := make([]protocol.ContentItem, 0, 1+len(extraContent))
	content = append(content, protocol.ContentItem{Type: "text", Text: encoded})
	content = append(content, extraContent...)
	return protocol.CallToolResult{
		Content:           content,
		StructuredContent: structuredVal,
		IsError:           false,
	}, nil
}

func (a *activeLease) handleExecutionError(
	callID string,
	spec domain.SessionLease,
	intentID, adapterTurnID string,
	toolName domain.ToolName,
	decKind rules.CallDecisionKind,
	rawArgs json.RawMessage,
	err error,
	duration time.Duration,
) (protocol.CallToolResult, error) {
	switch {
	case errors.Is(err, domain.ErrScopeDenied):
		dec := rules.MCPCallDecision{Kind: rules.CallScopeDenied, Code: "scope_denied", Reason: err.Error()}
		a.recordAudit(auditInput{
			callID: callID, lease: spec, intentID: intentID, adapterTurnID: adapterTurnID,
			toolName: toolName, decisionKind: string(dec.Kind), status: "denied", errorCode: dec.Code,
			rawArgs: string(rawArgs), rawResult: err.Error(), duration: duration, eventKind: EventToolCallDenied,
		})
		return a.policyDenialResult(dec)
	case errors.Is(err, domain.ErrForbiddenTool):
		dec := rules.MCPCallDecision{Kind: rules.CallForbiddenTool, Code: "forbidden_tool", Reason: err.Error()}
		a.recordAudit(auditInput{
			callID: callID, lease: spec, intentID: intentID, adapterTurnID: adapterTurnID,
			toolName: toolName, decisionKind: string(dec.Kind), status: "denied", errorCode: dec.Code,
			rawArgs: string(rawArgs), rawResult: err.Error(), duration: duration, eventKind: EventToolCallDenied,
		})
		return a.policyDenialResult(dec)
	}

	code := "tool_execution_error"
	msg := err.Error()
	switch {
	case errors.Is(err, domain.ErrApprovalGateUnavailable):
		code = "approval_gate_unavailable"
	case errors.Is(err, domain.ErrServiceUnavailable):
		code = "service_unavailable"
	case errors.Is(err, domain.ErrResultTooLarge):
		code = "result_too_large"
	default:
		if te, ok := tools.IsToolError(err); ok {
			code = te.Code
			msg = te.Message
		}
	}
	a.recordAudit(auditInput{
		callID: callID, lease: spec, intentID: intentID, adapterTurnID: adapterTurnID,
		toolName: toolName, decisionKind: string(decKind), status: "tool_error", errorCode: code,
		rawArgs: string(rawArgs), rawResult: msg, duration: duration, eventKind: EventToolCallCompleted,
	})
	return toolErrorResult(code, msg), nil
}

var decisionRPCCodes = map[rules.CallDecisionKind]int{
	rules.CallSessionRevoked:     domain.CodeSessionRevoked,
	rules.CallSessionExpired:     domain.CodeSessionExpired,
	rules.CallTurnInactive:       domain.CodeTurnInactive,
	rules.CallForbiddenTool:      domain.CodeForbiddenTool,
	rules.CallCrossProjectDenied: domain.CodeCrossProjectDenied,
	rules.CallScopeDenied:        domain.CodeScopeDenied,
	rules.CallCapabilityDenied:   domain.CodeCapabilityDenied,
	rules.CallInvalidFacts:       protocol.CodeInvalidParams,
}

func (a *activeLease) policyDenialResult(d rules.MCPCallDecision) (protocol.CallToolResult, error) {
	isSessionLevel := d.Kind == rules.CallSessionRevoked || d.Kind == rules.CallSessionExpired || d.Kind == rules.CallTurnInactive
	if a.rt.policyErrorAsToolError && !isSessionLevel {
		return toolErrorResult(d.Code, d.Reason), nil
	}
	rpcCode, ok := decisionRPCCodes[d.Kind]
	if !ok {
		rpcCode = domain.CodeCapabilityDenied
	}
	return protocol.CallToolResult{}, &protocol.RPCError{
		Code:    rpcCode,
		Message: d.Reason,
		Data: map[string]any{
			"code":   d.Code,
			"reason": d.Reason,
		},
	}
}

func toolErrorResult(code, message string) protocol.CallToolResult {
	payload := map[string]string{
		"error_code": code,
		"message":    message,
	}
	raw, _ := json.Marshal(payload)
	return protocol.CallToolResult{
		Content:           []protocol.ContentItem{{Type: "text", Text: string(raw)}},
		StructuredContent: payload,
		IsError:           true,
	}
}

type auditInput struct {
	callID        string
	lease         domain.SessionLease
	intentID      string
	adapterTurnID string
	toolName      domain.ToolName
	decisionKind  string
	status        string
	errorCode     string
	rawArgs       string
	rawResult     string
	duration      time.Duration
	eventKind     string
}

func (a *activeLease) recordAudit(in auditInput) {
	argsRes := a.rt.redactor.Redact(in.rawArgs)
	resRes := a.rt.redactor.Redact(in.rawResult)
	argsText, argsTrunc := truncateUTF8(argsRes.Text, DefaultAuditMaxTextBytes)
	resText, resTrunc := truncateUTF8(resRes.Text, DefaultAuditMaxTextBytes)

	findings := redaction.MergeFindings(argsRes.Findings, resRes.Findings)
	totalFindings := 0
	for _, f := range findings {
		totalFindings += f.Count
	}

	now := a.rt.now()
	rec := domain.AuditRecord{
		CallID:             in.callID,
		LeaseID:            in.lease.ID,
		ProjectID:          in.lease.ProjectID,
		ThreadID:           in.lease.ThreadID,
		RunID:              in.lease.RunID,
		SessionID:          in.lease.SessionID,
		IntentID:           in.intentID,
		AdapterTurnID:      in.adapterTurnID,
		BotID:              in.lease.BotID,
		Role:               in.lease.Role,
		ToolName:           in.toolName,
		DecisionKind:       in.decisionKind,
		Status:             in.status,
		ErrorCode:          in.errorCode,
		RedactedArgsText:   argsText,
		ArgsTruncated:      argsTrunc,
		RedactedResultText: resText,
		ResultTruncated:    resTrunc,
		RedactionCount:     totalFindings,
		DurationMS:         in.duration.Milliseconds(),
		OccurredAt:         now,
	}
	if a.rt.publishLive != nil {
		a.rt.publishLive(in.eventKind, rec)
	}
	if a.rt.events == nil {
		return
	}
	runID := strings.TrimSpace(in.lease.RunID)
	if runID == "" {
		// Global Home / runless leases still persist durable audit records.
		runID = "mcp-lease/" + string(in.lease.ID)
	}
	payload, err := json.Marshal(rec)
	if err != nil {
		return
	}
	appendCtx, cancel := context.WithTimeout(context.Background(), DefaultAuditWriteTimeout)
	defer cancel()
	_, _ = a.rt.events.Append(appendCtx, events.Event{
		ID:             events.EventID(fmt.Sprintf("mcp/%s/%s", in.lease.ID, in.callID)),
		RunID:          events.RunID(runID),
		Kind:           in.eventKind,
		PayloadVersion: 1,
		Payload:        payload,
		Provenance:     "app/mcp",
		ObservedAt:     now,
	})
}

func truncateUTF8(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func generateToken(r io.Reader) (string, error) {
	var raw [32]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return "", fmt.Errorf("generate mcp session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func generateShortHex(r io.Reader, nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("generate short mcp id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
