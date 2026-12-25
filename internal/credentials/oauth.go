package credentials

import (
	"context"
	"time"
)

// OAuthMetadata holds discovered RFC 9728 + RFC 8414 OAuth server endpoints.
type OAuthMetadata struct {
	Resource             string   `json:"resource,omitempty"`
	Issuer               string   `json:"issuer,omitempty"`
	AuthorizationURL     string   `json:"authorization_endpoint"`
	TokenURL             string   `json:"token_endpoint"`
	RegistrationURL      string   `json:"registration_endpoint,omitempty"`
	ScopesSupported      []string `json:"scopes_supported,omitempty"`
	CodeChallengeMethods []string `json:"code_challenge_methods_supported,omitempty"`
	TokenAuthMethods     []string `json:"token_endpoint_auth_methods_supported,omitempty"`
}

// DynamicClientRegistration holds the RFC 7591 client registration result.
type DynamicClientRegistration struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// DeviceAuthorizationResponse holds RFC 8628 device flow initiation data.
type DeviceAuthorizationResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// LoopbackCallbackResult carries the single OAuth callback response received
// by a temporary loopback callback listener.
type LoopbackCallbackResult struct {
	Code string
	Err  error
}

// LoopbackCallbackHandle abstracts a temporary 127.0.0.1 OAuth callback server.
type LoopbackCallbackHandle interface {
	RedirectURI() string
	ResultCh() <-chan LoopbackCallbackResult
	Close()
}

// OAuthClient defines the infrastructure port used by app/credentials to run
// browser OAuth 2.1 PKCE + DCR, GitHub Device Flow, and automatic token refresh.
type OAuthClient interface {
	DiscoverMetadata(ctx context.Context, resourceURL string) (OAuthMetadata, error)
	RegisterDynamicClient(ctx context.Context, registrationEndpoint, redirectURI string) (DynamicClientRegistration, error)
	StartLoopback(expectedState, providerLabel string) (LoopbackCallbackHandle, error)
	ExchangeAuthorizationCode(
		ctx context.Context,
		tokenEndpoint string,
		clientID string,
		clientSecret string,
		code string,
		redirectURI string,
		codeVerifier string,
		resourceURL string,
	) (OAuthTokenEnvelope, error)
	RefreshToken(ctx context.Context, env OAuthTokenEnvelope) (OAuthTokenEnvelope, error)
	StartGitHubDeviceFlow(ctx context.Context, clientID, scope string) (DeviceAuthorizationResponse, error)
	PollGitHubDeviceToken(ctx context.Context, clientID string, dev DeviceAuthorizationResponse) (OAuthTokenEnvelope, error)
	ProbeAccountInfo(ctx context.Context, provider, accessToken, baseURL string) (account string, siteURL string)
}

// OAuthFlowStatus classifies the lifecycle state of an interactive browser OAuth session.
type OAuthFlowStatus string

const (
	OAuthStatusPending   OAuthFlowStatus = "pending"
	OAuthStatusCompleted OAuthFlowStatus = "completed"
	OAuthStatusFailed    OAuthFlowStatus = "failed"
	OAuthStatusCancelled OAuthFlowStatus = "cancelled"
)

// OAuthSessionView is the safe, redacted HTTP view of an active or recently
// finished interactive OAuth login session. Never carries access/refresh tokens.
type OAuthSessionView struct {
	FlowID           string          `json:"flow_id"`
	Provider         string          `json:"provider"`
	FlowKind         OAuthFlowKind   `json:"flow_kind"`
	Status           OAuthFlowStatus `json:"status"`
	AuthorizationURL string          `json:"authorization_url,omitempty"`
	VerificationURI  string          `json:"verification_uri,omitempty"`
	UserCode         string          `json:"user_code,omitempty"`
	ExpiresAt        *time.Time      `json:"expires_at,omitempty"`
	Error            string          `json:"error,omitempty"`
	Descriptor       *Descriptor     `json:"descriptor,omitempty"`
}
