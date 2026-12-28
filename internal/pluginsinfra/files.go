package pluginsinfra

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	// ErrPluginFileMissing reports a name that is not a file of the plugin.
	ErrPluginFileMissing = errors.New("not a file in the plugin folder")
	// ErrPluginFileChanged reports a file that differs from the hashed content.
	ErrPluginFileChanged = errors.New("plugin file changed since the plugin was checked")
	// ErrPluginFileTooLarge reports a file over the limit of the reader.
	ErrPluginFileTooLarge = errors.New("plugin file is too large")
)

const maxLinkHops = 40

// PluginFiles gives out the files behind one content hash. It reads them from
// disk each time and refuses a file that is no longer the one that was hashed.
type PluginFiles struct {
	dir   string
	hash  string
	files map[string][]byte
	links map[string]string
}

func newPluginFiles(dir string, content folderContent) *PluginFiles {
	out := &PluginFiles{dir: dir, hash: content.hash, files: map[string][]byte{}, links: map[string]string{}}
	for _, line := range content.lines {
		switch line.kind {
		case 'f':
			out.files[line.path] = line.sum
		case 'l':
			out.links[line.path] = string(line.sum)
		}
	}
	return out
}

func (f *PluginFiles) ContentHash() string { return f.hash }

// Resolve follows the links in name, which uses forward slashes, and returns
// the name of the real file. Names differ by case on every system.
func (f *PluginFiles) Resolve(name string) (string, bool) {
	for range maxLinkHops {
		if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") {
			return "", false
		}
		followed, isLink := f.followFirstLink(name)
		if !isLink {
			_, found := f.files[name]
			return name, found
		}
		name = followed
	}
	return "", false
}

func (f *PluginFiles) followFirstLink(name string) (string, bool) {
	for end := 0; end < len(name); end++ {
		next := strings.IndexByte(name[end:], '/')
		if next < 0 {
			end = len(name)
		} else {
			end += next
		}
		if target, ok := f.links[name[:end]]; ok {
			return path.Join(path.Dir(name[:end]), target, name[end:]), true
		}
	}
	return name, false
}

// Read returns the content of a file, or of the file that a link leads to.
func (f *PluginFiles) Read(name string, limit int64) ([]byte, error) {
	real, ok := f.Resolve(name)
	if !ok {
		return nil, fmt.Errorf("%q: %w", name, ErrPluginFileMissing)
	}
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		return nil, fmt.Errorf("open plugin folder: %w", err)
	}
	defer root.Close()
	raw, err := readRegularFile(root, real, limit)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, errNotRegular):
		return nil, fmt.Errorf("%q: %w", name, ErrPluginFileChanged)
	case err != nil:
		return nil, fmt.Errorf("%q: %w", name, err)
	}
	if sum := sha256.Sum256(raw); !bytes.Equal(sum[:], f.files[real]) {
		return nil, fmt.Errorf("%q: %w", name, ErrPluginFileChanged)
	}
	return raw, nil
}

var errNotRegular = errors.New("not a regular file")

// readRegularFile looks before it opens, because opening a pipe would wait.
func readRegularFile(root *os.Root, name string, limit int64) ([]byte, error) {
	name = filepath.FromSlash(name)
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err = file.Stat(); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	if info.Size() > limit {
		return nil, ErrPluginFileTooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, ErrPluginFileTooLarge
	}
	return raw, nil
}

// ReadPluginFile reads a regular file that cannot be outside dir, also not
// through a link. PluginFiles.Read also checks that the file did not change.
func ReadPluginFile(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open plugin folder: %w", err)
	}
	defer root.Close()
	raw, err := readRegularFile(root, name, limit)
	if err != nil {
		return nil, fmt.Errorf("read plugin file %q: %w", name, err)
	}
	return raw, nil
}
