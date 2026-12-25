package rules

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/credentials"
)

// DefaultRefreshLeeway refreshes OAuth access tokens proactively before they expire.
const DefaultRefreshLeeway = 2 * time.Minute

// PKCEPair holds a generated RFC 7636 PKCE verifier and its S256 challenge.
type PKCEPair struct {
	Verifier  string
	Challenge string
	Method    string
}

// GeneratePKCE produces a cryptographically random RFC 7636 S256 PKCE pair.
func GeneratePKCE() (PKCEPair, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return PKCEPair{}, fmt.Errorf("generate pkce verifier: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	return PKCEPair{
		Verifier:  verifier,
		Challenge: PKCEChallengeS256(verifier),
		Method:    "S256",
	}, nil
}

// PKCEChallengeS256 computes BASE64URL-ENCODE(SHA256(ASCII(verifier))).
func PKCEChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// GenerateOAuthState returns a URL-safe random CSRF state nonce.
func GenerateOAuthState() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// TokenRefreshDecisionKind classifies whether an OAuth token is usable or needs refresh.
type TokenRefreshDecisionKind string

const (
	TokenValid            TokenRefreshDecisionKind = "valid"
	TokenNeedsRefresh     TokenRefreshDecisionKind = "needs_refresh"
	TokenExpiredNoRefresh TokenRefreshDecisionKind = "expired_no_refresh"
)

// DecideTokenRefresh deterministically decides whether an OAuth token envelope
// should be used directly, proactively refreshed, or reported expired.
func DecideTokenRefresh(now time.Time, env credentials.OAuthTokenEnvelope, leeway time.Duration) TokenRefreshDecisionKind {
	if leeway <= 0 {
		leeway = DefaultRefreshLeeway
	}
	if env.ExpiresAt == nil || env.ExpiresAt.IsZero() {
		return TokenValid
	}
	hasRefresh := strings.TrimSpace(env.RefreshToken) != "" && strings.TrimSpace(env.TokenEndpoint) != ""
	if now.Add(leeway).Before(*env.ExpiresAt) {
		return TokenValid
	}
	if hasRefresh {
		return TokenNeedsRefresh
	}
	if !now.Before(*env.ExpiresAt) {
		return TokenExpiredNoRefresh
	}
	return TokenValid
}

// ValidateOAuthEndpointURL validates an OAuth discovery, authorization, token,
// or registration URL. HTTPS is required for non-loopback hosts; private/link-local
// IPs (such as cloud metadata 169.254.169.254) are rejected unless allowLoopback is set.
func ValidateOAuthEndpointURL(rawURL string, allowLoopback bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("oauth endpoint URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid oauth endpoint URL: %w", err)
	}
	if u.User != nil {
		return nil, errors.New("oauth endpoint URL must not contain userinfo credentials")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, errors.New("oauth endpoint URL missing host")
	}
	isLoopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		// Allowed for public hosts (and loopback when allowed).
	case "http":
		if !allowLoopback || !isLoopback {
			return nil, errors.New("oauth endpoint URL must use https")
		}
	default:
		return nil, fmt.Errorf("unsupported oauth endpoint scheme %q", u.Scheme)
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			if !allowLoopback {
				return nil, errors.New("loopback oauth endpoint URL is not allowed")
			}
			return u, nil
		}
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return nil, errors.New("oauth endpoint URL targets a forbidden link-local or multicast address")
		}
		if ip.IsPrivate() {
			return nil, errors.New("oauth endpoint URL targets a private IP address")
		}
	}
	return u, nil
}

// EncodeOAuthEnvelope serializes an OAuthTokenEnvelope for OS Keychain storage.
func EncodeOAuthEnvelope(env credentials.OAuthTokenEnvelope) (string, error) {
	if strings.TrimSpace(env.AccessToken) == "" {
		return "", errors.New("oauth access_token is required")
	}
	env.ConduitOAuthV1 = true
	if env.TokenType == "" {
		env.TokenType = "Bearer"
	}
	if env.IssuedAt.IsZero() {
		env.IssuedAt = time.Now().UTC()
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("encode oauth token envelope: %w", err)
	}
	return string(raw), nil
}

// DecodeOAuthEnvelope inspects a raw Keychain secret string and decodes it if
// it is a Conduit OAuth v1 JSON envelope. Plain API tokens return (zero, false).
func DecodeOAuthEnvelope(rawSecret string) (credentials.OAuthTokenEnvelope, bool) {
	trimmed := strings.TrimSpace(rawSecret)
	if !strings.HasPrefix(trimmed, "{") || !strings.Contains(trimmed, `"__conduit_oauth_v1"`) {
		return credentials.OAuthTokenEnvelope{}, false
	}
	var env credentials.OAuthTokenEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return credentials.OAuthTokenEnvelope{}, false
	}
	if !env.ConduitOAuthV1 || strings.TrimSpace(env.AccessToken) == "" {
		return credentials.OAuthTokenEnvelope{}, false
	}
	return env, true
}
