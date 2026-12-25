package credentials

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	defaultOAuthFlowTimeout = 5 * time.Minute
	tokenRefreshTimeout     = 15 * time.Second
)

// ErrOAuthUnavailable reports that no OAuth client was wired on the daemon.
var ErrOAuthUnavailable = errors.New("browser oauth is not configured on this daemon")

// ErrOAuthFlowNotFound reports an unknown or expired OAuth flow ID.
var ErrOAuthFlowNotFound = errors.New("oauth flow not found")

// StartOAuthRequest begins a 1-click browser OAuth flow for an integration.
type StartOAuthRequest struct {
	Provider    string `json:"provider"`
	ResourceURL string `json:"resource_url,omitempty"`
	ClientID    string `json:"client_id,omitempty"`
	Scope       string `json:"scope,omitempty"`
	OpenBrowser *bool  `json:"open_browser,omitempty"`
}

type activeOAuthFlow struct {
	view   domain.OAuthSessionView
	cancel context.CancelFunc
}

type refreshWaiter struct {
	done chan struct{}
	env  domain.OAuthTokenEnvelope
	err  error
}

// SaveOAuthToken encodes and stores an OAuth token envelope exclusively in OS
// Keychain, returning the safe redacted descriptor.
func (s *Service) SaveOAuthToken(ctx context.Context, rawProvider string, env domain.OAuthTokenEnvelope) (domain.Descriptor, error) {
	if s == nil || s.store == nil {
		return domain.Descriptor{}, domain.ErrUnsupportedPlatform
	}
	idNorm, err := rules.NormalizeProviderID(rawProvider)
	if err != nil {
		return domain.Descriptor{}, err
	}
	encoded, err := rules.EncodeOAuthEnvelope(env)
	if err != nil {
		return domain.Descriptor{}, err
	}
	account := strings.TrimSpace(env.Account)
	if account == "" {
		account = strings.TrimSpace(env.SiteURL)
	}
	if err := s.store.Set(ctx, idNorm, account, encoded); err != nil {
		return domain.Descriptor{}, rules.SanitizeError(err, env.AccessToken, env.RefreshToken, env.ClientSecret)
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if _, exists := s.providers[idNorm]; !exists {
			s.providers[idNorm] = domain.ProviderSpec{
				ID:               idNorm,
				Label:            strings.ToUpper(idNorm[:1]) + idNorm[1:],
				Description:      "OAuth 2.1 MCP integration",
				OAuthSupported:   true,
				OAuthFlow:        domain.OAuthFlowMCPDCRPKCE,
				OAuthResourceURL: env.ResourceURL,
			}
		}
		s.updatedAt[idNorm] = s.now()
		return nil
	})
	desc, err := s.GetStatus(ctx, idNorm)
	if err != nil {
		return domain.Descriptor{}, err
	}
	s.emit("credentials.updated", map[string]any{
		"provider": idNorm,
		"source":   desc.Source,
	})
	return desc, nil
}

