package credentials

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const perProviderLookupTimeout = 3 * time.Second

// Config configures the credentials application service.
type Config struct {
	Store                 domain.Store
	CLIProbe              domain.CLISessionProbe
	OAuthClient           domain.OAuthClient
	OpenBrowser           func(url string) error
	PublishLive           func(kind string, payload any)
	DefaultGitHubClientID string
	DefaultGitLabClientID string
	Providers             []domain.ProviderSpec
	Now                   func() time.Time
}

// Service coordinates OS Keychain secret storage, interactive browser OAuth 2.1
// (PKCE, RFC 7591 DCR, RFC 8628 Device Flow) with automatic token refresh, and
// local `gh`/`glab`/`acli` CLI session reuse. It never writes plaintext secrets
// to disk or exposes raw tokens through its status read models.
type Service struct {
	store                 domain.Store
	cliProbe              domain.CLISessionProbe
	oauthClient           domain.OAuthClient
	openBrowser           func(url string) error
	publishLive           func(kind string, payload any)
	defaultGitHubClientID string
	defaultGitLabClientID string
	now                   func() time.Time

	mu        sync.Mutex
	providers map[string]domain.ProviderSpec
	updatedAt map[string]time.Time
	flows     map[string]*activeOAuthFlow
	refresh   map[string]*refreshWaiter
}

// NewService constructs a credential management service.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	specs := cfg.Providers
	if len(specs) == 0 {
		specs = domain.DefaultProviders()
	}
	providers := make(map[string]domain.ProviderSpec, len(specs))
	for _, spec := range specs {
		if id, err := rules.NormalizeProviderID(spec.ID); err == nil {
			spec.ID = id
			providers[id] = spec
		}
	}
	return &Service{
		store:                 cfg.Store,
		cliProbe:              cfg.CLIProbe,
		oauthClient:           cfg.OAuthClient,
		openBrowser:           cfg.OpenBrowser,
		publishLive:           cfg.PublishLive,
		defaultGitHubClientID: strings.TrimSpace(cfg.DefaultGitHubClientID),
		defaultGitLabClientID: strings.TrimSpace(cfg.DefaultGitLabClientID),
		now:                   nowFn,
		providers:             providers,
		updatedAt:             make(map[string]time.Time),
		flows:                 make(map[string]*activeOAuthFlow),
		refresh:               make(map[string]*refreshWaiter),
	}
}

// RegisterProvider registers an additional provider declared by a plugin manifest.
func (s *Service) RegisterProvider(spec domain.ProviderSpec) {
	id, err := rules.NormalizeProviderID(spec.ID)
	if err != nil {
		return
	}
	spec.ID = id
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if _, exists := s.providers[id]; !exists {
			if spec.Label == "" {
				spec.Label = strings.ToUpper(id[:1]) + id[1:]
			}
			s.providers[id] = spec
		}
		return nil
	})
}

// BackendName returns the human-readable OS Keychain backend label.
func (s *Service) BackendName() string {
	if s == nil || s.store == nil {
		return "Unavailable"
	}
	return s.store.BackendName()
}

// ListStatus returns redacted credential descriptors for all known providers.
// Raw secrets are never included in the returned descriptors.
func (s *Service) ListStatus(ctx context.Context) ([]domain.Descriptor, error) {
	var specs []domain.ProviderSpec
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		specs = make([]domain.ProviderSpec, 0, len(s.providers))
		for _, spec := range s.providers {
			specs = append(specs, spec)
		}
		return nil
	})

	order := map[string]int{"linear": 1, "github": 2, "gitlab": 3, "jira": 4, "clickup": 5}
	sort.Slice(specs, func(i, j int) bool {
		oi, oki := order[specs[i].ID]
		oj, okj := order[specs[j].ID]
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return specs[i].ID < specs[j].ID
	})

	out := make([]domain.Descriptor, 0, len(specs))
	for _, spec := range specs {
		desc, err := s.GetStatus(ctx, spec.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, desc)
	}
	return out, nil
}

