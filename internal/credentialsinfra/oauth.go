package credentialsinfra

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

const maxOAuthResponseBytes = 256 * 1024

// Type aliases re-exported from domain credentials for convenience.
type (
	OAuthMetadata               = credentials.OAuthMetadata
	DynamicClientRegistration   = credentials.DynamicClientRegistration
	DeviceAuthorizationResponse = credentials.DeviceAuthorizationResponse
	LoopbackCallbackResult      = credentials.LoopbackCallbackResult
)

var _ credentials.OAuthClient = (*OAuthClient)(nil)

// OAuthClient performs OAuth 2.1 discovery, RFC 7591 DCR, PKCE token exchange,
// RFC 8628 Device Flow, token refresh, and best-effort account lookup.
type OAuthClient struct {
	HTTPClient    *http.Client
	AllowLoopback bool
	Now           func() time.Time
	// Optional overrides for deterministic testing (default to public endpoints).
	GitHubDeviceCodeURL string
	GitHubTokenURL      string
	LinearGraphQLURL    string
	AtlassianSitesURL   string
	GitHubUserURL       string
}

// NewOAuthClient creates an OAuthClient with safe timeouts.
func NewOAuthClient() *OAuthClient {
	return &OAuthClient{
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
		Now:        func() time.Time { return time.Now().UTC() },
	}
}

func (c *OAuthClient) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *OAuthClient) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// DiscoverMetadata resolves RFC 9728 protected-resource metadata and RFC 8414
// authorization-server metadata for resourceURL (e.g. https://mcp.linear.app).
func (c *OAuthClient) DiscoverMetadata(ctx context.Context, resourceURL string) (OAuthMetadata, error) {
	parsed, err := rules.ValidateOAuthEndpointURL(resourceURL, c.AllowLoopback)
	if err != nil {
		return OAuthMetadata{}, err
	}
	origin := parsed.Scheme + "://" + parsed.Host

	authServerBase := origin
	var protectedResource string
	var protectedScopes []string

	// Step 1: RFC 9728 Protected Resource Metadata (best-effort; 404 falls back to origin).
	var prm struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	if status, err := c.getJSON(ctx, origin+"/.well-known/oauth-protected-resource", &prm); err == nil && status == http.StatusOK {
		protectedResource = strings.TrimSpace(prm.Resource)
		protectedScopes = prm.ScopesSupported
		if len(prm.AuthorizationServers) > 0 && strings.TrimSpace(prm.AuthorizationServers[0]) != "" {
			if asURL, verr := rules.ValidateOAuthEndpointURL(prm.AuthorizationServers[0], c.AllowLoopback); verr == nil {
				authServerBase = strings.TrimRight(asURL.String(), "/")
			}
		}
	}

	// Step 2: RFC 8414 Authorization Server Metadata (with OIDC fallback).
	var meta OAuthMetadata
	status, err := c.getJSON(ctx, authServerBase+"/.well-known/oauth-authorization-server", &meta)
	if err != nil || status != http.StatusOK || meta.AuthorizationURL == "" || meta.TokenURL == "" {
		status2, err2 := c.getJSON(ctx, authServerBase+"/.well-known/openid-configuration", &meta)
		if err2 != nil || status2 != http.StatusOK || meta.AuthorizationURL == "" || meta.TokenURL == "" {
			if err != nil {
				return OAuthMetadata{}, fmt.Errorf("oauth discovery failed for %s: %w", origin, err)
			}
			return OAuthMetadata{}, fmt.Errorf("oauth discovery failed for %s (HTTP %d)", origin, status)
		}
	}

	// Validate discovered endpoints to prevent SSRF via malicious metadata.
	if _, err := rules.ValidateOAuthEndpointURL(meta.AuthorizationURL, c.AllowLoopback); err != nil {
		return OAuthMetadata{}, fmt.Errorf("invalid discovered authorization_endpoint: %w", err)
	}
	if _, err := rules.ValidateOAuthEndpointURL(meta.TokenURL, c.AllowLoopback); err != nil {
		return OAuthMetadata{}, fmt.Errorf("invalid discovered token_endpoint: %w", err)
	}
	if meta.RegistrationURL != "" {
		if _, err := rules.ValidateOAuthEndpointURL(meta.RegistrationURL, c.AllowLoopback); err != nil {
			return OAuthMetadata{}, fmt.Errorf("invalid discovered registration_endpoint: %w", err)
		}
	}
	if meta.Resource == "" {
		meta.Resource = protectedResource
	}
	if len(meta.ScopesSupported) == 0 {
		meta.ScopesSupported = protectedScopes
	}
	return meta, nil
}

