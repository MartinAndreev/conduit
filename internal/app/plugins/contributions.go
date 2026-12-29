package plugins

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

// maxGrammarBytes is also the limit of the editor.
const maxGrammarBytes = 2 << 20

var (
	// ErrPluginInactive reports a plugin that is disabled or waits for an approval.
	ErrPluginInactive = errors.New("plugin is not in use")
	// ErrLanguageNotFound reports a language that the plugin does not have.
	ErrLanguageNotFound = errors.New("plugin has no such language")
	// ErrGrammarTooLarge reports a grammar over the limit of the editor.
	ErrGrammarTooLarge = pluginsinfra.ErrPluginFileTooLarge
)

func (mp *managedPlugin) inUse() bool { return mp.enabled && mp.decision.MayRun() && !mp.moving }

// LanguageServers lists the servers of the plugins in use, ordered by plugin
// id and then as in the manifest. It does not wait for the first scan. The
// servers of built-in plugins are already profiles of Conduit.
func (s *Service) LanguageServers() []domain.ContributedServer {
	var out []domain.ContributedServer
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, mp := range s.plugins {
			if mp.inUse() && mp.discovered.Source != domain.SourceBuiltin {
				out = append(out, contributedServers(mp.discovered)...)
			}
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b domain.ContributedServer) int { return strings.Compare(a.PluginID, b.PluginID) })
	return out
}

func contributedServers(item pluginsinfra.DiscoveredPlugin) []domain.ContributedServer {
	contributes := item.Manifest.Contributes
	out := make([]domain.ContributedServer, 0, len(contributes.LanguageServers))
	for _, server := range contributes.LanguageServers {
		entry := domain.ContributedServer{
			PluginID:     item.Manifest.ID,
			PluginName:   item.Manifest.Name,
			PluginDir:    item.BaseDir,
			ContentHash:  item.ContentHash,
			LanguageName: server.LanguageID,
			Server:       server,
		}
		if i := slices.IndexFunc(contributes.Languages, func(l domain.LanguageSpec) bool { return l.ID == server.LanguageID }); i >= 0 {
			language := contributes.Languages[i]
			entry.LanguageName = language.Name
			if len(server.Extensions)+len(server.Filenames) == 0 {
				entry.Server.Extensions, entry.Server.Filenames = language.Extensions, language.Filenames
			}
		}
		out = append(out, entry)
	}
	return out
}

// CheckLanguageServer runs right before a language server of the plugin
// starts. It reads the folder again and refuses files other than those behind
// contentHash.
func (s *Service) CheckLanguageServer(ctx context.Context, pluginID, contentHash string) error {
	var host *pluginsinfra.ProcessHost
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if mp.discovered.ContentHash != contentHash {
			return fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
		}
		host = mp.host
		return nil
	}); err != nil {
		return err
	}
	err := s.checkStart(ctx, pluginID, host)
	replaced := errors.Is(err, errHostReplaced)
	if replaced || errors.Is(err, ErrPluginUntrusted) {
		// The plugin's own process, if it has one, still runs the old files.
		_ = host.Stop(ctx)
	}
	if replaced {
		s.startDiscovered(ctx, pluginID)
		return fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
	}
	return err
}

// Grammar returns the grammar file of a language from a plugin in use.
func (s *Service) Grammar(pluginID, languageID string) (string, error) {
	if _, err := s.find(pluginID); err != nil {
		return "", err
	}
	var dir, file string
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if !mp.inUse() {
			return fmt.Errorf("%w: %s", ErrPluginInactive, pluginID)
		}
		for _, language := range mp.discovered.Manifest.Contributes.Languages {
			if language.ID == languageID {
				dir, file = mp.discovered.BaseDir, language.Grammar
				return nil
			}
		}
		return fmt.Errorf("%w: %s", ErrLanguageNotFound, languageID)
	}); err != nil {
		return "", err
	}
	content, err := pluginsinfra.ReadPluginFile(dir, file, maxGrammarBytes)
	return string(content), err
}

// followEditor reports when the languages or the language servers in use are
// not the same as at the last call. Call it after every change of plugins,
// without holding mu.
func (s *Service) followEditor() {
	var changed bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		var parts []string
		for id, mp := range s.plugins {
			contributes := mp.discovered.Manifest.Contributes
			if mp.inUse() && mp.discovered.Source != domain.SourceBuiltin && len(contributes.Languages)+len(contributes.LanguageServers) > 0 {
				parts = append(parts, id+"@"+mp.discovered.ContentHash)
			}
		}
		slices.Sort(parts)
		current := strings.Join(parts, "\n")
		changed = current != s.editorState
		s.editorState = current
		return nil
	})
	if !changed {
		return
	}
	if s.onEditorChange != nil {
		s.onEditorChange()
	}
	s.emit("plugin.updated", "", "editor")
}

// ViewerExtensions lists the types of files that plugins in use can show.
func (s *Service) ViewerExtensions() []string {
	var out []string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, mp := range s.plugins {
			if !mp.inUse() {
				continue
			}
			for _, renderer := range mp.discovered.Manifest.Contributes.Renderers {
				out = append(out, renderer.Extensions...)
			}
		}
		return nil
	})
	slices.Sort(out)
	return slices.Compact(out)
}
