package rules

import (
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/credentials"
)

func TestGeneratePKCE(t *testing.T) {
	pair, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	if pair.Method != "S256" || len(pair.Verifier) < 43 {
		t.Fatalf("unexpected PKCE pair: %+v", pair)
	}
	if got := PKCEChallengeS256(pair.Verifier); got != pair.Challenge {
		t.Fatalf("challenge mismatch: got %q want %q", got, pair.Challenge)
	}
	if pair.Challenge == pair.Verifier {
		t.Fatal("S256 challenge must differ from verifier")
	}
}

func TestDecideTokenRefresh(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	farFuture := now.Add(30 * time.Minute)
	soon := now.Add(60 * time.Second)
	past := now.Add(-10 * time.Second)

	cases := []struct {
		name string
		env  credentials.OAuthTokenEnvelope
		want TokenRefreshDecisionKind
	}{
		{
			name: "no expiry is valid",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok"},
			want: TokenValid,
		},
		{
			name: "far future is valid",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok", ExpiresAt: &farFuture, RefreshToken: "ref", TokenEndpoint: "https://auth.example/token"},
			want: TokenValid,
		},
		{
			name: "within leeway with refresh token triggers refresh",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok", ExpiresAt: &soon, RefreshToken: "ref", TokenEndpoint: "https://auth.example/token"},
			want: TokenNeedsRefresh,
		},
		{
			name: "within leeway without refresh token stays valid until actual expiry",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok", ExpiresAt: &soon},
			want: TokenValid,
		},
		{
			name: "past expiry without refresh token reports expired",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok", ExpiresAt: &past},
			want: TokenExpiredNoRefresh,
		},
		{
			name: "past expiry with refresh token triggers refresh",
			env:  credentials.OAuthTokenEnvelope{AccessToken: "tok", ExpiresAt: &past, RefreshToken: "ref", TokenEndpoint: "https://auth.example/token"},
			want: TokenNeedsRefresh,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecideTokenRefresh(now, tc.env, DefaultRefreshLeeway); got != tc.want {
				t.Fatalf("DecideTokenRefresh = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateOAuthEndpointURL(t *testing.T) {
	if _, err := ValidateOAuthEndpointURL("https://mcp.linear.app/authorize", false); err != nil {
		t.Fatalf("expected valid https URL, got %v", err)
	}
	if _, err := ValidateOAuthEndpointURL("http://mcp.linear.app/authorize", false); err == nil {
		t.Fatal("expected error for plain http non-loopback URL")
	}
	if _, err := ValidateOAuthEndpointURL("https://169.254.169.254/latest/meta-data", false); err == nil {
		t.Fatal("expected error for metadata link-local IP")
	}
	if _, err := ValidateOAuthEndpointURL("https://user:pass@mcp.linear.app/token", false); err == nil {
		t.Fatal("expected error for credential-bearing URL")
	}
	if _, err := ValidateOAuthEndpointURL("http://127.0.0.1:8080/token", true); err != nil {
		t.Fatalf("expected loopback URL allowed in test mode, got %v", err)
	}
	if _, err := ValidateOAuthEndpointURL("http://127.0.0.1:8080/token", false); err == nil {
		t.Fatal("expected loopback URL rejected when allowLoopback=false")
	}
}

func TestEncodeDecodeOAuthEnvelope(t *testing.T) {
	exp := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	raw, err := EncodeOAuthEnvelope(credentials.OAuthTokenEnvelope{
		AccessToken:   "lin_oauth_secret_1234567890",
		RefreshToken:  "ref_secret_9876543210",
		ClientID:      "cid_123",
		TokenEndpoint: "https://mcp.linear.app/token",
		ExpiresAt:     &exp,
	})
	if err != nil {
		t.Fatalf("EncodeOAuthEnvelope: %v", err)
	}
	decoded, ok := DecodeOAuthEnvelope(raw)
	if !ok {
		t.Fatal("expected DecodeOAuthEnvelope to succeed")
	}
	if decoded.AccessToken != "lin_oauth_secret_1234567890" || decoded.RefreshToken != "ref_secret_9876543210" {
		t.Fatalf("unexpected decoded envelope: %+v", decoded)
	}
	if _, ok := DecodeOAuthEnvelope("lin_api_plain_personal_key_123456"); ok {
		t.Fatal("plain API key must not decode as OAuth envelope")
	}
}