// GetStatus returns the safe redacted descriptor for a single provider with a
// bounded lookup timeout so a locked OS keyring can never hang an HTTP request.
func (s *Service) GetStatus(ctx context.Context, rawProvider string) (domain.Descriptor, error) {
	id, err := rules.NormalizeProviderID(rawProvider)
	if err != nil {
		return domain.Descriptor{}, err
	}
	var spec domain.ProviderSpec
	var ok bool
	var updated time.Time
	var hasUpdated bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		spec, ok = s.providers[id]
		updated, hasUpdated = s.updatedAt[id]
		return nil
	})
	if !ok {
		spec = domain.ProviderSpec{
			ID:    id,
			Label: strings.ToUpper(id[:1]) + id[1:],
		}
	}

	requiresClientID := spec.OAuthRequiresClientID
	if id == "github" && s.defaultGitHubClientID != "" {
		requiresClientID = false
	}
	if id == "gitlab" && s.defaultGitLabClientID != "" {
		requiresClientID = false
	}

	desc := domain.Descriptor{
		Provider:              id,
		Label:                 spec.Label,
		Description:           spec.Description,
		Backend:               s.BackendName(),
		Source:                domain.SourceNone,
		CLITool:               spec.CLITool,
		OAuthSupported:        spec.OAuthSupported && s.oauthClient != nil,
		OAuthFlow:             spec.OAuthFlow,
		OAuthRequiresClientID: requiresClientID,
		OAuthResourceURL:      spec.OAuthResourceURL,
	}
	if hasUpdated {
		ts := updated
		desc.UpdatedAt = &ts
	}

	lookupCtx, cancel := context.WithTimeout(ctx, perProviderLookupTimeout)
	defer cancel()

	// Probe CLI session when supported (gh / glab / acli) so the UI can show reusability.
	var cliInfo domain.CLISessionInfo
	if s.cliProbe != nil && (spec.CLITool != "" || id == "github" || id == "gitlab" || id == "jira") {
		if info, perr := s.cliProbe.Probe(lookupCtx, id); perr == nil && info.Authenticated {
			cliInfo = info
			desc.CLIReusable = true
			desc.CLIAccount = info.Account
			if desc.CLITool == "" {
				desc.CLITool = info.Tool
			}
		}
	}

	if s.store != nil {
		account, secret, gerr := s.store.Get(lookupCtx, id)
		if gerr == nil && secret != "" {
			if env, isOAuth := rules.DecodeOAuthEnvelope(secret); isOAuth {
				desc.Source = domain.SourceOAuth
				desc.Configured = true
				desc.Account = strings.TrimSpace(env.Account)
				if desc.Account == "" {
					desc.Account = account
				}
				desc.MaskedHint = rules.MaskSecret(env.AccessToken)
				desc.OAuthExpiresAt = env.ExpiresAt
				desc.OAuthHasRefresh = strings.TrimSpace(env.RefreshToken) != "" && strings.TrimSpace(env.TokenEndpoint) != ""
				desc.OAuthScope = env.Scope
				desc.SiteURL = env.SiteURL
				if env.ResourceURL != "" {
					desc.OAuthResourceURL = env.ResourceURL
				}
				if rules.DecideTokenRefresh(s.now(), env, rules.DefaultRefreshLeeway) == rules.TokenExpiredNoRefresh {
					desc.Error = "OAuth session expired; click Sign in with Browser to reconnect"
				}
				return desc, nil
			}
			desc.Source = domain.SourceOSKeychain
			desc.Configured = true
			desc.Account = account
			desc.MaskedHint = rules.MaskSecret(secret)
			return desc, nil
		}
		if gerr != nil && !errors.Is(gerr, domain.ErrNotFound) && !errors.Is(gerr, domain.ErrUnsupportedPlatform) {
			desc.Error = rules.SanitizeError(gerr).Error()
		}
	}

	if cliInfo.Authenticated {
		desc.Source = domain.SourceCLISession
		desc.Configured = true
		desc.Account = cliInfo.Account
		if cliInfo.Token != "" {
			desc.MaskedHint = rules.MaskSecret(cliInfo.Token)
		}
	}

	return desc, nil
}

