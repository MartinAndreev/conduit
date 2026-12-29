// Package lsp implements the application-layer LSP bridge pool managing lazy
// per-worktree language server sessions (gopls, tsserver, pyright, custom
// declarative profiles) and bounded shutdown cleanup.
package lsp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lsp/rules"
	"github.com/MartinAndreev/conduit/internal/lspinfra"
)

// Config configures the daemon-owned LSP bridge service.
type Config struct {
	Roots   queries.WorktreeRootResolver
	HomeDir func() (string, error)
}

// SyncRequest updates an editor buffer in its matching LSP server and returns diagnostics.
type SyncRequest struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
	Content    string
	Saved      bool
	WaitBudget time.Duration
}

// PositionRequest queries completion, definition, or hover at a 0-based cursor position.
type PositionRequest struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
	Content    string
	Line       int
	Character  int
}

type serverKey struct {
	root      string
	profileID string
	// contentHash is set for a plugin. Other files mean another server.
	contentHash string
}

func keyOf(root string, profile domain.Profile) serverKey {
	key := serverKey{root: root, profileID: profile.ID}
	if profile.Plugin != nil {
		key.contentHash = profile.Plugin.ContentHash
	}
	return key
}

type startingServer struct {
	plugin *domain.PluginRef
	cancel context.CancelFunc
	done   chan struct{}
}

// Service owns lazy per-worktree LSP client sessions and drains them cleanly on Shutdown.
type Service struct {
	roots   queries.WorktreeRootResolver
	homeDir func() (string, error)

	mu           sync.Mutex
	plugins      PluginServers
	clients      map[serverKey]*lspinfra.Client
	starting     map[serverKey]startingServer
	shuttingDown bool
}

func NewService(cfg Config) *Service {
	homeFn := cfg.HomeDir
	if homeFn == nil {
		homeFn = os.UserHomeDir
	}
	return &Service{
		roots:    cfg.Roots,
		homeDir:  homeFn,
		clients:  make(map[serverKey]*lspinfra.Client),
		starting: make(map[serverKey]startingServer),
	}
}

func (s *Service) home() string {
	if s.homeDir != nil {
		if h, err := s.homeDir(); err == nil {
			return h
		}
	}
	return ""
}

func (s *Service) resolveRoot(ctx context.Context, projectID, worktreeID string) (string, error) {
	if strings.TrimSpace(projectID) == "" {
		return "", fmt.Errorf("%w: project_id is required", domain.ErrInvalidPath)
	}
	root, err := s.roots.Resolve(ctx, projectID, worktreeID)
	if err != nil {
		return "", err
	}
	return filepath.Clean(root), nil
}

// ListProfiles returns all built-in + user/plugin declarative LSP profiles with
// local install & active-session status for the optional project/worktree.
func (s *Service) ListProfiles(ctx context.Context, projectID, worktreeID string) []domain.Profile {
	root := ""
	if strings.TrimSpace(projectID) != "" {
		if r, err := s.resolveRoot(ctx, projectID, worktreeID); err == nil {
			root = r
		}
	}
	profiles := s.loadProfiles(root)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range profiles {
			if root != "" {
				_, profiles[i].Running = s.clients[keyOf(root, profiles[i])]
			} else {
				for k := range s.clients {
					if k.profileID == profiles[i].ID {
						profiles[i].Running = true
						break
					}
				}
			}
		}
		return nil
	})
	return profiles
}

// SaveUserProfiles validates and persists user-owned LSP profiles in
// ~/.conduit/lsp-profiles.json, then returns the refreshed merged profile list.
func (s *Service) SaveUserProfiles(ctx context.Context, profiles []domain.Profile) ([]domain.Profile, error) {
	if err := lspinfra.SaveUserProfiles(s.home(), profiles); err != nil {
		return nil, err
	}
	return s.ListProfiles(ctx, "", ""), nil
}