// RegisterDynamicClient performs RFC 7591 Dynamic Client Registration for a
// public native loopback client (token_endpoint_auth_method: "none").
func (c *OAuthClient) RegisterDynamicClient(ctx context.Context, registrationEndpoint, redirectURI string) (DynamicClientRegistration, error) {
	if _, err := rules.ValidateOAuthEndpointURL(registrationEndpoint, c.AllowLoopback); err != nil {
		return DynamicClientRegistration{}, err
	}
	body := map[string]any{
		"client_name":                "Conduit",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return DynamicClientRegistration{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, registrationEndpoint, bytes.NewReader(encoded))
	if err != nil {
		return DynamicClientRegistration{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Conduit-OAuth/1.0")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return DynamicClientRegistration{}, fmt.Errorf("dynamic client registration request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return DynamicClientRegistration{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DynamicClientRegistration{}, fmt.Errorf("dynamic client registration failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(rules.RedactSecrets(string(raw))))
	}
	var reg DynamicClientRegistration
	if err := json.Unmarshal(raw, &reg); err != nil {
		return DynamicClientRegistration{}, fmt.Errorf("decode dynamic client registration: %w", err)
	}
	if strings.TrimSpace(reg.ClientID) == "" {
		return DynamicClientRegistration{}, errors.New("dynamic client registration returned empty client_id")
	}
	return reg, nil
}

// ExchangeAuthorizationCode exchanges an OAuth authorization code + PKCE verifier
// at tokenEndpoint and returns a populated OAuthTokenEnvelope.
func (c *OAuthClient) ExchangeAuthorizationCode(
	ctx context.Context,
	tokenEndpoint string,
	clientID string,
	clientSecret string,
	code string,
	redirectURI string,
	codeVerifier string,
	resourceURL string,
) (credentials.OAuthTokenEnvelope, error) {
	if _, err := rules.ValidateOAuthEndpointURL(tokenEndpoint, c.AllowLoopback); err != nil {
		return credentials.OAuthTokenEnvelope{}, err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"code_verifier": {codeVerifier},
	}
	if strings.TrimSpace(clientSecret) != "" {
		form.Set("client_secret", clientSecret)
	}
	tokResp, err := c.postTokenForm(ctx, tokenEndpoint, form, clientSecret)
	if err != nil {
		return credentials.OAuthTokenEnvelope{}, err
	}
	return c.tokenResponseToEnvelope(tokResp, clientID, clientSecret, tokenEndpoint, resourceURL, ""), nil
}

// RefreshToken refreshes an OAuthTokenEnvelope using its stored refresh_token.
func (c *OAuthClient) RefreshToken(ctx context.Context, env credentials.OAuthTokenEnvelope) (credentials.OAuthTokenEnvelope, error) {
	if strings.TrimSpace(env.RefreshToken) == "" {
		return credentials.OAuthTokenEnvelope{}, errors.New("oauth refresh token is not available")
	}
	if _, err := rules.ValidateOAuthEndpointURL(env.TokenEndpoint, c.AllowLoopback); err != nil {
		return credentials.OAuthTokenEnvelope{}, err
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {env.RefreshToken},
	}
	if strings.TrimSpace(env.ClientID) != "" {
		form.Set("client_id", env.ClientID)
	}
	if strings.TrimSpace(env.ClientSecret) != "" {
		form.Set("client_secret", env.ClientSecret)
	}
	tokResp, err := c.postTokenForm(ctx, env.TokenEndpoint, form, env.RefreshToken, env.ClientSecret)
	if err != nil {
		return credentials.OAuthTokenEnvelope{}, err
	}
	refreshed := c.tokenResponseToEnvelope(tokResp, env.ClientID, env.ClientSecret, env.TokenEndpoint, env.ResourceURL, env.RefreshToken)
	refreshed.Account = env.Account
	refreshed.SiteURL = env.SiteURL
	if refreshed.Scope == "" {
		refreshed.Scope = env.Scope
	}
	return refreshed, nil
}

// StartGitHubDeviceFlow initiates GitHub's RFC 8628 OAuth Device Flow (no client_secret needed).
func (c *OAuthClient) StartGitHubDeviceFlow(ctx context.Context, clientID, scope string) (DeviceAuthorizationResponse, error) {
	cid := strings.TrimSpace(clientID)
	if cid == "" {
		return DeviceAuthorizationResponse{}, errors.New("GitHub OAuth Client ID is required for Device Flow (or use `gh auth login`)")
	}
	endpoint := strings.TrimSpace(c.GitHubDeviceCodeURL)
	if endpoint == "" {
		endpoint = "https://github.com/login/device/code"
	}
	if _, err := rules.ValidateOAuthEndpointURL(endpoint, c.AllowLoopback); err != nil {
		return DeviceAuthorizationResponse{}, err
	}
	if strings.TrimSpace(scope) == "" {
		scope = "repo read:org read:user"
	}
	form := url.Values{
		"client_id": {cid},
		"scope":     {scope},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return DeviceAuthorizationResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Conduit-OAuth/1.0")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return DeviceAuthorizationResponse{}, fmt.Errorf("github device flow request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return DeviceAuthorizationResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DeviceAuthorizationResponse{}, fmt.Errorf("github device flow failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(rules.RedactSecrets(string(raw))))
	}
	var out DeviceAuthorizationResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return DeviceAuthorizationResponse{}, fmt.Errorf("decode github device flow response: %w", err)
	}
	if out.DeviceCode == "" || out.UserCode == "" || out.VerificationURI == "" {
		return DeviceAuthorizationResponse{}, errors.New("github device flow returned incomplete response (verify your OAuth App has Device Flow enabled)")
	}
	if out.Interval <= 0 {
		out.Interval = 5
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 900
	}
	return out, nil
}

// PollGitHubDeviceToken polls GitHub's device token endpoint until authorized,
// expired, denied, or ctx is cancelled.
func (c *OAuthClient) PollGitHubDeviceToken(ctx context.Context, clientID string, dev DeviceAuthorizationResponse) (credentials.OAuthTokenEnvelope, error) {
	endpoint := strings.TrimSpace(c.GitHubTokenURL)
	if endpoint == "" {
		endpoint = "https://github.com/login/oauth/access_token"
	}
	if _, err := rules.ValidateOAuthEndpointURL(endpoint, c.AllowLoopback); err != nil {
		return credentials.OAuthTokenEnvelope{}, err
	}
	interval := time.Duration(dev.Interval) * time.Second
	if interval < time.Second {
		interval = time.Second
	}
	deadline := c.now().Add(time.Duration(dev.ExpiresIn) * time.Second)

	for {
		if !c.now().Before(deadline) {
			return credentials.OAuthTokenEnvelope{}, errors.New("github device authorization code expired; please start again")
		}
		select {
		case <-ctx.Done():
			return credentials.OAuthTokenEnvelope{}, ctx.Err()
		case <-time.After(interval):
		}

		form := url.Values{
			"client_id":   {clientID},
			"device_code": {dev.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return credentials.OAuthTokenEnvelope{}, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Conduit-OAuth/1.0")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return credentials.OAuthTokenEnvelope{}, err
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
		_ = resp.Body.Close()
		if rerr != nil {
			return credentials.OAuthTokenEnvelope{}, rerr
		}
		var payload oauthTokenWireResponse
		if err := json.Unmarshal(raw, &payload); err != nil {
			return credentials.OAuthTokenEnvelope{}, fmt.Errorf("decode github device token response: %w", err)
		}
		if payload.AccessToken != "" {
			return c.tokenResponseToEnvelope(payload, clientID, "", endpoint, "", ""), nil
		}
		switch payload.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "expired_token":
			return credentials.OAuthTokenEnvelope{}, errors.New("github device authorization code expired")
		case "access_denied":
			return credentials.OAuthTokenEnvelope{}, errors.New("github sign-in was cancelled in the browser")
		default:
			msg := strings.TrimSpace(payload.ErrorDescription)
			if msg == "" {
				msg = payload.Error
			}
			if msg == "" {
				msg = fmt.Sprintf("unexpected device token response (HTTP %d)", resp.StatusCode)
			}
			return credentials.OAuthTokenEnvelope{}, errors.New(rules.RedactSecrets(msg))
		}
	}
}

// ProbeAccountInfo performs a best-effort lookup of the signed-in user/workspace
// and optional cloud site URL (such as Atlassian Jira cloudId API URL).
func (c *OAuthClient) ProbeAccountInfo(ctx context.Context, provider, accessToken, baseURL string) (account string, siteURL string) {
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "linear":
		if strings.Contains(strings.ToLower(baseURL), "mcp.linear.app") {
			mcpEndpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/mcp"
			if text, structured, ok := c.probeMCPTool(pctx, mcpEndpoint, accessToken, "GetCurrentUser", map[string]any{}); ok {
				raw := structured
				if len(raw) == 0 {
					raw = []byte(text)
				}
				var out struct {
					User struct {
						Name  string `json:"name"`
						Email string `json:"email"`
					} `json:"user"`
				}
				if json.Unmarshal(raw, &out) == nil {
					who := strings.TrimSpace(out.User.Email)
					if who == "" {
						who = strings.TrimSpace(out.User.Name)
					}
					if who != "" {
						return who, ""
					}
				}
			}
		}
		endpoint := strings.TrimSpace(c.LinearGraphQLURL)
		if endpoint == "" {
			endpoint = "https://api.linear.app/graphql"
		}
		body, _ := json.Marshal(map[string]string{
			"query": `{ viewer { name email } organization { name } }`,
		})
		req, err := http.NewRequestWithContext(pctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return "", ""
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return "", ""
		}
		defer resp.Body.Close()
		var out struct {
			Data struct {
				Viewer struct {
					Name  string `json:"name"`
					Email string `json:"email"`
				} `json:"viewer"`
				Organization struct {
					Name string `json:"name"`
				} `json:"organization"`
			} `json:"data"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, maxOAuthResponseBytes)).Decode(&out) == nil {
			who := strings.TrimSpace(out.Data.Viewer.Email)
			if who == "" {
				who = strings.TrimSpace(out.Data.Viewer.Name)
			}
			org := strings.TrimSpace(out.Data.Organization.Name)
			if who != "" && org != "" {
				return fmt.Sprintf("%s (%s)", who, org), ""
			}
			return who, ""
		}

	case "jira":
		if strings.Contains(strings.ToLower(baseURL), "mcp.atlassian.com") {
			mcpEndpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/v1/mcp"
			if text, structured, ok := c.probeMCPTool(pctx, mcpEndpoint, accessToken, "getAccessibleAtlassianResources", map[string]any{}); ok {
				raw := []byte(strings.TrimSpace(text))
				if len(raw) == 0 {
					raw = structured
				}
				var sites []struct {
					ID     string   `json:"id"`
					Name   string   `json:"name"`
					URL    string   `json:"url"`
					Scopes []string `json:"scopes"`
				}
				if json.Unmarshal(raw, &sites) == nil && len(sites) > 0 {
					s := sites[0]
					for _, cand := range sites {
						for _, sc := range cand.Scopes {
							if strings.Contains(strings.ToLower(sc), "jira") {
								s = cand
								break
							}
						}
					}
					label := strings.TrimSpace(s.Name)
					site := strings.TrimRight(strings.TrimSpace(s.URL), "/")
					if site != "" {
						if label != "" {
							label = fmt.Sprintf("%s (%s)", label, strings.TrimPrefix(site, "https://"))
						} else {
							label = site
						}
					}
					return label, site
				}
			}
		}
		endpoint := strings.TrimSpace(c.AtlassianSitesURL)
		if endpoint == "" {
			endpoint = "https://api.atlassian.com/oauth/token/accessible-resources"
		}
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return "", ""
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Accept", "application/json")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return "", ""
		}
		defer resp.Body.Close()
		var sites []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			URL  string `json:"url"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, maxOAuthResponseBytes)).Decode(&sites) == nil && len(sites) > 0 {
			s := sites[0]
			if s.ID != "" {
				apiBase := "https://api.atlassian.com/ex/jira/" + s.ID
				label := strings.TrimSpace(s.Name)
				if s.URL != "" {
					if label != "" {
						label = fmt.Sprintf("%s (%s)", label, strings.TrimPrefix(s.URL, "https://"))
					} else {
						label = s.URL
					}
				}
				return label, apiBase
			}
		}

	case "github":
		endpoint := strings.TrimSpace(c.GitHubUserURL)
		if endpoint == "" {
			endpoint = "https://api.github.com/user"
		}
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return "", ""
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "Conduit-OAuth/1.0")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return "", ""
		}
		defer resp.Body.Close()
		var user struct {
			Login string `json:"login"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, maxOAuthResponseBytes)).Decode(&user) == nil {
			return strings.TrimSpace(user.Login), ""
		}

	case "gitlab":
		host := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if host == "" {
			host = "https://gitlab.com"
		}
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, host+"/api/v4/user", nil)
		if err != nil {
			return "", ""
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Accept", "application/json")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return "", ""
		}
		defer resp.Body.Close()
		var user struct {
			Username string `json:"username"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, maxOAuthResponseBytes)).Decode(&user) == nil {
			return strings.TrimSpace(user.Username), host
		}
	}
	return "", ""
}

