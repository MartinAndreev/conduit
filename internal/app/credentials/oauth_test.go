package credentials_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	appcreds "github.com/MartinAndreev/conduit/internal/app/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
)

func TestStartOAuthLinearMCPDCRAndAutoRefresh(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	refreshCalls := 0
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
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "linear-dcr-1"})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "lin_oauth_first_1234567890",
				"refresh_token": "ref_token_1234567890",
				"token_type":    "Bearer",
				"expires_in":    180,
				"scope":         "read write",
			})
		case "refresh_token":
			refreshCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "lin_oauth_refreshed_9876543210",
				"refresh_token": "ref_token_rotated_987654",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		}
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"viewer":       map[string]any{"name": "Martin", "email": "martin@example.com"},
				"organization": map[string]any{"name": "Conduit"},
			},
		})
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()
	serverURL = ts.URL

	store := credentialsinfra.NewMemoryStore()
	oauthClient := &credentialsinfra.OAuthClient{
		HTTPClient:       ts.Client(),
		AllowLoopback:    true,
		Now:              func() time.Time { return now },
		LinearGraphQLURL: serverURL + "/graphql",
	}

	svc := appcreds.NewService(appcreds.Config{
		Store:       store,
		OAuthClient: oauthClient,
		Now:         func() time.Time { return now },
	})

	openBrowser := false
	session, err := svc.StartOAuth(context.Background(), appcreds.StartOAuthRequest{
		Provider:    "linear",
		ResourceURL: serverURL,
		OpenBrowser: &openBrowser,
	})
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if session.Status != credentials.OAuthStatusPending || session.AuthorizationURL == "" {
		t.Fatalf("unexpected initial session: %+v", session)
	}

	// Simulate user approving in browser and redirecting to loopback callback.
	parsedAuth, err := url.Parse(session.AuthorizationURL)
	if err != nil {
		t.Fatalf("parse authorization_url: %v", err)
	}
	redirectURI := parsedAuth.Query().Get("redirect_uri")
	state := parsedAuth.Query().Get("state")
	resp, err := http.Get(redirectURI + "?code=code-abc&state=" + state)
	if err != nil {
		t.Fatalf("simulate browser redirect: %v", err)
	}
	_ = resp.Body.Close()

	// Poll flow status until completed.
	deadline := time.Now().Add(3 * time.Second)
	var finalView credentials.OAuthSessionView
	for time.Now().Before(deadline) {
		finalView, err = svc.GetOAuthStatus(session.FlowID)
		if err != nil {
			t.Fatalf("GetOAuthStatus: %v", err)
		}
		if finalView.Status != credentials.OAuthStatusPending {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalView.Status != credentials.OAuthStatusCompleted || finalView.Descriptor == nil {
		t.Fatalf("expected completed flow, got %+v", finalView)
	}
	if finalView.Descriptor.Source != credentials.SourceOAuth || !finalView.Descriptor.OAuthHasRefresh {
		t.Fatalf("expected OAuth descriptor with refresh, got %+v", finalView.Descriptor)
	}
	if finalView.Descriptor.Account != "martin@example.com (Conduit)" {
		t.Fatalf("unexpected discovered account: %q", finalView.Descriptor.Account)
	}

	// ResolveSecret before leeway returns initial token without refreshing.
	resolved, err := svc.ResolveSecret(context.Background(), "linear")
	if err != nil {
		t.Fatalf("ResolveSecret initial: %v", err)
	}
	if resolved.Secret != "lin_oauth_first_1234567890" || resolved.AuthScheme != "bearer" {
		t.Fatalf("unexpected resolved initial secret: %+v", resolved)
	}
	if refreshCalls != 0 {
		t.Fatalf("expected 0 refreshes before expiry leeway, got %d", refreshCalls)
	}

	// Advance clock within 2m leeway -> ResolveSecret transparently refreshes & updates Keychain.
	now = now.Add(90 * time.Second)
	refreshed, err := svc.ResolveSecret(context.Background(), "linear")
	if err != nil {
		t.Fatalf("ResolveSecret refreshed: %v", err)
	}
	if refreshed.Secret != "lin_oauth_refreshed_9876543210" || refreshCalls != 1 {
		t.Fatalf("expected automatic refresh, got secret=%q refreshCalls=%d", refreshed.Secret, refreshCalls)
	}
}
