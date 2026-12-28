package lock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const maxDescriptorBytes = 64 * 1024

var ErrLockReleased = errors.New("daemon single-writer lock has been released")

// Handle owns an exclusive OS lock on one Conduit data directory and guards
// socket/descriptor lifecycle operations that require single-writer ownership.
type Handle struct {
	paths Paths

	mu                sync.Mutex
	file              *os.File
	released          bool
	artifactsCleaned  bool
	publishedInstance daemon.InstanceID
}

// Acquire takes an exclusive non-blocking OS lock on paths.LockFile.
// If another daemon holds the lock, Acquire returns daemon.ErrAlreadyRunning
// immediately without touching daemon.sock or daemon.json.
func Acquire(ctx context.Context, paths Paths) (*Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if paths.DataDir == "" || !filepath.IsAbs(paths.DataDir) {
		return nil, ErrHomeUnavailable
	}
	if err := ensurePrivateDataDir(paths.DataDir); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var preExistingInfo os.FileInfo
	if info, err := os.Lstat(paths.LockFile); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("daemon lock path %s is not a regular file", paths.LockFile)
		}
		preExistingInfo = info
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect daemon lock file: %w", err)
	}

	file, err := openLockFileNoFollow(paths.LockFile)
	if err != nil {
		return nil, fmt.Errorf("open daemon lock file: %w", err)
	}
	actualInfo, err := file.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("stat daemon lock file: %w", err), file.Close())
	}
	if !actualInfo.Mode().IsRegular() {
		return nil, errors.Join(fmt.Errorf("daemon lock path %s is not a regular file", paths.LockFile), file.Close())
	}
	if preExistingInfo != nil && !os.SameFile(preExistingInfo, actualInfo) {
		return nil, errors.Join(fmt.Errorf("daemon lock path %s changed during open", paths.LockFile), file.Close())
	}
	if err := acquireOSLock(file); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if err := enforcePrivateFileMode(file); err != nil {
		return nil, errors.Join(err, releaseOSLock(file), file.Close())
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, releaseOSLock(file), file.Close())
	}
	return &Handle{paths: paths, file: file}, nil
}

// TryAcquire takes the lock of a data directory without waiting. It returns false
// while a daemon has it.
func TryAcquire(ctx context.Context, dataDir string) (release func() error, taken bool, err error) {
	paths, err := PathsFromDataDir(dataDir)
	if err != nil {
		return nil, false, err
	}
	handle, err := Acquire(ctx, paths)
	if errors.Is(err, daemon.ErrAlreadyRunning) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return handle.Release, true, nil
}

// Paths returns the runtime paths guarded by this lock handle.
func (h *Handle) Paths() Paths { return h.paths }

// PrepareUnixSocket cleans up a stale socket file strictly after the OS lock
// is held and returns the socket path to bind. Returns "", nil on platforms
// without Unix domain sockets. Refuses to remove non-socket files or symlinks.
func (h *Handle) PrepareUnixSocket(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := h.ensureHeld(); err != nil {
		return "", err
	}
	if !supportsUnixSocket() {
		return "", nil
	}
	if limit := maxUnixSocketPathLen(); limit > 0 && len(h.paths.SocketFile) > limit {
		return "", fmt.Errorf("unix socket path %q exceeds OS limit of %d bytes", h.paths.SocketFile, limit)
	}
	info, err := os.Lstat(h.paths.SocketFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return h.paths.SocketFile, nil
		}
		return "", fmt.Errorf("inspect daemon socket path: %w", err)
	}
	if !isSocketMode(info.Mode()) {
		return "", fmt.Errorf("%w: %s", daemon.ErrNotSocket, h.paths.SocketFile)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Remove(h.paths.SocketFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove stale daemon socket: %w", err)
	}
	return h.paths.SocketFile, nil
}

// PublishDescriptor atomically writes daemon.json with 0600 permissions while
// the single-writer lock is held.
func (h *Handle) PublishDescriptor(ctx context.Context, info daemon.RuntimeInfo) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := h.ensureHeld(); err != nil {
		return err
	}
	if info.InstanceID == "" {
		return errors.New("runtime descriptor requires a non-empty instance_id")
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("encode daemon descriptor: %w", err)
	}
	data = append(data, '\n')

	tmpPath, err := prepareDescriptorTemp(h.paths.DataDir, data)
	if err != nil {
		return err
	}
	replaced := false
	defer func() {
		if !replaced {
			err = errors.Join(err, removeTempFile(tmpPath))
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, h.paths.DescriptorFile); err != nil {
		return fmt.Errorf("publish daemon descriptor: %w", err)
	}
	replaced = true
	if syncErr := syncDirectory(h.paths.DataDir); syncErr != nil {
		err = fmt.Errorf("sync daemon data directory: %w", syncErr)
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.publishedInstance = info.InstanceID
		h.artifactsCleaned = false
		return nil
	})
	return err
}

// CleanupArtifacts removes daemon.json (only if it still belongs to this
// instance) and daemon.sock (only if it is a socket) while the lock is held.
// Cleanup uses its own non-canceled context so a shutdown timeout cannot leave
// stale owned files behind or fabricate a false deadline error.
func (h *Handle) CleanupArtifacts(_ context.Context) error {
	var instanceID daemon.InstanceID
	var alreadyCleaned bool
	err := lockscope.WithMutexLock(&h.mu, func() error {
		if h.released || h.file == nil {
			return ErrLockReleased
		}
		if h.artifactsCleaned {
			alreadyCleaned = true
			return nil
		}
		h.artifactsCleaned = true
		instanceID = h.publishedInstance
		return nil
	})
	if err != nil || alreadyCleaned {
		return err
	}
	return h.cleanupArtifactsUnlocked(instanceID)
}

