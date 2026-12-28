package lsp

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lsp/rules"
	"github.com/MartinAndreev/conduit/internal/lspinfra"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// PluginServers gives the language servers of the plugins that are enabled and
// approved.
type PluginServers interface {
	LanguageServers() []plugins.ContributedServer
	// CheckLanguageServer runs right before a start and refuses files other than
	// those behind contentHash.
	CheckLanguageServer(ctx context.Context, pluginID, contentHash string) error
}

const (
	pluginStopTimeout = 5 * time.Second
	// maxServerLookups bounds the search when a plugin keeps changing.
	maxServerLookups = 3
)

// errPluginMoved reports a plugin that is no longer as it was when its server
// was chosen.
var errPluginMoved = errors.New("the plugin of the language server changed")

// UsePlugins connects the plugins, which are created after this service.
func (s *Service) UsePlugins(servers PluginServers) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.plugins = servers
		return nil
	})
}

func (s *Service) pluginServers() PluginServers {
	var servers PluginServers
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		servers = s.plugins
		return nil
	})
	return servers
}

func (s *Service) contributed() []plugins.ContributedServer {
	if servers := s.pluginServers(); servers != nil {
		return servers.LanguageServers()
	}
	return nil
}

func (s *Service) loadProfiles(root string) []domain.Profile {
	return lspinfra.LoadProfiles(s.home(), root, pluginProfiles(s.contributed()))
}

func pluginProfiles(servers []plugins.ContributedServer) []domain.Profile {
	out := make([]domain.Profile, 0, len(servers))
	seen := make(map[string]int)
	for _, item := range servers {
		id := item.PluginID + "/" + item.Server.LanguageID
		if seen[id]++; seen[id] > 1 {
			id = fmt.Sprintf("%s/%d", id, seen[id])
		}
		program := path.Base(strings.ReplaceAll(item.Server.Command, `\`, "/"))
		out = append(out, domain.Profile{
			ID:          id,
			Name:        fmt.Sprintf("%s (%s)", item.LanguageName, program),
			LanguageIDs: []string{item.Server.LanguageID},
			Extensions:  item.Server.Extensions,
			Filenames:   item.Server.Filenames,
			Command:     item.Server.Command,
			Args:        item.Server.Args,
			InstallHint: item.Server.InstallHint,
			Source:      "plugin",
			Plugin: &domain.PluginRef{
				ID:          item.PluginID,
				Name:        item.PluginName,
				Dir:         item.PluginDir,
				ContentHash: item.ContentHash,
			},
		})
	}
	return out
}

type serverMatch struct {
	profile    domain.Profile
	languageID string
	server     rules.ServerDecision
}

// openServer finds the server of a file and starts it when needed. When the
// plugin changes in between, it searches again.
func (s *Service) openServer(ctx context.Context, root, relPath, content string) (*lspinfra.Client, serverMatch, error) {
	var match serverMatch
	var err error
	for range maxServerLookups {
		var matched bool
		match.profile, match.languageID, matched = rules.DecideProfileForFileWithContent(relPath, content, s.loadProfiles(root))
		match.server = rules.DecideServer(match.profile, matched)
		if match.server.Kind != domain.ServerReady {
			return nil, match, nil
		}
		var client *lspinfra.Client
		client, err = s.ensureClient(ctx, root, match.profile)
		if !errors.Is(err, errPluginMoved) {
			return client, match, err
		}
	}
	return nil, match, err
}

func (s *Service) startClient(ctx context.Context, root string, profile domain.Profile) (*lspinfra.Client, error) {
	if p := profile.Plugin; p != nil {
		servers := s.pluginServers()
		if servers == nil {
			return nil, errPluginMoved
		}
		if err := servers.CheckLanguageServer(ctx, p.ID, p.ContentHash); err != nil {
			return nil, fmt.Errorf("%w: %w", errPluginMoved, err)
		}
	}
	return lspinfra.StartClient(ctx, profile, root)
}

type pluginVersion struct{ id, contentHash string }

func (s *Service) offeredVersions() map[pluginVersion]bool {
	offered := make(map[pluginVersion]bool)
	for _, item := range s.contributed() {
		offered[pluginVersion{item.PluginID, item.ContentHash}] = true
	}
	return offered
}

func (s *Service) stillOffered(profile domain.Profile) bool {
	return profile.Plugin == nil || s.offeredVersions()[pluginVersion{profile.Plugin.ID, profile.Plugin.ContentHash}]
}

// FollowPlugins stops the servers of plugins that were disabled, changed or
// removed. A server that is still starting is told to stop, but not waited for:
// its own start can be what found the change.
func (s *Service) FollowPlugins() {
	offered := s.offeredVersions()
	gone := func(p *domain.PluginRef) bool {
		return p != nil && !offered[pluginVersion{p.ID, p.ContentHash}]
	}
	var clients []*lspinfra.Client
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for key, client := range s.clients {
			if gone(client.Profile().Plugin) {
				clients = append(clients, client)
				delete(s.clients, key)
			}
		}
		for _, server := range s.starting {
			if gone(server.plugin) {
				server.cancel()
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), pluginStopTimeout)
	defer cancel()
	_ = closeClients(ctx, clients)
}