func (s *Service) ensureClient(ctx context.Context, root string, profile domain.Profile) (*lspinfra.Client, error) {
	key := keyOf(root, profile)
	for {
		var (
			existing *lspinfra.Client
			waitCh   chan struct{}
			draining bool
			own      startingServer
			startCtx context.Context
		)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if s.shuttingDown {
				draining = true
				return nil
			}
			if c, ok := s.clients[key]; ok {
				existing = c
				return nil
			}
			if w, ok := s.starting[key]; ok {
				waitCh = w.done
				return nil
			}
			own = startingServer{plugin: profile.Plugin, done: make(chan struct{})}
			startCtx, own.cancel = context.WithCancel(ctx)
			s.starting[key] = own
			return nil
		})
		if draining {
			return nil, domain.ErrClosed
		}
		if existing != nil {
			return existing, nil
		}
		if waitCh != nil {
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		client, err := s.startClient(startCtx, root, profile)
		if err != nil && startCtx.Err() != nil && ctx.Err() == nil {
			err = fmt.Errorf("%w: %w", errPluginMoved, err)
		}
		own.cancel()
		var abortClose bool
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			delete(s.starting, key)
			if err == nil {
				if s.shuttingDown {
					abortClose = true
				} else {
					s.clients[key] = client
				}
			}
			close(own.done)
			return nil
		})
		if abortClose {
			_ = client.Close(context.Background())
			return nil, domain.ErrClosed
		}
		// FollowPlugins may have run before the server was in the list.
		if err == nil && !s.stillOffered(profile) {
			s.FollowPlugins()
			return nil, errPluginMoved
		}
		return client, err
	}
}

// SyncDocument syncs a buffer into its matching LSP server and returns diagnostics.
func (s *Service) SyncDocument(ctx context.Context, req SyncRequest) (domain.SyncResult, error) {
	root, err := s.resolveRoot(ctx, req.ProjectID, req.WorktreeID)
	if err != nil {
		return domain.SyncResult{}, err
	}
	uri, _, ok := rules.DecideDocumentURI(root, req.RelPath)
	if !ok {
		return domain.SyncResult{}, domain.ErrInvalidPath
	}

	client, match, err := s.openServer(ctx, root, req.RelPath, req.Content)
	profile, langID := match.profile, match.languageID
	if match.server.Kind != domain.ServerReady {
		return domain.SyncResult{
			ProfileID:   profile.ID,
			ServerName:  profile.Name,
			LanguageID:  langID,
			Status:      match.server.Kind,
			InstallHint: profile.InstallHint,
			Reason:      match.server.Reason,
			Diagnostics: []domain.Diagnostic{},
		}, nil
	}

	if err != nil {
		return domain.SyncResult{
			ProfileID:   profile.ID,
			ServerName:  profile.Name,
			LanguageID:  langID,
			Status:      domain.ServerFailed,
			Reason:      err.Error(),
			Diagnostics: []domain.Diagnostic{},
		}, nil
	}

	budget := req.WaitBudget
	if budget <= 0 {
		budget = 900 * time.Millisecond
	}
	diags, err := client.SyncDocument(ctx, uri, langID, req.Content, req.Saved, budget)
	if err != nil {
		return domain.SyncResult{}, err
	}
	if diags == nil {
		diags = []domain.Diagnostic{}
	}
	return domain.SyncResult{
		ProfileID:   profile.ID,
		ServerName:  profile.Name,
		LanguageID:  langID,
		Status:      domain.ServerReady,
		Available:   true,
		Diagnostics: diags,
	}, nil
}

