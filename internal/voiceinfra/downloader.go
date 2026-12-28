package voiceinfra

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/voice"
)

// ProgressFunc receives live download/extraction progress updates.
type ProgressFunc func(status string, downloaded, total int64, percent int)

// Downloader manages on-demand installation and status checks for sherpa-onnx
// runtime binaries and STT/TTS model directories under dataDir (~/.conduit/voice
// or a user-configured external drive directory).
type Downloader struct {
	mu         sync.Mutex
	DataDir    string
	HTTPClient *http.Client
}

// NewDownloader constructs a Downloader rooted at dataDir.
func NewDownloader(dataDir string) *Downloader {
	return &Downloader{
		DataDir:    dataDir,
		HTTPClient: &http.Client{},
	}
}

// SetDataDir updates the target storage directory safely.
func (d *Downloader) SetDataDir(dir string) {
	if clean := strings.TrimSpace(dir); clean != "" {
		_ = lockscope.WithMutexLock(&d.mu, func() error {
			d.DataDir = clean
			return nil
		})
	}
}

func (d *Downloader) activeDataDir() string {
	var dir string
	_ = lockscope.WithMutexLock(&d.mu, func() error {
		dir = d.DataDir
		return nil
	})
	return dir
}

// ExpandPath resolves leading "~" against the user's home directory and cleans the path.
func ExpandPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	return filepath.Clean(p)
}

// CheckStorage resolves the effective voice models directory and checks whether
// it (and any macOS /Volumes/<name> mount point) is currently available.
func CheckStorage(defaultDir, configuredDir string) voice.StorageInfo {
	def := ExpandPath(defaultDir)
	active := def
	custom := false
	if expanded := ExpandPath(configuredDir); expanded != "" && expanded != def {
		active = expanded
		custom = true
	}

	info := voice.StorageInfo{
		DefaultDir: def,
		ActiveDir:  active,
		Custom:     custom,
		Available:  true,
	}

	// Guard against creating fake local folders under /Volumes/<Name> when an
	// external drive is unplugged on macOS.
	if runtime.GOOS == "darwin" && strings.HasPrefix(active, "/Volumes/") {
		rest := strings.TrimPrefix(active, "/Volumes/")
		volName := strings.SplitN(rest, "/", 2)[0]
		volRoot := filepath.Join("/Volumes", volName)
		if volName == "" {
			info.Available = false
			info.Warning = "Invalid /Volumes path: select a mounted external volume."
			return info
		}
		if st, err := os.Stat(volRoot); err != nil || !st.IsDir() {
			info.Available = false
			info.Warning = fmt.Sprintf("External volume %q is not currently mounted. Reconnect the drive or switch storage directory.", volName)
			return info
		}
	}

	if st, err := os.Stat(active); err == nil {
		if !st.IsDir() {
			info.Available = false
			info.Warning = fmt.Sprintf("%s exists and is not a directory.", active)
		}
		return info
	} else if !os.IsNotExist(err) {
		info.Available = false
		info.Warning = fmt.Sprintf("Storage directory unavailable: %v", err)
		return info
	}

	// Directory does not exist yet: verify the nearest existing ancestor is accessible.
	ancestor := filepath.Dir(active)
	for ancestor != "" && ancestor != filepath.Dir(ancestor) {
		if st, err := os.Stat(ancestor); err == nil {
			if !st.IsDir() {
				info.Available = false
				info.Warning = fmt.Sprintf("Parent path %s is not a directory.", ancestor)
			}
			return info
		}
		ancestor = filepath.Dir(ancestor)
	}
	return info
}

// RuntimeInstalled reports whether sherpa-onnx-offline or sherpa-onnx-offline-tts
// is installed under dataDir/runtime.
func RuntimeInstalled(dataDir string) bool {
	root := filepath.Join(dataDir, "runtime")
	exe := "sherpa-onnx-offline"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	var found bool
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || found {
			return nil
		}
		if d.Name() == exe || d.Name() == strings.Replace(exe, "offline", "offline-tts", 1) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// InstallDir returns the canonical install path for a catalog model or runtime.
func (d *Downloader) InstallDir(spec voice.ModelSpec) string {
	dir := d.activeDataDir()
	if spec.Kind == voice.ModelKindRuntime {
		return filepath.Join(dir, "runtime")
	}
	return filepath.Join(dir, "models", spec.ID)
}

// IsInstalled checks whether a catalog entry's expected files exist on disk.
func (d *Downloader) IsInstalled(spec voice.ModelSpec) bool {
	dir := d.InstallDir(spec)
	if spec.Kind == voice.ModelKindRuntime {
		return RuntimeInstalled(d.activeDataDir())
	}
	var hasONNX, hasTokens bool
	_ = filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		lower := strings.ToLower(entry.Name())
		if strings.HasSuffix(lower, ".onnx") {
			hasONNX = true
		}
		if strings.HasSuffix(lower, "tokens.txt") {
			hasTokens = true
		}
		if hasONNX && hasTokens {
			return filepath.SkipAll
		}
		return nil
	})
	return hasONNX && hasTokens
}

// AnnotateCatalog populates Installed and InstallPath on every catalog entry.
func (d *Downloader) AnnotateCatalog(specs []voice.ModelSpec) []voice.ModelSpec {
	out := make([]voice.ModelSpec, len(specs))
	for i, spec := range specs {
		spec.Installed = d.IsInstalled(spec)
		if spec.Installed {
			spec.InstallPath = d.InstallDir(spec)
		}
		out[i] = spec
	}
	return out
}

