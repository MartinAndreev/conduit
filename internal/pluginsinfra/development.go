package pluginsinfra

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// CheckPanels is the one place where the installer, the development mode and
// `conduit plugin check` ask whether the panels of a plugin can be built. The
// bundler is not here yet: call it in this function and return its errors with
// file and line. It must not run the code of the plugin.
func CheckPanels(_ context.Context, _ string, _ plugins.Manifest) []plugins.BuildProblem {
	return nil
}

// CheckFolder reads a plugin folder like the daemon does, without running
// anything, and lists its mistakes. The plugin is valid only without mistakes.
func CheckFolder(ctx context.Context, dir string) (DiscoveredPlugin, []string, []plugins.BuildProblem) {
	item, warnings, err := LoadPluginDir(ctx, dir, plugins.SourceDev)
	if err != nil {
		return DiscoveredPlugin{}, warnings, []plugins.BuildProblem{describeLoadError(dir, err)}
	}
	return item, warnings, CheckPanels(ctx, dir, item.Manifest)
}

// describeLoadError finds the line in plugin.json when the JSON is wrong.
func describeLoadError(dir string, err error) plugins.BuildProblem {
	problem := plugins.BuildProblem{File: manifestName, Message: LoadErrorText(err)}
	var offset int64
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		offset = syntax.Offset
	case errors.As(err, &kind):
		offset = kind.Offset
	default:
		return problem
	}
	raw, readErr := os.ReadFile(filepath.Join(dir, manifestName))
	if readErr != nil || offset <= 0 || offset > int64(len(raw)) {
		return problem
	}
	before := string(raw[:offset-1])
	problem.Line = strings.Count(before, "\n") + 1
	problem.Column = len([]rune(before[strings.LastIndex(before, "\n")+1:])) + 1
	return problem
}

// LoadErrorText is the message of a LoadPluginDir error without the path,
// which means nothing to the user while the plugin is in a temporary folder.
func LoadErrorText(err error) string {
	if inner := errors.Unwrap(err); inner != nil && strings.HasPrefix(err.Error(), "plugin ") {
		return inner.Error()
	}
	return err.Error()
}

// FolderStamp changes when a file in dir is saved. It reads only names, sizes
// and times, and leaves out .git and node_modules.
func FolderStamp(ctx context.Context, dir string) (uint64, error) {
	stamp := fnv.New64a()
	entries := 0
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if name == dir {
				return err
			}
			// The file went away during the walk, as editors do when they save.
			return nil
		}
		if entry.Name() == ".git" || entry.Name() == modulesFolder {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Name() == ".DS_Store" {
			return nil
		}
		if entries++; entries > defaultFolderLimits.entries {
			return fmt.Errorf("the folder has more than %d files", defaultFolderLimits.entries)
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		_, _ = stamp.Write([]byte(name))
		facts := []uint64{0, uint64(info.Mode())}
		if !info.IsDir() {
			facts = append(facts, uint64(info.Size()), uint64(info.ModTime().UnixNano()))
		}
		for _, fact := range facts {
			_ = binary.Write(stamp, binary.LittleEndian, fact)
		}
		return nil
	})
	return stamp.Sum64(), err
}
