package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

const defaultDevInterval = 400 * time.Millisecond

// developmentLink is a folder that its author works on. The plugin runs from
// there and is read again when a file is saved.
type developmentLink struct {
	path       string
	problems   []domain.BuildProblem
	reloadedAt *time.Time
	stop       context.CancelFunc
}

// LinkDevelopment uses the plugin in dir without copying it. It needs an
// approval once, and again only when it wants new rights.
func (s *Service) LinkDevelopment(ctx context.Context, dir string) (domain.RuntimeSnapshot, error) {
	<-s.discovered
	path, err := s.developmentFolder(dir)
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	var pluginID string
	err = lockscope.WithMutexLock(&s.reloadMu, func() error {
		item, _, err := pluginsinfra.LoadPluginDir(ctx, path, domain.SourceDev)
		if err != nil {
			return pluginError(err)
		}
		pluginID = item.Manifest.ID
		var known *developmentLink
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			known = s.development[pluginID]
			return nil
		})
		if known != nil && known.path == path {
			return nil
		}
		if err := s.checkFree(pluginID); err != nil {
			return err
		}
		var before []domain.Connection
		if err := s.changeRecord(pluginID, func(record *pluginRecord) {
			before = record.Connections
			enabled := true
			*record = pluginRecord{Enabled: &enabled, Origin: &domain.OriginRecord{Origin: domain.Origin{Kind: domain.OriginDev, Path: path}}}
		}); err != nil {
			return err
		}
		_ = s.forgetSecrets(ctx, pluginID, before)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.development[pluginID] = &developmentLink{path: path}
			return nil
		})
		s.watch(pluginID, path)
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.reloadLinked(ctx, pluginID)
	return s.Get(pluginID)
}

func (s *Service) developmentFolder(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", installFailed(domain.InstallInvalidFolder, "%q is not an absolute path", dir)
	}
	path, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", &domain.InstallError{Code: domain.InstallInvalidFolder, Err: err}
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", installFailed(domain.InstallInvalidFolder, "%s is not a folder", dir)
	}
	if s.inPluginsDir(path) {
		return "", installFailed(domain.InstallInvalidFolder, "%s is already in the plugins folder", dir)
	}
	return path, nil
}

func (s *Service) inPluginsDir(path string) bool {
	plugins, err := filepath.EvalSymlinks(s.userPluginsDir)
	if err != nil {
		plugins = filepath.Clean(s.userPluginsDir)
	}
	relative, err := filepath.Rel(plugins, path)
	return err == nil && filepath.IsLocal(relative)
}

// readLinked reads the linked folders for a scan. The caller holds reloadMu.
func (s *Service) readLinked(ctx context.Context) ([]pluginsinfra.DiscoveredPlugin, []string) {
	links := map[string]string{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, record := range s.records {
			if record.Origin != nil && record.Origin.Kind == domain.OriginDev {
				links[pluginID] = record.Origin.Path
			}
		}
		return nil
	})
	maps.DeleteFunc(links, func(_, path string) bool { return s.inPluginsDir(path) })
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, path := range links {
			if s.development[pluginID] == nil {
				s.development[pluginID] = &developmentLink{path: path}
			}
		}
		return nil
	})
	var found []pluginsinfra.DiscoveredPlugin
	var warnings []string
	for _, pluginID := range slices.Sorted(maps.Keys(links)) {
		item, notes, problems := s.readLink(ctx, pluginID, links[pluginID])
		warnings = append(warnings, notes...)
		if item != nil {
			found = append(found, *item)
			continue
		}
		if len(problems) > 0 {
			warnings = append(warnings, fmt.Sprintf("development folder %s: %s", links[pluginID], problems[0].Message))
		}
	}
	return found, warnings
}

