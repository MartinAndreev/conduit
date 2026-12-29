package remote

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

// BindDecisionKind classifies the pure outcome of DecideRemoteBind.
type BindDecisionKind string

const (
	BindDisabled BindDecisionKind = "disabled"
	BindAllowed  BindDecisionKind = "allowed"
	BindRejected BindDecisionKind = "rejected"
)

// BindFacts are the pure inputs to DecideRemoteBind.
type BindFacts struct {
	Config                Config
	Tailscale             TailscaleInfo
	LAN                   LANInfo
	Cloudflare            CloudflareInfo
	HasCloudflareToken    bool
}

// BindDecision specifies whether and where the optional remote listener may bind.
type BindDecision struct {
	Kind       BindDecisionKind
	Provider   ProviderID
	BindHost   string
	Port       int
	AccessHost string
	Reason     string
}

var (
	tailscaleV4Prefix = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleV6Prefix = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	privateLAN10      = netip.MustParsePrefix("10.0.0.0/8")
	privateLAN172     = netip.MustParsePrefix("172.16.0.0/12")
	privateLAN192     = netip.MustParsePrefix("192.168.0.0/16")
	privateULA        = netip.MustParsePrefix("fc00::/7")
)

// IsTailscaleIP reports whether rawIP falls strictly within Tailscale's CGNAT
// IPv4 range (100.64.0.0/10) or Tailscale's ULA IPv6 prefix (fd7a:115c:a1e0::/48).
// Wildcard (0.0.0.0 / ::) and arbitrary LAN/public IPs are strictly rejected.
func IsTailscaleIP(rawIP string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return tailscaleV4Prefix.Contains(addr) || tailscaleV6Prefix.Contains(addr)
}

// IsPrivateLANIP reports whether rawIP falls strictly within RFC 1918 private
// IPv4 space (10/8, 172.16/12, 192.168/16) or RFC 4193 ULA IPv6 (fc00::/7)
// excluding Tailscale addresses, wildcard (0.0.0.0/::), loopback, link-local,
// and public routable IPs.
func IsPrivateLANIP(rawIP string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return false
	}
	if IsTailscaleIP(addr.String()) {
		return false
	}
	return privateLAN10.Contains(addr) ||
		privateLAN172.Contains(addr) ||
		privateLAN192.Contains(addr) ||
		privateULA.Contains(addr)
}