// Release removes owned runtime artifacts (if not already cleaned), unlocks
// the OS file lock, and closes the file descriptor. Repeated calls are idempotent.
func (h *Handle) Release() error {
	var file *os.File
	var alreadyReleased bool
	var needCleanup bool
	var instanceID daemon.InstanceID

	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.released {
			alreadyReleased = true
			return nil
		}
		h.released = true
		file = h.file
		h.file = nil
		if !h.artifactsCleaned {
			h.artifactsCleaned = true
			needCleanup = true
			instanceID = h.publishedInstance
		}
		return nil
	})
	if alreadyReleased {
		return nil
	}
	var artifactErr error
	if needCleanup {
		artifactErr = h.cleanupArtifactsUnlocked(instanceID)
	}
	var lockErr, closeErr error
	if file != nil {
		lockErr = releaseOSLock(file)
		closeErr = file.Close()
	}
	return errors.Join(artifactErr, lockErr, closeErr)
}

func (h *Handle) cleanupArtifactsUnlocked(instanceID daemon.InstanceID) error {
	var errs []error
	if instanceID != "" {
		existing, err := ReadDescriptor(context.Background(), h.paths.DescriptorFile)
		switch {
		case err == nil && existing.InstanceID == instanceID:
			if rmErr := os.Remove(h.paths.DescriptorFile); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("remove daemon descriptor: %w", rmErr))
			}
		case errors.Is(err, daemon.ErrDescriptorNotFound):
		case err != nil:
			errs = append(errs, fmt.Errorf("verify daemon descriptor before cleanup: %w", err))
		}
	}
	if supportsUnixSocket() {
		info, err := os.Lstat(h.paths.SocketFile)
		if err == nil && isSocketMode(info.Mode()) {
			if rmErr := os.Remove(h.paths.SocketFile); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("remove daemon socket: %w", rmErr))
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("inspect daemon socket before cleanup: %w", err))
		}
	}
	return errors.Join(errs...)
}

// ReadDescriptor reads and decodes daemon.json from path with a strict size
// bound, regular-file verification, and open-time file-identity check.
func ReadDescriptor(ctx context.Context, path string) (desc daemon.RuntimeInfo, err error) {
	if err = ctx.Err(); err != nil {
		return daemon.RuntimeInfo{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return daemon.RuntimeInfo{}, daemon.ErrDescriptorNotFound
		}
		return daemon.RuntimeInfo{}, fmt.Errorf("inspect daemon descriptor: %w", err)
	}
	if !info.Mode().IsRegular() {
		return daemon.RuntimeInfo{}, fmt.Errorf("daemon descriptor %s is not a regular file", path)
	}
	if info.Size() > maxDescriptorBytes {
		return daemon.RuntimeInfo{}, fmt.Errorf("daemon descriptor exceeds %d bytes", maxDescriptorBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return daemon.RuntimeInfo{}, daemon.ErrDescriptorNotFound
		}
		return daemon.RuntimeInfo{}, fmt.Errorf("open daemon descriptor: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close daemon descriptor: %w", closeErr))
		}
	}()

	actualInfo, err := file.Stat()
	if err != nil {
		return daemon.RuntimeInfo{}, fmt.Errorf("stat opened daemon descriptor: %w", err)
	}
	if !actualInfo.Mode().IsRegular() || !os.SameFile(info, actualInfo) {
		return daemon.RuntimeInfo{}, fmt.Errorf("daemon descriptor %s changed during open", path)
	}

	data, err := io.ReadAll(io.LimitReader(file, maxDescriptorBytes+1))
	if err != nil {
		return daemon.RuntimeInfo{}, fmt.Errorf("read daemon descriptor: %w", err)
	}
	if len(data) > maxDescriptorBytes {
		return daemon.RuntimeInfo{}, fmt.Errorf("daemon descriptor exceeds %d bytes", maxDescriptorBytes)
	}
	if err = json.Unmarshal(data, &desc); err != nil {
		return daemon.RuntimeInfo{}, fmt.Errorf("decode daemon descriptor: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return daemon.RuntimeInfo{}, err
	}
	return desc, nil
}

func (h *Handle) ensureHeld() error {
	return lockscope.WithMutexLock(&h.mu, func() error {
		if h.released || h.file == nil {
			return ErrLockReleased
		}
		return nil
	})
}

func ensurePrivateDataDir(dir string) error {
	info, err := os.Lstat(dir)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("daemon data path %s is not a real directory", dir)
		}
		return enforcePrivateDirMode(dir)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect daemon data directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create daemon data directory: %w", err)
	}
	return enforcePrivateDirMode(dir)
}

func prepareDescriptorTemp(dir string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, ".daemon-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temporary daemon descriptor: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func(cause error) (string, error) {
		return "", errors.Join(cause, tmp.Close(), removeTempFile(tmpPath))
	}
	if err := enforcePrivateFileMode(tmp); err != nil {
		return cleanup(err)
	}
	if _, err := tmp.Write(data); err != nil {
		return cleanup(fmt.Errorf("write temporary daemon descriptor: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		return cleanup(fmt.Errorf("sync temporary daemon descriptor: %w", err))
	}
	if err := tmp.Close(); err != nil {
		return "", errors.Join(fmt.Errorf("close temporary daemon descriptor: %w", err), removeTempFile(tmpPath))
	}
	return tmpPath, nil
}

func removeTempFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove temporary daemon descriptor: %w", err)
	}
	return nil
}
