package remote

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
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
	Config    Config
	Tailscale TailscaleInfo
}

// BindDecision specifies whether and where the optional remote listener may bind.
type BindDecision struct {
	Kind       BindDecisionKind
	BindHost   string
	Port       int
	AccessHost string
	Reason     string
}

// IsTailscaleIP reports whether rawIP falls strictly within Tailscale's CGNAT
// IPv4 range (100.64.0.0/10) or Tailscale's ULA IPv6 prefix (fd7a:115c:a1e0::/48).
// Wildcard (0.0.0.0 / ::) and arbitrary LAN/public IPs are strictly rejected.
func IsTailscaleIP(rawIP string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil {
		return false
	}
	v4Prefix := netip.MustParsePrefix("100.64.0.0/10")
	v6Prefix := netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	return v4Prefix.Contains(addr) || v6Prefix.Contains(addr)
}

// DecideRemoteBind deterministically validates remote listener configuration and
// guarantees Conduit never binds to 0.0.0.0 or starts remotely when disabled.
func DecideRemoteBind(f BindFacts) BindDecision {
	if !f.Config.Enabled {
		return BindDecision{Kind: BindDisabled, Reason: "remote access is disabled by default"}
	}
	mode := f.Config.Transport
	if mode == "" {
		mode = TransportTailscaleInterface
	}
	port := f.Config.Port
	if port == 0 && mode != TransportLoopbackTest {
		port = DefaultRemotePort
	}
	if mode != TransportLoopbackTest && (port < MinUserPort || port > MaxUserPort) {
		return BindDecision{
			Kind:   BindRejected,
			Reason: fmt.Sprintf("port %d must be between %d and %d", port, MinUserPort, MaxUserPort),
		}
	}
	if mode == TransportLoopbackTest {
		if port < 0 || port > MaxUserPort {
			return BindDecision{Kind: BindRejected, Reason: "invalid loopback test port"}
		}
		return BindDecision{
			Kind:       BindAllowed,
			BindHost:   "127.0.0.1",
			Port:       port,
			AccessHost: "127.0.0.1",
			Reason:     "loopback test transport allowed",
		}
	}

	if mode != TransportTailscaleInterface && mode != TransportTSNet {
		return BindDecision{
			Kind:   BindRejected,
			Reason: fmt.Sprintf("unsupported remote transport %q", mode),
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
			Kind:   BindRejected,
			Reason: "no active Tailscale interface IP (100.64.0.0/10 or fd7a:115c:a1e0::/48) detected; refusing to bind non-tailnet address",
		}
	}

	accessHost := strings.TrimSuffix(strings.TrimSpace(f.Tailscale.DNSName), ".")
	if accessHost == "" {
		accessHost = bindHost
	}
	return BindDecision{
		Kind:       BindAllowed,
		BindHost:   bindHost,
		Port:       port,
		AccessHost: accessHost,
		Reason:     "validated Tailscale tailnet address",
	}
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
	Kind           AuthDecisionKind
	MatchedIndex   int
	TailscaleUser  string
	Reason         string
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

// DecideRemoteOrigin validates CORS/WebSocket Origin headers against the bound
// tailnet host/IP (preventing cross-site WebSocket hijacking from public sites).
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
	return IsTailscaleIP(reqHost) || strings.HasSuffix(reqHost, ".ts.net")
}