// readLink reads one linked folder and keeps what is wrong with it for the
// author. The plugin is nil when it cannot be used.
func (s *Service) readLink(ctx context.Context, pluginID, path string) (*pluginsinfra.DiscoveredPlugin, []string, []domain.BuildProblem) {
	item, warnings, problems := panelbundle.CheckFolder(ctx, path)
	usable := item.Manifest.ID == pluginID
	if item.Manifest.ID != "" && !usable {
		problems = append(problems, domain.BuildProblem{
			File:    "plugin.json",
			Message: fmt.Sprintf("the id changed from %s to %s; remove the plugin and link the folder again", pluginID, item.Manifest.ID),
		})
	}
	if ctx.Err() != nil {
		return nil, nil, nil
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if link := s.development[pluginID]; link != nil {
			now := s.now()
			link.problems, link.reloadedAt = problems, &now
		}
		return nil
	})
	if !usable {
		return nil, warnings, problems
	}
	return &item, warnings, problems
}

// reloadLinked reads a linked folder again. With mistakes in plugin.json the
// last good version keeps working.
func (s *Service) reloadLinked(ctx context.Context, pluginID string) {
	_ = lockscope.WithMutexLock(&s.reloadMu, func() error {
		var path string
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if link := s.development[pluginID]; link != nil {
				path = link.path
			}
			return nil
		})
		if path == "" {
			return nil
		}
		if item, _, _ := s.readLink(ctx, pluginID, path); item != nil {
			s.adopt(ctx, *item)
		}
		return nil
	})
	s.emit("plugin.updated", pluginID, "reloaded")
}

// watchLinked starts to watch the folders that were linked before a restart.
func (s *Service) watchLinked() {
	links := map[string]string{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, link := range s.development {
			if link.stop == nil {
				links[pluginID] = link.path
			}
		}
		return nil
	})
	for pluginID, path := range links {
		s.watch(pluginID, path)
	}
}

func (s *Service) watch(pluginID, path string) {
	ctx, stop := context.WithCancel(s.ctx)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if link := s.development[pluginID]; link != nil {
			link.stop = stop
		}
		return nil
	})
	s.background(func(context.Context) {
		defer stop()
		s.follow(ctx, pluginID, path)
	})
}

// follow reloads the plugin after the files changed and then stayed the same
// for one interval, so saving many files reloads once. It also reloads at the
// start, because a file can change between the last reading and the first look.
func (s *Service) follow(ctx context.Context, pluginID, path string) {
	ticker := time.NewTicker(s.devInterval)
	defer ticker.Stop()
	var loaded, previous uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		current, err := pluginsinfra.FolderStamp(ctx, path)
		if err != nil && errors.Is(err, context.Canceled) {
			return
		}
		if current == previous && current != loaded {
			loaded = current
			s.reloadLinked(ctx, pluginID)
		}
		previous = current
	}
}

// unlink stops watching a folder. The folder itself is not touched.
func (s *Service) unlink(pluginID string) {
	var link *developmentLink
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		link = s.development[pluginID]
		delete(s.development, pluginID)
		return nil
	})
	if link != nil && link.stop != nil {
		link.stop()
	}
}

func (s *Service) developmentLocked(pluginID string) *domain.DevelopmentStatus {
	link := s.development[pluginID]
	if link == nil {
		return nil
	}
	return &domain.DevelopmentStatus{Path: link.path, Problems: slices.Clone(link.problems), ReloadedAt: link.reloadedAt}
}

// Logs returns the last output of the plugin's process and the mistakes in its
// files. It also knows a linked folder that cannot be loaded now.
func (s *Service) Logs(pluginID string) (domain.PluginLogs, error) {
	<-s.discovered
	out := domain.PluginLogs{PluginID: pluginID, Output: []string{}}
	err := lockscope.WithMutexLock(&s.mu, func() error {
		out.Development = s.developmentLocked(pluginID)
		if s.plugins[pluginID] == nil && out.Development == nil {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		return nil
	})
	if err != nil {
		return domain.PluginLogs{}, err
	}
	if snap, err := s.Get(pluginID); err == nil {
		out.State, out.Approval, out.LastError = snap.State, snap.Approval.Kind, snap.LastError
		out.Output = append(out.Output, snap.StderrTail...)
	}
	return out, nil
}