// SaveToken validates and stores a token exclusively in OS Keychain.
func (s *Service) SaveToken(ctx context.Context, rawProvider, account, secret string) (domain.Descriptor, error) {
	if s == nil || s.store == nil {
		return domain.Descriptor{}, domain.ErrUnsupportedPlatform
	}
	id, err := rules.NormalizeProviderID(rawProvider)
	if err != nil {
		return domain.Descriptor{}, err
	}
	if err := rules.ValidateSecret(secret); err != nil {
		return domain.Descriptor{}, err
	}
	if err := s.store.Set(ctx, id, strings.TrimSpace(account), strings.TrimSpace(secret)); err != nil {
		return domain.Descriptor{}, rules.SanitizeError(err, secret)
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if _, exists := s.providers[id]; !exists {
			s.providers[id] = domain.ProviderSpec{
				ID:    id,
				Label: strings.ToUpper(id[:1]) + id[1:],
			}
		}
		s.updatedAt[id] = s.now()
		return nil
	})
	return s.GetStatus(ctx, id)
}

// DeleteToken removes a stored secret from OS Keychain.
func (s *Service) DeleteToken(ctx context.Context, rawProvider string) (domain.Descriptor, error) {
	if s == nil || s.store == nil {
		return domain.Descriptor{}, domain.ErrUnsupportedPlatform
	}
	id, err := rules.NormalizeProviderID(rawProvider)
	if err != nil {
		return domain.Descriptor{}, err
	}
	if err := s.store.Delete(ctx, id); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.Descriptor{}, rules.SanitizeError(err)
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		delete(s.updatedAt, id)
		return nil
	})
	return s.GetStatus(ctx, id)
}

// ResolveSecret resolves the active secret for internal daemon / plugin process
// injection (OS Keychain takes precedence over reusable CLI sessions).
func (s *Service) ResolveSecret(ctx context.Context, rawProvider string) (domain.ResolvedSecret, error) {
	id, err := rules.NormalizeProviderID(rawProvider)
	if err != nil {
		return domain.ResolvedSecret{}, err
	}
	lookupCtx, cancel := context.WithTimeout(ctx, perProviderLookupTimeout)
	defer cancel()

	var storeErr error
	if s != nil && s.store != nil {
		account, secret, gerr := s.store.Get(lookupCtx, id)
		if gerr == nil && secret != "" {
			if env, isOAuth := rules.DecodeOAuthEnvelope(secret); isOAuth {
				refreshedEnv, rerr := s.ensureFreshOAuthEnvelope(ctx, id, env)
				if rerr != nil {
					storeErr = rerr
				} else {
					acc := strings.TrimSpace(refreshedEnv.Account)
					if acc == "" {
						acc = account
					}
					return domain.ResolvedSecret{
						Provider:    id,
						Source:      domain.SourceOAuth,
						Account:     acc,
						Secret:      refreshedEnv.AccessToken,
						AuthScheme:  "bearer",
						ResourceURL: refreshedEnv.ResourceURL,
						SiteURL:     refreshedEnv.SiteURL,
					}, nil
				}
			} else {
				return domain.ResolvedSecret{
					Provider: id,
					Source:   domain.SourceOSKeychain,
					Account:  account,
					Secret:   secret,
				}, nil
			}
		}
		if gerr != nil && !errors.Is(gerr, domain.ErrNotFound) && !errors.Is(gerr, domain.ErrUnsupportedPlatform) {
			storeErr = rules.SanitizeError(gerr)
		}
	}
	// Fall back to reusable authenticated CLI sessions (gh / glab / acli) consistently with GetStatus.
	if s != nil && s.cliProbe != nil {
		if info, perr := s.cliProbe.Probe(lookupCtx, id); perr == nil && info.Authenticated && info.Token != "" {
			return domain.ResolvedSecret{
				Provider: id,
				Source:   domain.SourceCLISession,
				Account:  info.Account,
				Secret:   info.Token,
				SiteURL:  info.Host,
			}, nil
		}
	}
	if storeErr != nil {
		return domain.ResolvedSecret{}, storeErr
	}
	return domain.ResolvedSecret{}, domain.ErrNotFound
}