// StartLoopback satisfies credentials.OAuthClient by binding a temporary
// 127.0.0.1 callback server.
func (c *OAuthClient) StartLoopback(expectedState, providerLabel string) (credentials.LoopbackCallbackHandle, error) {
	return StartLoopbackCallback(expectedState, providerLabel)
}

// LoopbackCallbackServer is a short-lived 127.0.0.1 ephemeral HTTP server that
// receives exactly one OAuth authorization code callback and validates state.
type LoopbackCallbackServer struct {
	RedirectURIValue string
	ResultChannel    <-chan LoopbackCallbackResult

	server *http.Server
	once   sync.Once
}

func (s *LoopbackCallbackServer) RedirectURI() string                       { return s.RedirectURIValue }
func (s *LoopbackCallbackServer) ResultCh() <-chan LoopbackCallbackResult   { return s.ResultChannel }

// Close shuts down the temporary loopback callback server.
func (s *LoopbackCallbackServer) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
	})
}

// StartLoopbackCallback binds a temporary HTTP server exclusively to 127.0.0.1:0
// for one OAuth PKCE redirect.
func StartLoopbackCallback(expectedState, providerLabel string) (*LoopbackCallbackServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("bind loopback oauth callback: %w", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", addr.Port)

	resultCh := make(chan LoopbackCallbackResult, 1)
	var sendOnce sync.Once
	deliver := func(res LoopbackCallbackResult) {
		sendOnce.Do(func() {
			resultCh <- res
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		state := q.Get("state")
		if len(state) == 0 || subtle.ConstantTimeCompare([]byte(state), []byte(expectedState)) != 1 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, renderCallbackHTML(providerLabel, false, "Invalid OAuth state parameter. Please restart sign-in from Conduit."))
			deliver(LoopbackCallbackResult{Err: errors.New("oauth callback rejected: state mismatch")})
			return
		}
		if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
			desc := strings.TrimSpace(q.Get("error_description"))
			msg := errCode
			if desc != "" {
				msg = errCode + ": " + desc
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, renderCallbackHTML(providerLabel, false, msg))
			deliver(LoopbackCallbackResult{Err: errors.New(rules.RedactSecrets(msg))})
			return
		}
		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, renderCallbackHTML(providerLabel, false, "Authorization code missing from callback."))
			deliver(LoopbackCallbackResult{Err: errors.New("oauth callback missing authorization code")})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, renderCallbackHTML(providerLabel, true, "Connected! You can close this tab and return to Conduit."))
		deliver(LoopbackCallbackResult{Code: code})
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return &LoopbackCallbackServer{
		RedirectURIValue: redirectURI,
		ResultChannel:    resultCh,
		server:           srv,
	}, nil
}

