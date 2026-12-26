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

	"github.com/MartinAndreev/conduit/internal/voice"
)

// ProgressFunc receives live download/extraction progress updates.
type ProgressFunc func(status string, downloaded, total int64, percent int)

// Downloader manages on-demand installation and status checks for sherpa-onnx
// runtime binaries and STT/TTS model directories under dataDir (~/.conduit/voice).
type Downloader struct {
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
	if spec.Kind == voice.ModelKindRuntime {
		return filepath.Join(d.DataDir, "runtime")
	}
	return filepath.Join(d.DataDir, "models", spec.ID)
}

// IsInstalled checks whether a catalog entry's expected files exist on disk.
func (d *Downloader) IsInstalled(spec voice.ModelSpec) bool {
	dir := d.InstallDir(spec)
	if spec.Kind == voice.ModelKindRuntime {
		return RuntimeInstalled(d.DataDir)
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

	if err := os.MkdirAll(d.DataDir, 0o755); err != nil {
		return err
	}
	tmpArchive, err := os.CreateTemp(d.DataDir, "voice-dl-*."+spec.ArchiveType)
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
	stageDir, err := os.MkdirTemp(d.DataDir, "voice-stage-*")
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