// StartOAuth initiates an interactive browser OAuth flow (MCP DCR + PKCE,
// GitLab PKCE, or GitHub Device Flow) without requiring a cloud OAuth proxy.
func (s *Service) StartOAuth(ctx context.Context, req StartOAuthRequest) (domain.OAuthSessionView, error) {
	if s == nil || s.oauthClient == nil {
		return domain.OAuthSessionView{}, ErrOAuthUnavailable
	}
	if s.store == nil {
		return domain.OAuthSessionView{}, domain.ErrUnsupportedPlatform
	}
	providerID, err := rules.NormalizeProviderID(req.Provider)
	if err != nil {
		return domain.OAuthSessionView{}, err
	}

	var spec domain.ProviderSpec
	var known bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		spec, known = s.providers[providerID]
		return nil
	})

	flowKind := spec.OAuthFlow
	resourceURL := strings.TrimSpace(req.ResourceURL)
	if resourceURL == "" {
		resourceURL = spec.OAuthResourceURL
	}
	label := spec.Label
	if !known || label == "" {
		label = strings.ToUpper(providerID[:1]) + providerID[1:]
	}

	// Custom/third-party OAuth MCP server support via RFC 9728 + RFC 8414 + RFC 7591 DCR.
	if flowKind == domain.OAuthFlowNone {
		if resourceURL != "" {
			flowKind = domain.OAuthFlowMCPDCRPKCE
		} else {
			return domain.OAuthSessionView{}, fmt.Errorf("provider %q does not support browser OAuth (provide a resource_url for MCP OAuth discovery or use an API token)", providerID)
		}
	}

	flowID, err := id.New("oauth")
	if err != nil {
		return domain.OAuthSessionView{}, err
	}

	// Cancel any previously pending OAuth flow for the same provider.
	s.cancelPendingForProvider(providerID)

	openInBrowser := true
	if req.OpenBrowser != nil {
		openInBrowser = *req.OpenBrowser
	}

	switch flowKind {
	case domain.OAuthFlowMCPDCRPKCE:
		return s.startMCPDCRFlow(ctx, flowID, providerID, label, resourceURL, req.ClientID, req.Scope, openInBrowser)
	case domain.OAuthFlowPKCE:
		return s.startDirectPKCEFlow(ctx, flowID, providerID, label, resourceURL, req.ClientID, req.Scope, openInBrowser)
	case domain.OAuthFlowDeviceFlow:
		return s.startDeviceFlow(ctx, flowID, providerID, req.ClientID, req.Scope, openInBrowser)
	default:
		return domain.OAuthSessionView{}, fmt.Errorf("unsupported oauth flow kind %q", flowKind)
	}
}

// GetOAuthStatus returns the safe redacted status of an active or completed flow.
func (s *Service) GetOAuthStatus(flowID string) (domain.OAuthSessionView, error) {
	trimmed := strings.TrimSpace(flowID)
	if trimmed == "" {
		return domain.OAuthSessionView{}, ErrOAuthFlowNotFound
	}
	var view domain.OAuthSessionView
	var found bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if f, ok := s.flows[trimmed]; ok {
			view = f.view
			found = true
		}
		return nil
	})
	if !found {
		return domain.OAuthSessionView{}, ErrOAuthFlowNotFound
	}
	return view, nil
}

// CancelOAuth aborts a pending interactive OAuth flow and releases its loopback listener.
func (s *Service) CancelOAuth(flowID string) (domain.OAuthSessionView, error) {
	trimmed := strings.TrimSpace(flowID)
	var cancel context.CancelFunc
	var view domain.OAuthSessionView
	var found bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if f, ok := s.flows[trimmed]; ok {
			found = true
			if f.view.Status == domain.OAuthStatusPending {
				f.view.Status = domain.OAuthStatusCancelled
				cancel = f.cancel
			}
			view = f.view
		}
		return nil
	})
	if !found {
		return domain.OAuthSessionView{}, ErrOAuthFlowNotFound
	}
	if cancel != nil {
		cancel()
	}
	s.emit("credentials.oauth.updated", view)
	return view, nil
}

