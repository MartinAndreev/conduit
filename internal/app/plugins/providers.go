package plugins

import (
	"fmt"
	"slices"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

// RegisterBuiltinPM binds an official built-in PMProvider implementation
// (e.g. conduit.linear, conduit.speckit, conduit.jira, conduit.clickup) so
// callers of PMProvider receive a live provider rather than an unstarted RPC stub.
func (s *Service) RegisterBuiltinPM(pluginID string, provider domain.PMProvider) {
	if pluginID == "" || provider == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.builtinPMs[pluginID] = provider
		return nil
	})
}

// PMProvider returns a typed PMProvider bound to either a registered official
// built-in provider or pluginID's isolated process host.
func (s *Service) PMProvider(pluginID string) (domain.PMProvider, error) {
	return providerFor(s, pluginID, domain.CapabilityPM, s.builtinPMs)
}

// RegisterBuiltinGitHost binds an official in-process GitHostProvider
// implementation (e.g. conduit.github or conduit.gitlab) so callers of
// GitHostProvider receive a live provider rather than an unstarted RPC stub.
func (s *Service) RegisterBuiltinGitHost(pluginID string, provider domain.GitHostProvider) {
	if pluginID == "" || provider == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.builtinGitHosts[pluginID] = provider
		return nil
	})
}

// GitHostProvider returns a typed GitHostProvider bound to either a registered
// official built-in provider or pluginID's isolated process host.
func (s *Service) GitHostProvider(pluginID string) (domain.GitHostProvider, error) {
	return providerFor(s, pluginID, domain.CapabilityGitHost, s.builtinGitHosts)
}

func providerFor[T any](s *Service, pluginID string, capability domain.ProviderCapability, builtins map[string]T) (T, error) {
	var provider T
	if _, err := s.find(pluginID); err != nil {
		return provider, err
	}
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		backend := mp.discovered.Manifest.Backend
		if backend == nil {
			return fmt.Errorf("plugin %s does not declare a backend", pluginID)
		}
		if !slices.Contains(backend.Capabilities, capability) {
			return fmt.Errorf("plugin %s does not declare capability %s", pluginID, capability)
		}
		if !mp.enabled {
			return fmt.Errorf("plugin %s is disabled", pluginID)
		}
		if !mp.decision.MayRun() {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		if builtin, ok := builtins[pluginID]; ok && !mp.host.HasOutOfProcessRuntime() {
			provider = builtin
			return nil
		}
		provider = any(pluginsinfra.NewRPCProvider(mp.host)).(T)
		return nil
	})
	return provider, err
}
