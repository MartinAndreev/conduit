package credentialsinfra

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

func TestOAuthDiscoveryDCRPKCEAndRefresh(t *testing.T) {
	var gotVerifier string
	var gotChallenge string
	var serverURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              serverURL,
			"authorization_servers": []string{serverURL},
			"scopes_supported":      []string{"read", "write"},
		})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                serverURL,
			"authorization_endpoint":                serverURL + "/authorize",
			"token_endpoint":                        serverURL + "/token",
			"registration_endpoint":                 serverURL + "/register",
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"none"},
		})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["token_endpoint_auth_method"] != "none" {
			t.Errorf("expected token_endpoint_auth_method=none, got %v", body["token_endpoint_auth_method"])
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "dcr-client-123"})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			gotVerifier = r.Form.Get("code_verifier")
			if rules.PKCEChallengeS256(gotVerifier) != gotChallenge {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"pkce mismatch"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "lin_oauth_initial_token_abc123",
				"refresh_token": "ref_initial_xyz789",
				"token_type":    "Bearer",
				"expires_in":    3600,
				"scope":         "read write",
			})
		case "refresh_token":
			if r.Form.Get("refresh_token") != "ref_initial_xyz789" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "lin_oauth_refreshed_token_def456",
				"refresh_token": "ref_rotated_uvw012",
				"token_type":    "Bearer",
				"expires_in":    7200,
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()
	serverURL = ts.URL

	client := &OAuthClient{
		HTTPClient:    ts.Client(),
		AllowLoopback: true,
		Now:           func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) },
	}

	ctx := context.Background()
	meta, err := client.DiscoverMetadata(ctx, serverURL)
	if err != nil {
		t.Fatalf("DiscoverMetadata: %v", err)
	}
	if meta.RegistrationURL != serverURL+"/register" || meta.TokenURL != serverURL+"/token" {
		t.Fatalf("unexpected discovered metadata: %+v", meta)
	}

	pkce, err := rules.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	gotChallenge = pkce.Challenge
	state, err := rules.GenerateOAuthState()
	if err != nil {
		t.Fatalf("GenerateOAuthState: %v", err)
	}

	cb, err := StartLoopbackCallback(state, "Linear")
	if err != nil {
		t.Fatalf("StartLoopbackCallback: %v", err)
	}
	defer cb.Close()

	reg, err := client.RegisterDynamicClient(ctx, meta.RegistrationURL, cb.RedirectURI())
	if err != nil {
		t.Fatalf("RegisterDynamicClient: %v", err)
	}
	if reg.ClientID != "dcr-client-123" {
		t.Fatalf("unexpected client_id: %q", reg.ClientID)
	}

	// Simulate browser redirect back to loopback callback.
	cbResp, err := http.Get(cb.RedirectURI() + "?code=auth-code-999&state=" + state)
	if err != nil {
		t.Fatalf("loopback callback GET: %v", err)
	}
	_ = cbResp.Body.Close()

	cbRes := <-cb.ResultCh()
	if cbRes.Err != nil || cbRes.Code != "auth-code-999" {
		t.Fatalf("unexpected callback result: %+v", cbRes)
	}

	env, err := client.ExchangeAuthorizationCode(ctx, meta.TokenURL, reg.ClientID, reg.ClientSecret, cbRes.Code, cb.RedirectURI(), pkce.Verifier, serverURL)
	if err != nil {
		t.Fatalf("ExchangeAuthorizationCode: %v", err)
	}
	if env.AccessToken != "lin_oauth_initial_token_abc123" || env.RefreshToken != "ref_initial_xyz789" {
		t.Fatalf("unexpected token envelope: %+v", env)
	}

	refreshed, err := client.RefreshToken(ctx, env)
	if err != nil {
		t.Fatalf("RefreshToken: %v", err)
	}
	if refreshed.AccessToken != "lin_oauth_refreshed_token_def456" || refreshed.RefreshToken != "ref_rotated_uvw012" {
		t.Fatalf("unexpected refreshed envelope: %+v", refreshed)
	}
}

func TestGitHubDeviceFlowPoll(t *testing.T) {
	polls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "dev-code-1",
				"user_code":        "ABCD-1234",
				"verification_uri": "https://github.com/login/device",
				"expires_in":       60,
				"interval":         1,
			})
		case "/login/oauth/access_token":
			polls++
			if polls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "gho_device_flow_token_1234567890",
				"token_type":   "bearer",
				"scope":        "repo read:user",
			})
		}
	}))
	defer ts.Close()

	client := &OAuthClient{
		HTTPClient:          ts.Client(),
		AllowLoopback:       true,
		GitHubDeviceCodeURL: ts.URL + "/login/device/code",
		GitHubTokenURL:      ts.URL + "/login/oauth/access_token",
	}

	ctx := context.Background()
	dev, err := client.StartGitHubDeviceFlow(ctx, "gh-client-1", "repo read:user")
	if err != nil {
		t.Fatalf("StartGitHubDeviceFlow: %v", err)
	}
	if dev.UserCode != "ABCD-1234" {
		t.Fatalf("unexpected user_code: %q", dev.UserCode)
	}
	env, err := client.PollGitHubDeviceToken(ctx, "gh-client-1", dev)
	if err != nil {
		t.Fatalf("PollGitHubDeviceToken: %v", err)
	}
	if env.AccessToken != "gho_device_flow_token_1234567890" {
		t.Fatalf("unexpected access_token: %q", env.AccessToken)
	}
	if polls < 2 {
		t.Fatalf("expected at least 2 poll attempts, got %d", polls)
	}
}

func TestLoopbackCallbackRejectsStateMismatch(t *testing.T) {
	cb, err := StartLoopbackCallback("expected-state-123", "Linear")
	if err != nil {
		t.Fatalf("StartLoopbackCallback: %v", err)
	}
	defer cb.Close()

	resp, err := http.Get(cb.RedirectURI() + "?code=stolen&state=wrong-state")
	if err != nil {
		t.Fatalf("GET callback: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on state mismatch, got %d", resp.StatusCode)
	}
	res := <-cb.ResultCh()
	if res.Err == nil || !strings.Contains(res.Err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error, got %+v", res)
	}
}
