// Package remote owns Conduit's CON-22 / CON-32 pluggable remote access &
// mobile PWA domain types, pure deterministic security rules, pair brute-force
// rate limiting, and Stage-2 multi-machine descriptor contracts.
package remote

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrDisabled            = errors.New("remote access is disabled")
	ErrInvalidConfig       = errors.New("invalid remote access configuration")
	ErrTailscaleDown       = errors.New("tailscale interface is unavailable on this host")
	ErrProviderUnavailable = errors.New("selected remote access provider is unavailable on this host")
	ErrUnauthorized        = errors.New("remote access requires a valid device token or tailscale identity")
	ErrRateLimited         = errors.New("too many failed pairing attempts; please wait before retrying")
	ErrSessionUnknown      = errors.New("remote session not found")
)

// TransportMode selects how the optional remote listener binds.
type TransportMode string

const (
	// TransportTailscaleInterface binds strictly to the host's local Tailscale
	// CGNAT interface IP (100.64.0.0/10 or fd7a:115c:a1e0::/48) — never 0.0.0.0.
	TransportTailscaleInterface TransportMode = "tailscale0"
	// TransportTSNet uses Tailscale's embedded/tailnet HTTPS naming when
	// configured (falling back to the verified Tailscale interface bind if
	// standalone tsnet state is not provisioned).
	TransportTSNet TransportMode = "tsnet"
	// TransportLAN binds strictly to a verified private LAN interface IP
	// (192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, or fc00::/7) — never 0.0.0.0 or public IPs.
	TransportLAN TransportMode = "lan"
	// TransportCloudflare binds strictly to loopback 127.0.0.1:0 and exposes an
	// ephemeral Quick Tunnel (https://*.trycloudflare.com) or Named Tunnel via cloudflared.
	TransportCloudflare TransportMode = "cloudflare"
	// TransportLoopbackTest is reserved for automated integration tests that
	// exercise the remote listener & auth boundary on 127.0.0.1.
	TransportLoopbackTest TransportMode = "loopback_test"
)

// ProviderID identifies a top-level pluggable remote transport strategy.
type ProviderID string

const (
	ProviderTailscale  ProviderID = "tailscale"
	ProviderLAN        ProviderID = "lan"
	ProviderCloudflare ProviderID = "cloudflare"
	ProviderLoopback   ProviderID = "loopback_test"
)

// ProviderIDForTransport maps a persisted TransportMode to its strategy ProviderID.
func ProviderIDForTransport(mode TransportMode) ProviderID {
	switch mode {
	case TransportLAN:
		return ProviderLAN
	case TransportCloudflare:
		return ProviderCloudflare
	case TransportLoopbackTest:
		return ProviderLoopback
	default:
		return ProviderTailscale
	}
}

const (
	DefaultRemotePort          = 47821
	MinUserPort                = 1024
	MaxUserPort                = 65535
	DefaultPairingTTL          = 15 * time.Minute
	DefaultSessionTTL          = 30 * 24 * time.Hour
	CloudflareModeQuick        = "quick"
	CloudflareModeNamed        = "named"
	CloudflareTunnelCredKey    = "cloudflare_tunnel"
)

// Config persists non-secret remote listener settings. Remote access is ALWAYS
// disabled by default until explicitly enabled by the user (spec 021 §3).
// Tunnel tokens are NEVER stored in Config; they live exclusively in OS Keychain.
type Config struct {
	Enabled               bool          `json:"enabled"`
	Transport             TransportMode `json:"transport"`
	Port                  int           `json:"port"`
	Hostname              string        `json:"hostname,omitempty"`
	EnableHTTPS           bool          `json:"enable_https,omitempty"`
	RequireDeviceToken    bool          `json:"require_device_token"`
	AllowedTailscaleUsers []string      `json:"allowed_tailscale_users,omitempty"`
	LANBindIP             string        `json:"lan_bind_ip,omitempty"`
	CloudflareMode        string        `json:"cloudflare_mode,omitempty"`     // "quick" (default) | "named"
	CloudflareHostname    string        `json:"cloudflare_hostname,omitempty"` // custom domain for named tunnel
}

// NormalizedCloudflareMode returns "quick" or "named".
func (c Config) NormalizedCloudflareMode() string {
	if strings.EqualFold(strings.TrimSpace(c.CloudflareMode), CloudflareModeNamed) {
		return CloudflareModeNamed
	}
	return CloudflareModeQuick
}