func (s *Service) clientForPosition(ctx context.Context, req PositionRequest) (*lspinfra.Client, string, error) {
	root, err := s.resolveRoot(ctx, req.ProjectID, req.WorktreeID)
	if err != nil {
		return nil, "", err
	}
	uri, _, ok := rules.DecideDocumentURI(root, req.RelPath)
	if !ok {
		return nil, "", domain.ErrInvalidPath
	}
	client, match, err := s.openServer(ctx, root, req.RelPath, req.Content)
	switch match.server.Kind {
	case domain.ServerNoProfile:
		return nil, "", domain.ErrNoProfileForFile
	case domain.ServerNotInstalled:
		return nil, "", fmt.Errorf("%w: %s", domain.ErrServerUnavailable, match.profile.Command)
	}
	if err != nil {
		return nil, "", err
	}
	if req.Content != "" {
		_, _ = client.SyncDocument(ctx, uri, match.languageID, req.Content, false, 0)
	}
	return client, uri, nil
}

// Complete returns LSP autocomplete items at (Line, Character).
func (s *Service) Complete(ctx context.Context, req PositionRequest) ([]domain.CompletionItem, error) {
	client, uri, err := s.clientForPosition(ctx, req)
	if err != nil {
		if errors.Is(err, domain.ErrNoProfileForFile) || errors.Is(err, domain.ErrServerUnavailable) {
			return []domain.CompletionItem{}, nil
		}
		return nil, err
	}
	items, err := client.Complete(ctx, uri, domain.Position{Line: req.Line, Character: req.Character})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.CompletionItem{}
	}
	return items, nil
}

// Definition returns go-to-definition targets (mapped to worktree-relative paths).
func (s *Service) Definition(ctx context.Context, req PositionRequest) ([]domain.Location, error) {
	client, uri, err := s.clientForPosition(ctx, req)
	if err != nil {
		if errors.Is(err, domain.ErrNoProfileForFile) || errors.Is(err, domain.ErrServerUnavailable) {
			return []domain.Location{}, nil
		}
		return nil, err
	}
	locs, err := client.Definition(ctx, uri, domain.Position{Line: req.Line, Character: req.Character})
	if err != nil {
		return nil, err
	}
	if locs == nil {
		locs = []domain.Location{}
	}
	return locs, nil
}

// Hover returns markdown hover documentation at (Line, Character).
func (s *Service) Hover(ctx context.Context, req PositionRequest) (*domain.HoverResult, error) {
	client, uri, err := s.clientForPosition(ctx, req)
	if err != nil {
		if errors.Is(err, domain.ErrNoProfileForFile) || errors.Is(err, domain.ErrServerUnavailable) {
			return nil, nil
		}
		return nil, err
	}
	return client.Hover(ctx, uri, domain.Position{Line: req.Line, Character: req.Character})
}

// SignatureHelp returns active function signature & parameter documentation.
func (s *Service) SignatureHelp(ctx context.Context, req PositionRequest) (*domain.SignatureHelpResult, error) {
	client, uri, err := s.clientForPosition(ctx, req)
	if err != nil {
		if errors.Is(err, domain.ErrNoProfileForFile) || errors.Is(err, domain.ErrServerUnavailable) {
			return nil, nil
		}
		return nil, err
	}
	return client.SignatureHelp(ctx, uri, domain.Position{Line: req.Line, Character: req.Character})
}

// ActivePIDs returns PIDs of currently running LSP server processes (useful for tests/diagnostics).
func (s *Service) ActivePIDs() []int {
	var pids []int
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, c := range s.clients {
			pids = append(pids, c.PID())
		}
		return nil
	})
	return pids
}

// Shutdown drains and terminates every running LSP server process group concurrently.
func (s *Service) Shutdown(ctx context.Context) error {
	var clients []*lspinfra.Client
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.shuttingDown = true
		for k, c := range s.clients {
			clients = append(clients, c)
			delete(s.clients, k)
		}
		return nil
	})
	return closeClients(ctx, clients)
}

func closeClients(ctx context.Context, clients []*lspinfra.Client) error {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, c := range clients {
		wg.Add(1)
		go func(cl *lspinfra.Client) {
			defer wg.Done()
			if err := cl.Close(ctx); err != nil {
				_ = lockscope.WithMutexLock(&mu, func() error {
					errs = append(errs, err)
					return nil
				})
			}
		}(c)
	}
	wg.Wait()
	return errors.Join(errs...)
}