// DecideRemoteBind deterministically validates remote listener configuration and
// guarantees Conduit never binds to 0.0.0.0 or public IPs, and never starts
// remotely when disabled.
func DecideRemoteBind(f BindFacts) BindDecision {
	if !f.Config.Enabled {
		return BindDecision{Kind: BindDisabled, Reason: "remote access is disabled by default"}
	}
	mode := f.Config.Transport
	if mode == "" {
		mode = TransportTailscaleInterface
	}
	port := f.Config.Port
	if port == 0 && mode != TransportLoopbackTest && mode != TransportCloudflare {
		port = DefaultRemotePort
	}

	switch mode {
	case TransportLoopbackTest:
		if port < 0 || port > MaxUserPort {
			return BindDecision{Kind: BindRejected, Provider: ProviderLoopback, Reason: "invalid loopback test port"}
		}
		return BindDecision{
			Kind:       BindAllowed,
			Provider:   ProviderLoopback,
			BindHost:   "127.0.0.1",
			Port:       port,
			AccessHost: "127.0.0.1",
			Reason:     "loopback test transport allowed",
		}

	case TransportTailscaleInterface, TransportTSNet:
		if port < MinUserPort || port > MaxUserPort {
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderTailscale,
				Reason:   fmt.Sprintf("port %d must be between %d and %d", port, MinUserPort, MaxUserPort),
			}
		}
		bindHost := ""
		switch {
		case IsTailscaleIP(f.Tailscale.IPv4):
			bindHost = strings.TrimSpace(f.Tailscale.IPv4)
		case IsTailscaleIP(f.Tailscale.IPv6):
			bindHost = strings.TrimSpace(f.Tailscale.IPv6)
		default:
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderTailscale,
				Reason:   "no active Tailscale interface IP (100.64.0.0/10 or fd7a:115c:a1e0::/48) detected; refusing to bind non-tailnet address",
			}
		}
		accessHost := strings.TrimSuffix(strings.TrimSpace(f.Tailscale.DNSName), ".")
		if accessHost == "" {
			accessHost = bindHost
		}
		return BindDecision{
			Kind:       BindAllowed,
			Provider:   ProviderTailscale,
			BindHost:   bindHost,
			Port:       port,
			AccessHost: accessHost,
			Reason:     "validated Tailscale tailnet address",
		}

	case TransportLAN:
		if !f.Config.RequireDeviceToken {
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderLAN,
				Reason:   "Local Wi-Fi (LAN) transport requires device token authentication (require_device_token cannot be disabled)",
			}
		}
		if port < MinUserPort || port > MaxUserPort {
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderLAN,
				Reason:   fmt.Sprintf("port %d must be between %d and %d", port, MinUserPort, MaxUserPort),
			}
		}
		bindHost := ""
		if requested := strings.TrimSpace(f.Config.LANBindIP); requested != "" {
			if !IsPrivateLANIP(requested) {
				return BindDecision{
					Kind:     BindRejected,
					Provider: ProviderLAN,
					Reason:   fmt.Sprintf("LAN bind address %q is not a private LAN IP (refusing wildcard or public address)", requested),
				}
			}
			if len(f.LAN.Addresses) > 0 && !slices.Contains(f.LAN.Addresses, requested) {
				return BindDecision{
					Kind:     BindRejected,
					Provider: ProviderLAN,
					Reason:   fmt.Sprintf("LAN bind address %q is not present on any local network interface", requested),
				}
			}
			bindHost = requested
		} else {
			switch {
			case IsPrivateLANIP(f.LAN.IPv4):
				bindHost = strings.TrimSpace(f.LAN.IPv4)
			case IsPrivateLANIP(f.LAN.IPv6):
				bindHost = strings.TrimSpace(f.LAN.IPv6)
			default:
				return BindDecision{
					Kind:     BindRejected,
					Provider: ProviderLAN,
					Reason:   "no active private Wi-Fi/LAN interface IP (192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, fc00::/7) detected; refusing to bind wildcard or public address",
				}
			}
		}
		return BindDecision{
			Kind:       BindAllowed,
			Provider:   ProviderLAN,
			BindHost:   bindHost,
			Port:       port,
			AccessHost: bindHost,
			Reason:     "validated private LAN interface address",
		}

	case TransportCloudflare:
		if !f.Config.RequireDeviceToken {
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderCloudflare,
				Reason:   "Cloudflare Tunnel transport requires device token authentication (require_device_token cannot be disabled)",
			}
		}
		if !f.Cloudflare.Available {
			return BindDecision{
				Kind:     BindRejected,
				Provider: ProviderCloudflare,
				Reason:   "cloudflared CLI was not found on PATH; install it (e.g. `brew install cloudflared`) to use Cloudflare Tunnel",
			}
		}
		if f.Config.NormalizedCloudflareMode() == CloudflareModeNamed {
			if !f.HasCloudflareToken && !f.Cloudflare.NamedConfigured {
				return BindDecision{
					Kind:     BindRejected,
					Provider: ProviderCloudflare,
					Reason:   "Cloudflare Named Tunnel requires a tunnel token stored in OS Keychain",
				}
			}
			host := sanitizeHostname(f.Config.CloudflareHostname)
			if host == "" {
				return BindDecision{
					Kind:     BindRejected,
					Provider: ProviderCloudflare,
					Reason:   "Cloudflare Named Tunnel requires a valid public hostname (e.g. conduit.example.com)",
				}
			}
			return BindDecision{
				Kind:       BindAllowed,
				Provider:   ProviderCloudflare,
				BindHost:   "127.0.0.1",
				Port:       0,
				AccessHost: host,
				Reason:     "validated Cloudflare Named Tunnel with loopback-only upstream",
			}
		}
		return BindDecision{
			Kind:       BindAllowed,
			Provider:   ProviderCloudflare,
			BindHost:   "127.0.0.1",
			Port:       0,
			AccessHost: "",
			Reason:     "validated Cloudflare Quick Tunnel with loopback-only upstream",
		}

	default:
		return BindDecision{
			Kind:   BindRejected,
			Reason: fmt.Sprintf("unsupported remote transport %q", mode),
		}
	}
}

func sanitizeHostname(raw string) string {
	h := strings.TrimSpace(raw)
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	h = strings.TrimRight(h, "/")
	if h == "" || strings.ContainsAny(h, " \t\r\n/@?#") || !strings.Contains(h, ".") {
		return ""
	}
	return strings.ToLower(h)
}

// AuthDecisionKind classifies DecideRemoteAuth outcomes.
type AuthDecisionKind string

const (
	AuthAllowed AuthDecisionKind = "allowed"
	AuthDenied  AuthDecisionKind = "denied"
)

// AuthFacts are the pure inputs to DecideRemoteAuth.
type AuthFacts struct {
	Enabled               bool
	RequireDeviceToken    bool
	ProvidedTokenHash     string
	ActiveTokenHashes     []string
	AllowedTailscaleUsers []string
	TailscaleUserHeader   string
}