// DefaultConfig returns the safe-by-default disabled remote configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:            false,
		Transport:          TransportTailscaleInterface,
		Port:               DefaultRemotePort,
		Hostname:           "conduit",
		RequireDeviceToken: true,
		CloudflareMode:     CloudflareModeQuick,
	}
}

// TailscaleInfo captures local Tailscale interface & identity probe results.
type TailscaleInfo struct {
	Available bool   `json:"available"`
	IPv4      string `json:"ipv4,omitempty"`
	IPv6      string `json:"ipv6,omitempty"`
	DNSName   string `json:"dns_name,omitempty"`
	LoginName string `json:"login_name,omitempty"`
	Backend   string `json:"backend_state,omitempty"`
}

// LANInfo captures local private Wi-Fi / Ethernet interface probe results.
type LANInfo struct {
	Available     bool     `json:"available"`
	IPv4          string   `json:"ipv4,omitempty"`
	IPv6          string   `json:"ipv6,omitempty"`
	InterfaceName string   `json:"interface_name,omitempty"`
	Addresses     []string `json:"addresses,omitempty"`
}

// CloudflareInfo captures local `cloudflared` availability and tunnel status.
type CloudflareInfo struct {
	Available       bool   `json:"available"`
	BinaryPath      string `json:"binary_path,omitempty"`
	Version         string `json:"version,omitempty"`
	TunnelMode      string `json:"tunnel_mode,omitempty"`
	TunnelURL       string `json:"tunnel_url,omitempty"`
	NamedConfigured bool   `json:"named_configured,omitempty"`
	Hostname        string `json:"hostname,omitempty"`
}

// ProviderAvailability summarizes one pluggable remote access strategy for UI display.
type ProviderAvailability struct {
	ID               ProviderID `json:"id"`
	Label            string     `json:"label"`
	Available        bool       `json:"available"`
	Summary          string     `json:"summary"`
	Detail           string     `json:"detail,omitempty"`
	InstallHint      string     `json:"install_hint,omitempty"`
	SupportsHTTPS    bool       `json:"supports_https"`
	RequiresInternet bool       `json:"requires_internet"`
	Addresses        []string   `json:"addresses,omitempty"`
}

// DeviceSession tracks one active or revocable remote device token/session.
type DeviceSession struct {
	ID               string     `json:"id"`
	Label            string     `json:"label"`
	TokenPreview     string     `json:"token_preview,omitempty"`
	TailscaleUser    string     `json:"tailscale_user,omitempty"`
	RemoteAddr       string     `json:"remote_addr,omitempty"`
	Paired           bool       `json:"paired"`
	CreatedAt        time.Time  `json:"created_at"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	PairingExpiresAt *time.Time `json:"pairing_expires_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	Revoked          bool       `json:"revoked"`
}

// IssuedToken is returned ONCE when generating a new pairing device token.
type IssuedToken struct {
	Session    DeviceSession `json:"session"`
	Token      string        `json:"token"`
	PairingURL string        `json:"pairing_url,omitempty"`
}

// MachineDescriptor prepares the daemon API for Stage-2 multi-machine federation
// (spec 021 §3) without breaking Stage-1 single-machine contracts.
type MachineDescriptor struct {
	MachineID  string        `json:"machine_id"`
	InstanceID string        `json:"instance_id"`
	Name       string        `json:"name"`
	Endpoint   string        `json:"endpoint,omitempty"`
	Transport  TransportMode `json:"transport,omitempty"`
	Online     bool          `json:"online"`
	Self       bool          `json:"self"`
}

// Status is the complete read model served by GET /api/v1/remote/status.
type Status struct {
	Config         Config                 `json:"config"`
	ActiveProvider ProviderID             `json:"active_provider"`
	Running        bool                   `json:"running"`
	IsHTTPS        bool                   `json:"is_https"`
	ListenAddr     string                 `json:"listen_addr,omitempty"`
	AccessURL      string                 `json:"access_url,omitempty"`
	HTTPSURL       string                 `json:"https_url,omitempty"`
	HTTPSWarning   string                 `json:"https_warning,omitempty"`
	Tailscale      TailscaleInfo          `json:"tailscale"`
	LAN            LANInfo                `json:"lan"`
	Cloudflare     CloudflareInfo         `json:"cloudflare"`
	Providers      []ProviderAvailability `json:"providers,omitempty"`
	ActiveSessions []DeviceSession        `json:"active_sessions"`
	Warning        string                 `json:"warning,omitempty"`
	Machines       []MachineDescriptor    `json:"machines"`
}
