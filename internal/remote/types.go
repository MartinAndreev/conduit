// Package remote owns Conduit's CON-22 optional Tailscale remote access &
// mobile PWA domain types and pure deterministic security rules, plus Stage-2
// multi-machine descriptor contracts.
package remote

import (
	"errors"
	"time"
)

var (
	ErrDisabled       = errors.New("remote access is disabled")
	ErrInvalidConfig  = errors.New("invalid remote access configuration")
	ErrTailscaleDown  = errors.New("tailscale interface is unavailable on this host")
	ErrUnauthorized   = errors.New("remote access requires a valid device token or tailscale identity")
	ErrSessionUnknown = errors.New("remote session not found")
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
	// TransportLoopbackTest is reserved for automated integration tests that
	// exercise the remote listener & auth boundary on 127.0.0.1.
	TransportLoopbackTest TransportMode = "loopback_test"
)

const (
	DefaultRemotePort = 47821
	MinUserPort       = 1024
	MaxUserPort       = 65535
)

// Config persists non-secret remote listener settings. Remote access is ALWAYS
// disabled by default until explicitly enabled by the user (spec 021 §3).
type Config struct {
	Enabled               bool          `json:"enabled"`
	Transport             TransportMode `json:"transport"`
	Port                  int           `json:"port"`
	Hostname              string        `json:"hostname,omitempty"`
	EnableHTTPS           bool          `json:"enable_https,omitempty"`
	RequireDeviceToken    bool          `json:"require_device_token"`
	AllowedTailscaleUsers []string      `json:"allowed_tailscale_users,omitempty"`
}

// DefaultConfig returns the safe-by-default disabled remote configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:            false,
		Transport:          TransportTailscaleInterface,
		Port:               DefaultRemotePort,
		Hostname:           "conduit",
		RequireDeviceToken: true,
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

// DeviceSession tracks one active or revocable remote device token/session.
type DeviceSession struct {
	ID            string    `json:"id"`
	Label         string    `json:"label"`
	TokenPreview  string    `json:"token_preview,omitempty"`
	TailscaleUser string    `json:"tailscale_user,omitempty"`
	RemoteAddr    string    `json:"remote_addr,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
	Revoked       bool      `json:"revoked"`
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
	Config         Config              `json:"config"`
	Running        bool                `json:"running"`
	ListenAddr     string              `json:"listen_addr,omitempty"`
	AccessURL      string              `json:"access_url,omitempty"`
	HTTPSURL       string              `json:"https_url,omitempty"`
	HTTPSWarning   string              `json:"https_warning,omitempty"`
	Tailscale      TailscaleInfo       `json:"tailscale"`
	ActiveSessions []DeviceSession     `json:"active_sessions"`
	Warning        string              `json:"warning,omitempty"`
	Machines       []MachineDescriptor `json:"machines"`
}