func renderCallbackHTML(providerLabel string, ok bool, message string) string {
	title := "Conduit Sign-In"
	if strings.TrimSpace(providerLabel) != "" {
		title = html.EscapeString(providerLabel) + " · Conduit"
	}
	accent := "#34d399"
	heading := "Connected to Conduit"
	if !ok {
		accent = "#fb7185"
		heading = "Sign-in did not complete"
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>%s</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0b0e14;color:#e5e7eb;font-family:-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif;}
.card{max-width:420px;padding:28px 32px;border-radius:14px;background:#131823;border:1px solid #232b3b;text-align:center;box-shadow:0 20px 50px rgba(0,0,0,.45);}
.dot{width:12px;height:12px;border-radius:999px;background:%s;display:inline-block;margin-bottom:14px;}
h1{margin:0 0 8px;font-size:18px;font-weight:600;}
p{margin:0;font-size:13px;line-height:1.5;color:#9ca3af;}
</style></head><body><div class="card"><span class="dot"></span><h1>%s</h1><p>%s</p></div></body></html>`,
		title, accent, heading, html.EscapeString(message))
}

// OpenBrowserURL launches the OS default browser for an OAuth authorization URL.
func OpenBrowserURL(rawURL string) error {
	if _, err := rules.ValidateOAuthEndpointURL(rawURL, true); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

type oauthTokenWireResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (c *OAuthClient) postTokenForm(ctx context.Context, tokenEndpoint string, form url.Values, extraSecrets ...string) (oauthTokenWireResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oauthTokenWireResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Conduit-OAuth/1.0")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return oauthTokenWireResponse{}, fmt.Errorf("oauth token request failed: %w", rules.SanitizeError(err, extraSecrets...))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return oauthTokenWireResponse{}, err
	}
	var payload oauthTokenWireResponse
	_ = json.Unmarshal(raw, &payload)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || payload.Error != "" {
		msg := strings.TrimSpace(payload.ErrorDescription)
		if msg == "" {
			msg = strings.TrimSpace(payload.Error)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return oauthTokenWireResponse{}, fmt.Errorf("oauth token exchange failed (HTTP %d): %s", resp.StatusCode, rules.RedactSecrets(msg, extraSecrets...))
	}
	if strings.TrimSpace(payload.AccessToken) == "" {
		return oauthTokenWireResponse{}, errors.New("oauth token response missing access_token")
	}
	return payload, nil
}

func (c *OAuthClient) tokenResponseToEnvelope(
	resp oauthTokenWireResponse,
	clientID, clientSecret, tokenEndpoint, resourceURL, fallbackRefresh string,
) credentials.OAuthTokenEnvelope {
	now := c.now()
	var exp *time.Time
	if resp.ExpiresIn > 0 {
		t := now.Add(time.Duration(resp.ExpiresIn) * time.Second)
		exp = &t
	}
	refresh := strings.TrimSpace(resp.RefreshToken)
	if refresh == "" {
		refresh = strings.TrimSpace(fallbackRefresh)
	}
	tokenType := strings.TrimSpace(resp.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return credentials.OAuthTokenEnvelope{
		ConduitOAuthV1: true,
		AccessToken:    strings.TrimSpace(resp.AccessToken),
		RefreshToken:   refresh,
		TokenType:      tokenType,
		Scope:          strings.TrimSpace(resp.Scope),
		ClientID:       strings.TrimSpace(clientID),
		ClientSecret:   strings.TrimSpace(clientSecret),
		TokenEndpoint:  strings.TrimSpace(tokenEndpoint),
		ResourceURL:    strings.TrimSpace(resourceURL),
		ExpiresAt:      exp,
		IssuedAt:       now,
	}
}

func (c *OAuthClient) getJSON(ctx context.Context, endpoint string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Conduit-OAuth/1.0")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// probeMCPTool performs a minimal initialize + tools/call exchange against a
// remote Streamable HTTP MCP server to discover the signed-in user or site.
func (c *OAuthClient) probeMCPTool(
	ctx context.Context,
	endpoint, accessToken, toolName string,
	args map[string]any,
) (text string, structured json.RawMessage, ok bool) {
	post := func(sessionID string, payload map[string]any) (json.RawMessage, string, bool) {
		body, err := json.Marshal(payload)
		if err != nil {
			return nil, "", false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, "", false
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("User-Agent", "Conduit-OAuth/1.0")
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, "", false
		}
		defer resp.Body.Close()
		sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id"))
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
		if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, sid, false
		}
		var env struct {
			Result json.RawMessage `json:"result"`
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/event-stream") || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("event:")) || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("data:")) {
			sc := bufio.NewScanner(bytes.NewReader(raw))
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if !strings.HasPrefix(line, "data:") {
					continue
				}
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				var candidate struct {
					Result json.RawMessage `json:"result"`
				}
				if json.Unmarshal([]byte(data), &candidate) == nil && len(candidate.Result) > 0 {
					env = candidate
				}
			}
		} else {
			_ = json.Unmarshal(bytes.TrimSpace(raw), &env)
		}
		if len(env.Result) == 0 {
			return nil, sid, false
		}
		return env.Result, sid, true
	}

	_, sid, ok := post("", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]string{"name": "conduit", "version": "1.0.0"},
		},
	})
	if !ok {
		return "", nil, false
	}
	resRaw, _, ok := post(sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	if !ok {
		return "", nil, false
	}
	var toolRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if json.Unmarshal(resRaw, &toolRes) != nil || toolRes.IsError {
		return "", nil, false
	}
	var parts []string
	for _, b := range toolRes.Content {
		if strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), toolRes.StructuredContent, true
}