// AuthDecision is the deterministic result of DecideRemoteAuth.
type AuthDecision struct {
	Kind          AuthDecisionKind
	MatchedIndex  int
	TailscaleUser string
	Reason        string
}

// HashToken deterministically hashes a plaintext device token with SHA-256 so
// active session storage never retains raw secrets.
func HashToken(token string) string {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

// DecideRemoteAuth enforces that remote access is enabled, validates device
// token hashes in constant time, and optionally verifies Tailscale user identity.
func DecideRemoteAuth(f AuthFacts) AuthDecision {
	if !f.Enabled {
		return AuthDecision{Kind: AuthDenied, MatchedIndex: -1, Reason: "remote access is disabled"}
	}
	tsUser := strings.TrimSpace(f.TailscaleUserHeader)
	if len(f.AllowedTailscaleUsers) > 0 {
		matchedUser := false
		for _, allowed := range f.AllowedTailscaleUsers {
			if strings.EqualFold(strings.TrimSpace(allowed), tsUser) && tsUser != "" {
				matchedUser = true
				break
			}
		}
		if !matchedUser {
			return AuthDecision{Kind: AuthDenied, MatchedIndex: -1, Reason: "tailscale user identity not in allowlist"}
		}
	}

	if f.RequireDeviceToken {
		if f.ProvidedTokenHash == "" {
			return AuthDecision{Kind: AuthDenied, MatchedIndex: -1, Reason: "missing remote device token"}
		}
		providedBytes := []byte(f.ProvidedTokenHash)
		for i, candidate := range f.ActiveTokenHashes {
			if candidate == "" || len(candidate) != len(providedBytes) {
				continue
			}
			if subtle.ConstantTimeCompare(providedBytes, []byte(candidate)) == 1 {
				return AuthDecision{
					Kind:          AuthAllowed,
					MatchedIndex:  i,
					TailscaleUser: tsUser,
					Reason:        "valid remote device token",
				}
			}
		}
		return AuthDecision{Kind: AuthDenied, MatchedIndex: -1, Reason: "invalid or revoked remote device token"}
	}

	// If RequireDeviceToken is explicitly false, a verified Tailscale user
	// allowlist MUST still be present (fail-closed, never anonymous).
	if len(f.AllowedTailscaleUsers) == 0 || tsUser == "" {
		return AuthDecision{Kind: AuthDenied, MatchedIndex: -1, Reason: "remote auth requires either a device token or allowed tailscale user"}
	}
	return AuthDecision{
		Kind:          AuthAllowed,
		MatchedIndex:  -1,
		TailscaleUser: tsUser,
		Reason:        "valid tailscale user identity",
	}
}

// DecideRemoteOrigin validates CORS/WebSocket Origin headers strictly against
// the bound remote access host(s), preventing cross-site requests from other
// hosts on the same tailnet or arbitrary public sites.
func DecideRemoteOrigin(rawOrigin string, allowedHosts ...string) bool {
	if strings.TrimSpace(rawOrigin) == "" {
		return true
	}
	u, err := url.Parse(rawOrigin)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	reqHost := strings.ToLower(u.Hostname())
	if reqHost == "" {
		return false
	}
	for _, h := range allowedHosts {
		clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		if clean != "" && reqHost == clean {
			return true
		}
	}
	return false
}

// DecideRemoteEndpoint enforces a strict endpoint allowlist for authenticated
// remote mobile/PWA sessions. Workstation-admin routes (daemon shutdown, remote
// config/token management, interactive PTY shells, Chromium browser control,
// Keychain credentials/OAuth, plugin management, arbitrary file writes, and
// mutating bot/automation/project definitions) are strictly denied remotely.
func DecideRemoteEndpoint(method, rawPath string) (bool, string) {
	m := strings.ToUpper(strings.TrimSpace(method))
	p := strings.TrimSpace(rawPath)
	if !strings.HasPrefix(p, "/api/v1/") {
		return false, "only /api/v1 endpoints may be forwarded"
	}

	// Explicit high-risk workstation-admin deny prefixes (fail-closed first).
	switch {
	case p == "/api/v1/shutdown":
		return false, "daemon shutdown is not permitted over remote access"
	case strings.HasPrefix(p, "/api/v1/remote/"):
		return false, "remote configuration and token management require local workstation access"
	case strings.HasPrefix(p, "/api/v1/terminals"), strings.Contains(p, "/terminals"):
		return false, "interactive PTY terminals are not permitted over remote access"
	case strings.HasPrefix(p, "/api/v1/browser"):
		return false, "embedded browser control is not permitted over remote access"
	case isPanelSessionEndpoint(m, p):
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/plugins"), strings.HasPrefix(p, "/api/v1/credentials"), strings.HasPrefix(p, "/api/v1/oauth"):
		return false, "plugins, credentials, and OAuth management require local workstation access"
	case strings.HasPrefix(p, "/api/v1/updates"):
		return false, "updating Conduit requires local workstation access"
	case strings.HasPrefix(p, "/api/v1/lsp"):
		return false, "LSP endpoints require local workstation access"
	}

	// Explicitly allowed mobile/PWA remote routes.
	switch {
	case m == "GET" && (p == "/api/v1/health" || p == "/api/v1/startup" || p == "/api/v1/quota"):
		return true, "allowed"
	case m == "POST" && p == "/api/v1/ws-tickets":
		return true, "allowed"
	case m == "GET" && p == "/api/v1/events":
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/approvals"), strings.HasPrefix(p, "/api/v1/notifications"):
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/conversations/"):
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/kanban/"), strings.HasPrefix(p, "/api/v1/pm/"):
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/visuals/") && m == "GET":
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/voice/"):
		// Remote PWA clients may read voice status, upload browser-recorded audio
		// for STT, stream synthesized TTS utterances, acknowledge playback, and
		// mute/stop playback — but cannot reconfigure voice, download models, or
		// trigger the workstation's physical microphone remotely.
		switch {
		case m == "GET" && p == "/api/v1/voice/status":
			return true, "allowed"
		case m == "POST" && (p == "/api/v1/voice/transcribe" || p == "/api/v1/voice/synthesize" || p == "/api/v1/voice/stop" || p == "/api/v1/voice/mute"):
			return true, "allowed"
		case strings.HasPrefix(p, "/api/v1/voice/utterances/") && ((m == "GET" && strings.HasSuffix(p, "/audio")) || (m == "POST" && strings.HasSuffix(p, "/ack"))):
			return true, "allowed"
		default:
			return false, "voice configuration, model downloads, and workstation mic capture require local access"
		}
	case strings.HasPrefix(p, "/api/v1/bots"):
		// Allow reading bot profiles/directory and opening/messaging Global Home Chats,
		// but block mutating bot definitions, souls, or harness mappings remotely.
		if m == "GET" || strings.Contains(p, "/home-chat") {
			return true, "allowed"
		}
		return false, "modifying bot definitions requires local workstation access"
	case strings.HasPrefix(p, "/api/v1/automations"), strings.HasPrefix(p, "/api/v1/schedules"):
		if m == "GET" {
			return true, "allowed"
		}
		return false, "modifying automations and schedules requires local workstation access"
	case p == "/api/v1/projects" && m == "GET":
		return true, "allowed"
	case p == "/api/v1/projects/last-opened" && m == "GET":
		return true, "allowed"
	case p == "/api/v1/projects/open" && m == "POST":
		return true, "allowed"
	case strings.HasPrefix(p, "/api/v1/projects/"):
		rest := strings.TrimPrefix(p, "/api/v1/projects/")
		slash := strings.Index(rest, "/")
		if slash <= 0 {
			return false, "project administration requires local workstation access"
		}
		sub := rest[slash:]
		switch {
		case sub == "/settings":
			if m == "GET" {
				return true, "allowed"
			}
			return false, "modifying project settings requires local workstation access"
		case sub == "/files" || sub == "/file" || sub == "/search" || sub == "/changes" || sub == "/diff":
			if m == "GET" {
				return true, "allowed"
			}
			return false, "writing workspace files directly requires local workstation access"
		case strings.HasPrefix(sub, "/threads"),
			strings.HasPrefix(sub, "/worktrees") && m == "GET",
			strings.HasPrefix(sub, "/kanban"),
			strings.HasPrefix(sub, "/pr-monitor") && m == "GET",
			strings.HasPrefix(sub, "/pull-requests"),
			strings.HasPrefix(sub, "/notes"),
			strings.HasPrefix(sub, "/memory") && m == "GET",
			strings.HasPrefix(sub, "/watchers") && m == "GET":
			return true, "allowed"
		}
	}

	return false, fmt.Sprintf("endpoint %s %s is not permitted over remote access", m, p)
}

var (
	panelSessionPathRe = regexp.MustCompile(`^/api/v1/plugins/[a-z0-9][a-z0-9._-]{1,63}/panel-sessions(?:/([A-Za-z0-9_-]{43})(/call|/check)?)?$`)
	panelPagePathRe    = regexp.MustCompile(`^/api/v1/plugin-panels/[A-Za-z0-9_-]{43}/.`)
)

// isPanelSessionEndpoint matches opening, using and closing one plugin panel.
// Everything else about plugins stays on the workstation.
func isPanelSessionEndpoint(method, rawPath string) bool {
	match := panelSessionPathRe.FindStringSubmatch(rawPath)
	switch {
	case match == nil:
		return false
	case match[1] == "" || match[2] != "":
		return method == "POST"
	}
	return method == "DELETE"
}

// PanelPageKind classifies DecideRemotePanelPage outcomes.
type PanelPageKind string

const (
	PanelPageNo       PanelPageKind = "not_a_panel_page"
	PanelPageAllowed  PanelPageKind = "allowed"
	PanelPageRejected PanelPageKind = "rejected"
)

// PanelPageDecision says whether a request goes through without a device token.
type PanelPageDecision struct {
	Kind   PanelPageKind
	Reason string
}

// DecideRemotePanelPage recognizes the files of an open plugin panel. A
// sandboxed frame has no cookies and the origin "null", so the ticket in the
// path, which only an authenticated device can get, is checked by the daemon in
// place of the device token.
func DecideRemotePanelPage(method, rawPath string) PanelPageDecision {
	if !strings.HasPrefix(rawPath, "/api/v1/plugin-panels/") {
		return PanelPageDecision{Kind: PanelPageNo, Reason: "another endpoint"}
	}
	if method != "GET" && method != "HEAD" {
		return PanelPageDecision{Kind: PanelPageRejected, Reason: "panel files can only be read"}
	}
	if !panelPagePathRe.MatchString(rawPath) || path.Clean(rawPath) != rawPath {
		return PanelPageDecision{Kind: PanelPageRejected, Reason: "not the address of a panel file"}
	}
	return PanelPageDecision{Kind: PanelPageAllowed, Reason: "the ticket is the key"}
}

// PairRateLimiter defends /api/v1/remote/pair against brute-force token
// guessing (critical for public Cloudflare Tunnel endpoints).
type PairRateLimiter struct {
	maxFailures int
	window      time.Duration
	now         func() time.Time

	mu       sync.Mutex
	failures map[string][]time.Time
}

// NewPairRateLimiter creates a sliding-window failure limiter (defaults: 5 failures / 5m).
func NewPairRateLimiter(maxFailures int, window time.Duration, nowFn func() time.Time) *PairRateLimiter {
	if maxFailures <= 0 {
		maxFailures = 5
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &PairRateLimiter{
		maxFailures: maxFailures,
		window:      window,
		now:         nowFn,
		failures:    make(map[string][]time.Time),
	}
}

// Check returns (allowed, retryAfter) for clientKey.
func (l *PairRateLimiter) Check(clientKey string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	key := normalizeClientKey(clientKey)
	now := l.now()
	cutoff := now.Add(-l.window)
	var allowed bool
	var retryAfter time.Duration
	_ = lockscope.WithMutexLock(&l.mu, func() error {
		entries := pruneTimestamps(l.failures[key], cutoff)
		if len(entries) == 0 {
			delete(l.failures, key)
			allowed = true
			return nil
		}
		l.failures[key] = entries
		if len(entries) >= l.maxFailures {
			allowed = false
			retryAfter = entries[0].Add(l.window).Sub(now)
			if retryAfter < time.Second {
				retryAfter = time.Second
			}
			return nil
		}
		allowed = true
		return nil
	})
	return allowed, retryAfter
}

// RecordFailure records one failed pairing attempt for clientKey.
func (l *PairRateLimiter) RecordFailure(clientKey string) {
	if l == nil {
		return
	}
	key := normalizeClientKey(clientKey)
	now := l.now()
	cutoff := now.Add(-l.window)
	_ = lockscope.WithMutexLock(&l.mu, func() error {
		entries := pruneTimestamps(l.failures[key], cutoff)
		entries = append(entries, now)
		l.failures[key] = entries
		return nil
	})
}

// Reset clears failure history for clientKey after a successful pairing.
func (l *PairRateLimiter) Reset(clientKey string) {
	if l == nil {
		return
	}
	key := normalizeClientKey(clientKey)
	_ = lockscope.WithMutexLock(&l.mu, func() error {
		delete(l.failures, key)
		return nil
	})
}

func pruneTimestamps(in []time.Time, cutoff time.Time) []time.Time {
	out := in[:0]
	for _, ts := range in {
		if ts.After(cutoff) {
			out = append(out, ts)
		}
	}
	return out
}

func normalizeClientKey(raw string) string {
	k := strings.TrimSpace(raw)
	if k == "" {
		return "unknown"
	}
	return k
}