func (s *Service) startMCPDCRFlow(
	ctx context.Context,
	flowID, providerID, label, resourceURL, clientIDOverride, scopeOverride string,
	openInBrowser bool,
) (domain.OAuthSessionView, error) {
	if strings.TrimSpace(resourceURL) == "" {
		return domain.OAuthSessionView{}, fmt.Errorf("resource_url is required for %s OAuth discovery", providerID)
	}
	meta, err := s.oauthClient.DiscoverMetadata(ctx, resourceURL)
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	pkce, err := rules.GeneratePKCE()
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	state, err := rules.GenerateOAuthState()
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	cb, err := s.oauthClient.StartLoopback(state, label)
	if err != nil {
		return domain.OAuthSessionView{}, err
	}

	clientID := strings.TrimSpace(clientIDOverride)
	clientSecret := ""
	if clientID == "" {
		if strings.TrimSpace(meta.RegistrationURL) == "" {
			cb.Close()
			return domain.OAuthSessionView{}, fmt.Errorf("oauth server for %s does not advertise RFC 7591 dynamic registration; provide a client_id", providerID)
		}
		reg, rerr := s.oauthClient.RegisterDynamicClient(ctx, meta.RegistrationURL, cb.RedirectURI())
		if rerr != nil {
			cb.Close()
			return domain.OAuthSessionView{}, rerr
		}
		clientID = reg.ClientID
		clientSecret = reg.ClientSecret
	}

	scope := strings.TrimSpace(scopeOverride)
	if scope == "" {
		scope = defaultOAuthScope(providerID, meta.ScopesSupported)
	}

	authURL, err := buildAuthorizationURL(meta.AuthorizationURL, clientID, cb.RedirectURI(), state, pkce.Challenge, scope)
	if err != nil {
		cb.Close()
		return domain.OAuthSessionView{}, err
	}

	expiresAt := s.now().Add(defaultOAuthFlowTimeout)
	flowCtx, cancel := context.WithTimeout(context.Background(), defaultOAuthFlowTimeout)
	view := domain.OAuthSessionView{
		FlowID:           flowID,
		Provider:         providerID,
		FlowKind:         domain.OAuthFlowMCPDCRPKCE,
		Status:           domain.OAuthStatusPending,
		AuthorizationURL: authURL,
		ExpiresAt:        &expiresAt,
	}
	s.registerFlow(flowID, view, cancel)

	if openInBrowser && s.openBrowser != nil {
		_ = s.openBrowser(authURL)
	}

	go s.awaitLoopbackAndFinish(flowCtx, flowID, providerID, meta.TokenURL, clientID, clientSecret, pkce.Verifier, resourceURL, cb)
	return view, nil
}

func (s *Service) startDirectPKCEFlow(
	ctx context.Context,
	flowID, providerID, label, baseHost, clientIDOverride, scopeOverride string,
	openInBrowser bool,
) (domain.OAuthSessionView, error) {
	clientID := strings.TrimSpace(clientIDOverride)
	if clientID == "" && providerID == "gitlab" {
		clientID = s.defaultGitLabClientID
	}
	if clientID == "" {
		return domain.OAuthSessionView{}, fmt.Errorf("%s OAuth Client ID is required (create a public OAuth Application with PKCE enabled or use `glab auth login`)", label)
	}
	host := strings.TrimRight(strings.TrimSpace(baseHost), "/")
	if host == "" {
		host = "https://gitlab.com"
	}
	if _, err := rules.ValidateOAuthEndpointURL(host, false); err != nil {
		return domain.OAuthSessionView{}, err
	}

	pkce, err := rules.GeneratePKCE()
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	state, err := rules.GenerateOAuthState()
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	cb, err := s.oauthClient.StartLoopback(state, label)
	if err != nil {
		return domain.OAuthSessionView{}, err
	}

	scope := strings.TrimSpace(scopeOverride)
	if scope == "" {
		scope = "api read_user"
	}
	authURL, err := buildAuthorizationURL(host+"/oauth/authorize", clientID, cb.RedirectURI(), state, pkce.Challenge, scope)
	if err != nil {
		cb.Close()
		return domain.OAuthSessionView{}, err
	}

	expiresAt := s.now().Add(defaultOAuthFlowTimeout)
	flowCtx, cancel := context.WithTimeout(context.Background(), defaultOAuthFlowTimeout)
	view := domain.OAuthSessionView{
		FlowID:           flowID,
		Provider:         providerID,
		FlowKind:         domain.OAuthFlowPKCE,
		Status:           domain.OAuthStatusPending,
		AuthorizationURL: authURL,
		ExpiresAt:        &expiresAt,
	}
	s.registerFlow(flowID, view, cancel)

	if openInBrowser && s.openBrowser != nil {
		_ = s.openBrowser(authURL)
	}

	go s.awaitLoopbackAndFinish(flowCtx, flowID, providerID, host+"/oauth/token", clientID, "", pkce.Verifier, host, cb)
	return view, nil
}

