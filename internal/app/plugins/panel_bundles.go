package plugins

import (
	"slices"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

// panelBundleCache keeps the last built panels. The content hash is part of
// the key, so a changed plugin never gets old code.
type panelBundleCache struct {
	mu      sync.Mutex
	entries []cachedBundle
}

type cachedBundle struct {
	contentHash string
	entry       string
	bundle      panelbundle.Bundle
}

func (c *panelBundleCache) get(files *pluginsinfra.PluginFiles, entry string) panelbundle.Bundle {
	find := func(cached cachedBundle) bool {
		return cached.contentHash == files.ContentHash() && cached.entry == entry
	}
	var bundle panelbundle.Bundle
	var found bool
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if i := slices.IndexFunc(c.entries, find); i >= 0 {
			bundle, found = c.entries[i].bundle, true
		}
		return nil
	})
	if found {
		return bundle
	}
	bundle = panelbundle.Build(files, entry)
	if bundle.Stale {
		return bundle
	}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if slices.ContainsFunc(c.entries, find) {
			return nil
		}
		if len(c.entries) >= maxCachedBundles {
			c.entries = slices.Delete(c.entries, 0, 1)
		}
		c.entries = append(c.entries, cachedBundle{contentHash: files.ContentHash(), entry: entry, bundle: bundle})
		return nil
	})
	return bundle
}
