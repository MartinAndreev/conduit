package updatesinfra

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

type unpackLimits struct {
	files int
	bytes int64
}

var defaultUnpackLimits = unpackLimits{files: 5000, bytes: 1 << 30}

// maxLinkBytes is more than any path in a bundle.
const maxLinkBytes = 1024

// unpacker writes the entries of a package. All writing goes through an os.Root,
// which refuses to leave the folder, also through links.
type unpacker struct {
	root         *os.Root
	limits       unpackLimits
	linksAllowed bool
	links        map[string]string
	files        int
	bytes        int64
}

// Unpack writes a .zip or a .tar.gz to dir, which it creates.
func Unpack(archive, dir string, isZip, linksAllowed bool) error {
	return unpack(archive, dir, isZip, linksAllowed, defaultUnpackLimits)
}

func unpack(archive, dir string, isZip, linksAllowed bool, limits unpackLimits) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	u := &unpacker{root: root, limits: limits, linksAllowed: linksAllowed, links: map[string]string{}}
	if isZip {
		err = u.zip(archive)
	} else {
		err = u.tarGz(archive)
	}
	if err != nil {
		return err
	}
	return u.writeLinks()
}

func badPackage(format string, args ...any) error {
	return &updates.Error{Problem: updates.ProblemBadPackage, Detail: fmt.Sprintf(format, args...)}
}

func (u *unpacker) zip(archive string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return badPackage("the package is not a zip file: %v", err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		open := func() (io.ReadCloser, error) { return entry.Open() }
		if err := u.entry(entry.Name, entry.Mode(), "", open); err != nil {
			return err
		}
	}
	return nil
}

func (u *unpacker) tarGz(archive string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return badPackage("the package is not a tar.gz file: %v", err)
	}
	reader := tar.NewReader(unzipped)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return badPackage("the package is damaged: %v", err)
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		mode := header.FileInfo().Mode()
		if header.Typeflag == tar.TypeLink {
			mode |= fs.ModeIrregular
		}
		open := func() (io.ReadCloser, error) { return io.NopCloser(reader), nil }
		if err := u.entry(header.Name, mode, header.Linkname, open); err != nil {
			return err
		}
	}
}

func (u *unpacker) entry(name string, mode fs.FileMode, link string, open func() (io.ReadCloser, error)) error {
	if u.files++; u.files > u.limits.files {
		return badPackage("the package has more than %d files", u.limits.files)
	}
	facts := rules.EntryFacts{Name: name, Type: rules.EntryOther, LinkTarget: link, LinksAllowed: u.linksAllowed}
	switch {
	case mode.IsRegular():
		facts.Type = rules.EntryFile
	case mode.IsDir():
		facts.Type = rules.EntryFolder
	case mode.Type() == fs.ModeSymlink:
		facts.Type = rules.EntryLink
		if link == "" {
			// A zip keeps the target of a link as the content.
			target, err := readSmall(open, maxLinkBytes)
			if err != nil {
				return badPackage("the link %q can't be read: %v", name, err)
			}
			facts.LinkTarget = target
		}
	}
	decision := rules.DecideArchiveEntry(facts)
	switch decision.Kind {
	case rules.EntrySkip:
		return nil
	case rules.EntryRefused:
		return badPackage("%q in the package: %s", name, decision.Reason)
	}
	switch facts.Type {
	case rules.EntryFolder:
		return u.asPackageError(u.root.MkdirAll(filepath.FromSlash(decision.Path), 0o755))
	case rules.EntryLink:
		u.links[decision.Path] = facts.LinkTarget
		return nil
	}
	return u.writeFile(decision.Path, mode, open)
}

func readSmall(open func() (io.ReadCloser, error), limit int64) (string, error) {
	content, err := open()
	if err != nil {
		return "", err
	}
	defer content.Close()
	raw, err := io.ReadAll(io.LimitReader(content, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = errors.New("too long")
	}
	return string(raw), err
}

func (u *unpacker) writeFile(name string, mode fs.FileMode, open func() (io.ReadCloser, error)) (err error) {
	native := filepath.FromSlash(name)
	if err := u.root.MkdirAll(filepath.Dir(native), 0o755); err != nil {
		return u.asPackageError(err)
	}
	content, err := open()
	if err != nil {
		return badPackage("%q can't be read: %v", name, err)
	}
	defer content.Close()
	perm := fs.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	// A name that comes twice is refused, also when it differs only in case.
	file, err := u.root.OpenFile(native, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return u.asPackageError(err)
	}
	defer func() { err = errors.Join(err, file.Sync(), file.Close()) }()
	source := &readErrors{Reader: content}
	written, err := io.Copy(file, io.LimitReader(source, u.limits.bytes-u.bytes+1))
	if source.err != nil {
		return badPackage("%q is damaged: %v", name, source.err)
	}
	if err != nil {
		return err
	}
	if u.bytes += written; u.bytes > u.limits.bytes {
		return badPackage("the package unpacks to more than %d bytes", u.limits.bytes)
	}
	return nil
}

// readErrors tells a damaged package from a full disk.
type readErrors struct {
	io.Reader
	err error
}

func (r *readErrors) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// asPackageError blames the package for names that can't be on the disk, but not
// for a full or read-only disk.
func (u *unpacker) asPackageError(err error) error {
	if err == nil || errors.Is(err, fs.ErrPermission) || isDiskFull(err) {
		return err
	}
	return badPackage("a file of the package can't be written: %v", err)
}

// writeLinks comes after all files, so no file was written through a link.
func (u *unpacker) writeLinks() error {
	for name, target := range u.links {
		if err := u.root.MkdirAll(filepath.FromSlash(path.Dir(name)), 0o755); err != nil {
			return u.asPackageError(err)
		}
		if err := u.root.Symlink(target, filepath.FromSlash(name)); err != nil {
			return u.asPackageError(err)
		}
	}
	for name := range u.links {
		if _, err := u.root.Stat(filepath.FromSlash(name)); err != nil {
			return badPackage("the link %q leads to nothing in the package", name)
		}
	}
	return nil
}

// packageRoot returns the app or the folder that a package has, below dir. The
// package for Windows has its files without a folder.
func packageRoot(dir string, kind updates.InstallKind) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	single := len(entries) == 1 && entries[0].IsDir()
	switch {
	case kind == updates.InstallMacApp && (!single || !strings.HasSuffix(entries[0].Name(), ".app")):
		return "", badPackage("the package is not one app")
	case single:
		return entries[0].Name(), nil
	}
	return ".", nil
}