// Download fetches and safely extracts spec into its target directory atomically.
func (d *Downloader) Download(ctx context.Context, spec voice.ModelSpec, onProgress ProgressFunc) error {
	if strings.TrimSpace(spec.DownloadURL) == "" {
		return fmt.Errorf("%w: empty download URL for %s", voice.ErrUnknownModel, spec.ID)
	}
	client := d.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.DownloadURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s failed with HTTP %d", spec.ID, resp.StatusCode)
	}

	dataDir := d.activeDataDir()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	tmpArchive, err := os.CreateTemp(dataDir, "voice-dl-*."+spec.ArchiveType)
	if err != nil {
		return err
	}
	tmpPath := tmpArchive.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 64*1024)
	lastPct := -1
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := tmpArchive.Write(buf[:n]); werr != nil {
				_ = tmpArchive.Close()
				return werr
			}
			downloaded += int64(n)
			pct := 0
			if total > 0 {
				pct = int(downloaded * 100 / total)
				if pct > 99 {
					pct = 99
				}
			}
			if onProgress != nil && pct != lastPct {
				lastPct = pct
				onProgress("downloading", downloaded, total, pct)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = tmpArchive.Close()
			return rerr
		}
	}
	if err := tmpArchive.Close(); err != nil {
		return err
	}

	if onProgress != nil {
		onProgress("extracting", downloaded, total, 99)
	}

	targetDir := d.InstallDir(spec)
	stageDir, err := os.MkdirTemp(dataDir, "voice-stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	if err := extractArchive(tmpPath, spec.ArchiveType, stageDir); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(targetDir)
	if err := os.Rename(stageDir, targetDir); err != nil {
		return fmt.Errorf("commit extracted model %s: %w", spec.ID, err)
	}
	if onProgress != nil {
		onProgress("completed", downloaded, total, 100)
	}
	return nil
}

// Delete removes one installed runtime or model directory inside activeDataDir.
func (d *Downloader) Delete(spec voice.ModelSpec) error {
	root := filepath.Clean(d.activeDataDir())
	target := filepath.Clean(d.InstallDir(spec))
	if !strings.HasPrefix(target, root+string(filepath.Separator)) {
		return fmt.Errorf("refusing to delete path outside voice storage root: %s", target)
	}
	return os.RemoveAll(target)
}

// Migrate copies installed runtime/ and models/ directories safely across
// volumes (avoiding EXDEV rename errors between internal and external disks)
// and removes the old copies only after the destination copy succeeds.
func (d *Downloader) Migrate(ctx context.Context, fromDir, toDir string) error {
	srcRoot := ExpandPath(fromDir)
	dstRoot := ExpandPath(toDir)
	if srcRoot == "" || dstRoot == "" || srcRoot == dstRoot {
		return nil
	}
	if strings.HasPrefix(dstRoot+string(filepath.Separator), srcRoot+string(filepath.Separator)) ||
		strings.HasPrefix(srcRoot+string(filepath.Separator), dstRoot+string(filepath.Separator)) {
		return fmt.Errorf("%w: source and destination directories cannot overlap", voice.ErrInvalidConfig)
	}
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		return fmt.Errorf("create target storage directory: %w", err)
	}

	for _, sub := range []string{"runtime", "models"} {
		srcSub := filepath.Join(srcRoot, sub)
		info, err := os.Stat(srcSub)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !info.IsDir() {
			continue
		}
		dstSub := filepath.Join(dstRoot, sub)
		if err := copyDirRecursive(ctx, srcSub, dstSub); err != nil {
			return fmt.Errorf("migrate %s: %w", sub, err)
		}
	}

	// Remove old copies only after every subdirectory migrated cleanly.
	for _, sub := range []string{"runtime", "models"} {
		_ = os.RemoveAll(filepath.Join(srcRoot, sub))
	}
	return nil
}

func copyDirRecursive(ctx context.Context, src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm()|0o600)
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeIn := in.Close()
		closeOut := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeIn != nil {
			return closeIn
		}
		return closeOut
	})
}

func extractArchive(archivePath, archiveType, destDir string) error {
	switch archiveType {
	case "tar.bz2", "tar.gz":
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		var r io.Reader = f
		if archiveType == "tar.bz2" {
			r = bzip2.NewReader(f)
		} else {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer func() { _ = gz.Close() }()
			r = gz
		}
		return extractTar(tar.NewReader(r), destDir)
	case "zip":
		return extractZip(archivePath, destDir)
	default:
		return fmt.Errorf("unsupported archive type %q", archiveType)
	}
}

func extractTar(tr *tar.Reader, destDir string) error {
	cleanDest := filepath.Clean(destDir) + string(filepath.Separator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destDir, filepath.Clean(hdr.Name))
		if !strings.HasPrefix(target+string(filepath.Separator), cleanDest) && target != filepath.Clean(destDir) {
			return fmt.Errorf("archive entry escapes destination: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := fs.FileMode(hdr.Mode) & 0o755
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			linkTarget := filepath.Clean(filepath.Join(filepath.Dir(target), hdr.Linkname))
			if !strings.HasPrefix(linkTarget, cleanDest) {
				continue // skip unsafe symlinks escaping extraction root
			}
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target)
		}
	}
}

func extractZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	cleanDest := filepath.Clean(destDir) + string(filepath.Separator)
	for _, f := range zr.File {
		target := filepath.Join(destDir, filepath.Clean(f.Name))
		if !strings.HasPrefix(target+string(filepath.Separator), cleanDest) {
			return fmt.Errorf("zip entry escapes destination: %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode()&0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}
