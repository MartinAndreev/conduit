package lspinfra

import (
	"io/fs"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/lsp"
)

const (
	maxWatchedFiles   = 20000
	diskCheckInterval = 2 * time.Second

	// The kinds of FileChangeType in the LSP specification.
	fileCreated = 1
	fileChanged = 2
	fileDeleted = 3
)

type fileStamp struct {
	modTime int64
	size    int64
}

type fileEvent struct {
	URI  string `json:"uri"`
	Type int    `json:"type"`
}

// FollowDisk tells the server which files have changed on disk since the last
// call, for example by an agent. Servers don't look for that themselves, and
// then answer with places in the old text. Of the documents that are open, only
// uri keeps its text when its file changes. It looks at most every 2 seconds.
func (c *Client) FollowDisk(uri string) {
	_ = lockscope.WithMutexLock(&c.diskMu, func() error {
		if time.Since(c.diskChecked) >= diskCheckInterval {
			for _, change := range c.sendDiskChanges() {
				if change.URI != uri {
					c.closeDocument(change.URI)
				}
			}
		}
		return nil
	})
}

// ReadFromDisk makes the server forget the text of all documents but uri, so
// that its edits fit the files as they are on disk now.
func (c *Client) ReadFromDisk(uri string) {
	var others []string
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		for opened := range c.openedDocs {
			if opened != uri {
				others = append(others, opened)
			}
		}
		return nil
	})
	_ = lockscope.WithMutexLock(&c.diskMu, func() error {
		c.sendDiskChanges()
		return nil
	})
	for _, other := range others {
		c.closeDocument(other)
	}
}

// sendDiskChanges needs diskMu.
func (c *Client) sendDiskChanges() []fileEvent {
	now := listFiles(c.worktreeRoot, c.profile)
	changes := diskChanges(c.disk, now, c.uriOf)
	c.disk, c.diskChecked = now, time.Now()
	if len(changes) > 0 {
		_ = c.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": changes})
	}
	return changes
}

func (c *Client) closeDocument(uri string) {
	opened := false
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		_, opened = c.openedDocs[uri]
		delete(c.openedDocs, uri)
		return nil
	})
	if opened {
		_ = c.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uri}})
	}
}

func (c *Client) uriOf(rel string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(c.worktreeRoot, rel))}).String()
}

func diskChanges(before, now map[string]fileStamp, uriOf func(rel string) string) []fileEvent {
	var changes []fileEvent
	for _, rel := range slices.Sorted(maps.Keys(now)) {
		if old, known := before[rel]; !known {
			changes = append(changes, fileEvent{uriOf(rel), fileCreated})
		} else if old != now[rel] {
			changes = append(changes, fileEvent{uriOf(rel), fileChanged})
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(before)) {
		if _, still := now[rel]; !still {
			changes = append(changes, fileEvent{uriOf(rel), fileDeleted})
		}
	}
	return changes
}

// listFiles finds the files that matter to the server: those of its languages
// and the ones that describe the project, like go.mod.
func listFiles(root string, profile lsp.Profile) map[string]fileStamp {
	files := make(map[string]fileStamp)
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == ".git" || name == "node_modules" || name == ".worktrees" {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains(profile.Extensions, filepath.Ext(name)) && !slices.Contains(profile.Filenames, name) && !slices.Contains(profile.RootMarkers, name) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files[rel] = fileStamp{info.ModTime().UnixNano(), info.Size()}
		if len(files) >= maxWatchedFiles {
			return filepath.SkipAll
		}
		return nil
	})
	return files
}
