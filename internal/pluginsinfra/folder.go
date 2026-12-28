package pluginsinfra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const (
	manifestName     = "plugin.json"
	modulesFolder    = "node_modules"
	maxManifestBytes = 256 << 10
	maxFolderDepth   = 32
)

// ErrNoManifest reports a folder without a plugin.json.
var ErrNoManifest = errors.New(manifestName + " must be a regular file")

// folderLimits bound the work of reading a folder that a plugin controls.
type folderLimits struct {
	entries int
	bytes   int64
	// skipModules leaves out node_modules, for the folder of an author. Only a
	// development folder may do that: a change there asks for no approval anyway.
	skipModules bool
}

var defaultFolderLimits = folderLimits{entries: 20_000, bytes: 256 << 20}

// folderContent is one reading of a plugin folder. The manifest comes from the
// same bytes that were hashed, so a person never approves a hash of files that
// say something else.
type folderContent struct {
	hash     string
	manifest []byte
	lines    []folderLine
}

type folderReader struct {
	root   *os.Root
	limits folderLimits
	lines  []folderLine
	left   int64
	out    folderContent
}

type folderLine struct {
	kind byte
	path string
	sum  []byte
}

// readFolder hashes the paths and contents under dir. It leaves out only the
// `.git` at the top and the `.DS_Store` files that Finder writes, and refuses links that leave the folder or enter `.git`.
func readFolder(ctx context.Context, dir string, limits folderLimits) (folderContent, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return folderContent{}, fmt.Errorf("open plugin folder: %w", err)
	}
	defer root.Close()
	reader := &folderReader{root: root, limits: limits, left: limits.bytes}
	if err := reader.readDir(ctx, ".", 0); err != nil {
		return folderContent{}, err
	}
	if reader.out.manifest == nil {
		return folderContent{}, ErrNoManifest
	}
	reader.out.hash = hashLines(reader.lines)
	reader.out.lines = reader.lines
	return reader.out, nil
}

func hashLines(lines []folderLine) string {
	slices.SortFunc(lines, func(a, b folderLine) int { return strings.Compare(a.path, b.path) })
	digest := sha256.New()
	digest.Write([]byte("conduit plugin folder 1\n"))
	for _, line := range lines {
		digest.Write([]byte{line.kind})
		writeSized(digest, []byte(line.path))
		writeSized(digest, line.sum)
	}
	return "sha256:" + hex.EncodeToString(digest.Sum(nil))
}

func writeSized(digest hash.Hash, value []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	digest.Write(size[:])
	digest.Write(value)
}

func (r *folderReader) readDir(ctx context.Context, dir string, depth int) error {
	if depth > maxFolderDepth {
		return fmt.Errorf("plugin folder is more than %d folders deep", maxFolderDepth)
	}
	handle, err := r.root.Open(filepath.FromSlash(dir))
	if err != nil {
		return err
	}
	defer handle.Close()
	for {
		entries, readErr := handle.ReadDir(256)
		for _, entry := range entries {
			if dir == "." && entry.Name() == ".git" || entry.Name() == ".DS_Store" && entry.Type().IsRegular() ||
				r.limits.skipModules && entry.Name() == modulesFolder {
				continue
			}
			if err := r.readEntry(ctx, path.Join(dir, entry.Name()), depth); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("read plugin folder: %w", readErr)
		}
	}
}

func (r *folderReader) readEntry(ctx context.Context, name string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(r.lines) >= r.limits.entries {
		return fmt.Errorf("plugin folder has more than %d files", r.limits.entries)
	}
	info, err := r.root.Lstat(filepath.FromSlash(name))
	if err != nil {
		return fmt.Errorf("read plugin folder: %w", err)
	}
	switch info.Mode().Type() {
	case fs.ModeDir:
		r.lines = append(r.lines, folderLine{kind: 'd', path: name})
		return r.readDir(ctx, name, depth+1)
	case fs.ModeSymlink:
		return r.readLink(name)
	case 0:
		return r.readFile(name)
	}
	return fmt.Errorf("plugin folder has %q, which is not a file, a folder or a link", name)
}

func (r *folderReader) readLink(name string) error {
	target, err := r.root.Readlink(filepath.FromSlash(name))
	if err != nil {
		return fmt.Errorf("read plugin folder: %w", err)
	}
	slashed := filepath.ToSlash(target)
	joined := path.Join(path.Dir(name), slashed)
	first, _, _ := strings.Cut(joined, "/")
	if filepath.IsAbs(target) || path.IsAbs(slashed) || filepath.VolumeName(target) != "" || first == ".." || rules.IsGitFolderName(first) {
		return fmt.Errorf("link %q leaves the plugin folder", name)
	}
	if _, err := r.root.Stat(filepath.FromSlash(name)); err != nil {
		return fmt.Errorf("link %q has no target in the plugin folder: %w", name, err)
	}
	r.lines = append(r.lines, folderLine{kind: 'l', path: name, sum: []byte(slashed)})
	return nil
}

func (r *folderReader) readFile(name string) error {
	file, err := r.root.Open(filepath.FromSlash(name))
	if err != nil {
		return fmt.Errorf("read plugin folder: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("read plugin folder: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q changed while it was read", name)
	}
	isManifest := name == manifestName
	if isManifest && info.Size() > maxManifestBytes {
		return fmt.Errorf("%s is over %d bytes", manifestName, maxManifestBytes)
	}
	digest := sha256.New()
	var manifest bytes.Buffer
	var target io.Writer = digest
	if isManifest {
		target = io.MultiWriter(digest, &manifest)
	}
	read, err := io.Copy(target, io.LimitReader(file, r.left+1))
	if err != nil {
		return fmt.Errorf("read plugin folder: %w", err)
	}
	if read > r.left {
		return fmt.Errorf("plugin folder is over %d bytes", r.limits.bytes)
	}
	r.left -= read
	if isManifest {
		r.out.manifest = append([]byte{}, manifest.Bytes()...)
	}
	r.lines = append(r.lines, folderLine{kind: 'f', path: name, sum: digest.Sum(nil)})
	return nil
}
