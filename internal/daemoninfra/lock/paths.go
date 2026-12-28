// Package lock implements single-writer data-directory locking, stale Unix
// socket cleanup, and atomic runtime descriptor publication for the Conduit daemon.
package lock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrHomeUnavailable = errors.New("an absolute user home directory is required")

// Paths names the daemon runtime files inside one Conduit data directory.
type Paths struct {
	DataDir        string
	LockFile       string
	SocketFile     string
	DescriptorFile string
}

// ResolvePaths computes the runtime file paths under <home>/.conduit without
// creating directories or files. A failed home resolver never falls back to cwd.
func ResolvePaths(ctx context.Context, home func() (string, error)) (Paths, error) {
	if err := ctx.Err(); err != nil {
		return Paths{}, err
	}
	if home == nil {
		home = os.UserHomeDir
	}
	dir, err := home()
	if err = errors.Join(err, ctx.Err()); err != nil {
		return Paths{}, fmt.Errorf("resolve daemon home: %w", err)
	}
	if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
		return Paths{}, ErrHomeUnavailable
	}
	return PathsFromDataDir(filepath.Join(dir, ".conduit"))
}

// PathsFromDataDir constructs daemon runtime paths for an explicit absolute data directory.
func PathsFromDataDir(dataDir string) (Paths, error) {
	if !filepath.IsAbs(dataDir) || strings.ContainsRune(dataDir, 0) {
		return Paths{}, ErrHomeUnavailable
	}
	clean := filepath.Clean(dataDir)
	return Paths{
		DataDir:        clean,
		LockFile:       filepath.Join(clean, "daemon.lock"),
		SocketFile:     filepath.Join(clean, "daemon.sock"),
		DescriptorFile: filepath.Join(clean, "daemon.json"),
	}, nil
}