func (s *Service) startDeviceFlow(
	ctx context.Context,
	flowID, providerID, clientIDOverride, scopeOverride string,
	openInBrowser bool,
) (domain.OAuthSessionView, error) {
	clientID := strings.TrimSpace(clientIDOverride)
	if clientID == "" && providerID == "github" {
		clientID = s.defaultGitHubClientID
	}
	if clientID == "" {
		return domain.OAuthSessionView{}, errors.New("GitHub OAuth Client ID is required for Device Flow (enable Device Flow on a GitHub OAuth App, set CONDUIT_GITHUB_OAUTH_CLIENT_ID, or run `gh auth login`)")
	}
	dev, err := s.oauthClient.StartGitHubDeviceFlow(ctx, clientID, scopeOverride)
	if err != nil {
		return domain.OAuthSessionView{}, err
	}
	ttl := time.Duration(dev.ExpiresIn) * time.Second
	if ttl <= 0 || ttl > 15*time.Minute {
		ttl = 15 * time.Minute
	}
	expiresAt := s.now().Add(ttl)
	flowCtx, cancel := context.WithTimeout(context.Background(), ttl)
	view := domain.OAuthSessionView{
		FlowID:           flowID,
		Provider:         providerID,
		FlowKind:         domain.OAuthFlowDeviceFlow,
		Status:           domain.OAuthStatusPending,
		AuthorizationURL: dev.VerificationURI,
		VerificationURI:  dev.VerificationURI,
		UserCode:         dev.UserCode,
		ExpiresAt:        &expiresAt,
	}
	s.registerFlow(flowID, view, cancel)

	if openInBrowser && s.openBrowser != nil {
		_ = s.openBrowser(dev.VerificationURI)
	}

	go func() {
		defer cancel()
		env, perr := s.oauthClient.PollGitHubDeviceToken(flowCtx, clientID, dev)
		if perr != nil {
			s.failFlow(flowID, perr)
			return
		}
		account, siteURL := s.oauthClient.ProbeAccountInfo(flowCtx, providerID, env.AccessToken, "")
		if account != "" {
			env.Account = account
		}
		if siteURL != "" {
			env.SiteURL = siteURL
		}
		desc, serr := s.SaveOAuthToken(context.Background(), providerID, env)
		if serr != nil {
			s.failFlow(flowID, serr)
			return
		}
		s.completeFlow(flowID, desc)
	}()

	return view, nil
}

func (s *Service) awaitLoopbackAndFinish(
	flowCtx context.Context,
	flowID, providerID, tokenEndpoint, clientID, clientSecret, verifier, resourceURL string,
	cb domain.LoopbackCallbackHandle,
) {
	defer cb.Close()
	select {
	case <-flowCtx.Done():
		s.failFlow(flowID, errors.New("browser sign-in timed out or was cancelled"))
		return
	case res := <-cb.ResultCh():
		if res.Err != nil {
			s.failFlow(flowID, res.Err)
			return
		}
		exchangeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		env, err := s.oauthClient.ExchangeAuthorizationCode(
			exchangeCtx,
			tokenEndpoint,
			clientID,
			clientSecret,
			res.Code,
			cb.RedirectURI(),
			verifier,
			resourceURL,
		)
		if err != nil {
			s.failFlow(flowID, err)
			return
		}
		account, siteURL := s.oauthClient.ProbeAccountInfo(exchangeCtx, providerID, env.AccessToken, resourceURL)
		if account != "" {
			env.Account = account
		}
		if siteURL != "" {
			env.SiteURL = siteURL
		}
		desc, serr := s.SaveOAuthToken(exchangeCtx, providerID, env)
		if serr != nil {
			s.failFlow(flowID, serr)
			return
		}
		s.completeFlow(flowID, desc)
	}
}

