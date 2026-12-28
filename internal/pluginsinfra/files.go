package pluginsinfra

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ErrFileTooLarge reports a plugin file over the limit of its reader.
var ErrFileTooLarge = errors.New("plugin file is too large")

// ReadPluginFile reads a regular file that cannot be outside dir, also not
// through a link.
func ReadPluginFile(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open plugin folder: %w", err)
	}
	defer root.Close()
	// Opening a pipe would wait, so the kind of file is checked first.
	if !hasFile(root, name) {
		return nil, fmt.Errorf("%q is not a file in the plugin folder", name)
	}
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, fmt.Errorf("read plugin file: %w", err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read plugin file: %w", err)
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("%w: %q is over %d bytes", ErrFileTooLarge, name, limit)
	}
	return content, nil
}