func (s *Service) ensureFreshOAuthEnvelope(ctx context.Context, providerID string, env domain.OAuthTokenEnvelope) (domain.OAuthTokenEnvelope, error) {
	decision := rules.DecideTokenRefresh(s.now(), env, rules.DefaultRefreshLeeway)
	switch decision {
	case rules.TokenValid:
		return env, nil
	case rules.TokenExpiredNoRefresh:
		return domain.OAuthTokenEnvelope{}, fmt.Errorf("%s OAuth token expired and has no refresh token; reconnect via Sign in with Browser", providerID)
	}
	if s.oauthClient == nil {
		return env, nil
	}

	// Single-flight refresh per provider so concurrent requests don't double-rotate refresh tokens.
	var waiter *refreshWaiter
	var leader bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if existing, ok := s.refresh[providerID]; ok {
			waiter = existing
			return nil
		}
		waiter = &refreshWaiter{done: make(chan struct{})}
		s.refresh[providerID] = waiter
		leader = true
		return nil
	})
	if !leader {
		select {
		case <-waiter.done:
			return waiter.env, waiter.err
		case <-ctx.Done():
			return domain.OAuthTokenEnvelope{}, ctx.Err()
		}
	}

	defer func() {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			delete(s.refresh, providerID)
			return nil
		})
		close(waiter.done)
	}()

	refreshCtx, cancel := context.WithTimeout(ctx, tokenRefreshTimeout)
	defer cancel()

	refreshed, err := s.oauthClient.RefreshToken(refreshCtx, env)
	if err != nil {
		// If the current access token hasn't actually expired yet, fall back to it gracefully.
		if env.ExpiresAt != nil && s.now().Before(*env.ExpiresAt) {
			waiter.env = env
			return env, nil
		}
		waiter.err = rules.SanitizeError(err, env.AccessToken, env.RefreshToken, env.ClientSecret)
		return domain.OAuthTokenEnvelope{}, waiter.err
	}
	if _, serr := s.SaveOAuthToken(refreshCtx, providerID, refreshed); serr != nil {
		// Still return the refreshed token in memory even if keychain write hiccupped.
		waiter.env = refreshed
		return refreshed, nil
	}
	waiter.env = refreshed
	return refreshed, nil
}

func (s *Service) registerFlow(flowID string, view domain.OAuthSessionView, cancel context.CancelFunc) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.flows == nil {
			s.flows = make(map[string]*activeOAuthFlow)
		}
		s.flows[flowID] = &activeOAuthFlow{view: view, cancel: cancel}
		return nil
	})
	s.emit("credentials.oauth.updated", view)
}

func (s *Service) cancelPendingForProvider(providerID string) {
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, f := range s.flows {
			if f.view.Provider == providerID && f.view.Status == domain.OAuthStatusPending {
				f.view.Status = domain.OAuthStatusCancelled
				if f.cancel != nil {
					cancels = append(cancels, f.cancel)
				}
			}
		}
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
}

func (s *Service) completeFlow(flowID string, desc domain.Descriptor) {
	var view domain.OAuthSessionView
	var ok bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if f, exists := s.flows[flowID]; exists {
			if f.view.Status == domain.OAuthStatusPending {
				f.view.Status = domain.OAuthStatusCompleted
				d := desc
				f.view.Descriptor = &d
				view = f.view
				ok = true
			}
		}
		return nil
	})
	if ok {
		s.emit("credentials.oauth.updated", view)
	}
}

func (s *Service) failFlow(flowID string, err error) {
	var view domain.OAuthSessionView
	var ok bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if f, exists := s.flows[flowID]; exists {
			if f.view.Status == domain.OAuthStatusPending {
				f.view.Status = domain.OAuthStatusFailed
				f.view.Error = rules.RedactSecrets(err.Error())
				view = f.view
				ok = true
			}
		}
		return nil
	})
	if ok {
		s.emit("credentials.oauth.updated", view)
	}
}

func (s *Service) emit(kind string, payload any) {
	if s != nil && s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func buildAuthorizationURL(authEndpoint, clientID, redirectURI, state, codeChallenge, scope string) (string, error) {
	u, err := url.Parse(authEndpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	if strings.TrimSpace(scope) != "" {
		q.Set("scope", strings.TrimSpace(scope))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func defaultOAuthScope(providerID string, supported []string) string {
	switch providerID {
	case "linear":
		return "read write"
	case "jira":
		return ""
	default:
		if len(supported) > 0 {
			return strings.Join(supported, " ")
		}
		return ""
	}
}
