//go:build !windows

package transport

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"golang.org/x/sys/unix"
)

const (
	ownerLockFileName = ".owner.lock"
	socketFileName    = "s.sock"
)

// OwnerRoot manages one live process's flocked MCP runtime directory
// (<tempBase>/cnd-<uid>-<dataDirHash8>/<pid>-<rand4>/). Every process that
// owns MCP session leases (such as `conduit run` or `conduit daemon`) holds
// its own OwnerRoot so parallel processes and restarts never delete each
// other's active sockets.
type OwnerRoot struct {
	BaseRoot string
	OwnerDir string

	mu       sync.Mutex
	lockFile *os.File
	closed   bool
}

// SessionEndpoint owns one per-session 0700 subdirectory and 0600 Unix domain
// socket listener inside an OwnerRoot.
type SessionEndpoint struct {
	SessionDir string
	SocketPath string
	Listener   net.Listener

	mu     sync.Mutex
	closed bool
}

// NewOwnerRoot creates or validates the private 0700 runtime base root for
// dataDir outside ~/.conduit, creates this process's flocked OwnerDir, and
// safely sweeps only dead sibling owner directories whose .owner.lock can be
// acquired non-blockingly.
func NewOwnerRoot(dataDir string) (*OwnerRoot, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("mcp runtime data directory is required")
	}
	cleanDataDir := filepath.Clean(dataDir)
	sum := sha256.Sum256([]byte(cleanDataDir))
	hash8 := hex.EncodeToString(sum[:4])
	uid := os.Getuid()
	baseName := fmt.Sprintf("cnd-%d-%s", uid, hash8)

	for attempt := 0; attempt < 3; attempt++ {
		var randBytes [2]byte
		if _, err := rand.Read(randBytes[:]); err != nil {
			return nil, fmt.Errorf("generate owner dir nonce: %w", err)
		}
		ownerName := fmt.Sprintf("%d-%s", os.Getpid(), hex.EncodeToString(randBytes[:]))

		baseRoot, err := selectSafeBaseRoot(baseName, ownerName)
		if err != nil {
			return nil, err
		}
		if err := ensurePrivateOwnedDir(baseRoot, uint32(uid)); err != nil {
			return nil, err
		}

		ownerDir := filepath.Join(baseRoot, ownerName)
		if err := os.Mkdir(ownerDir, 0o700); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return nil, fmt.Errorf("create mcp owner dir: %w", err)
		}
		if err := os.Chmod(ownerDir, 0o700); err != nil {
			_ = os.RemoveAll(ownerDir)
			return nil, fmt.Errorf("chmod mcp owner dir: %w", err)
		}

		lockPath := filepath.Join(ownerDir, ownerLockFileName)
		lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0o600)
		if err != nil {
			_ = os.RemoveAll(ownerDir)
			return nil, fmt.Errorf("open mcp owner lock: %w", err)
		}
		if err := unix.Flock(int(lockFile.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			_ = lockFile.Close()
			_ = os.RemoveAll(ownerDir)
			return nil, fmt.Errorf("lock mcp owner dir: %w", err)
		}

		// Verify the locked inode is still the live lockPath on disk (prevents a
		// concurrent sibling sweeper from unlinking ownerDir before our Flock landed).
		fdInfo, fdErr := lockFile.Stat()
		pathInfo, pathErr := os.Lstat(lockPath)
		if fdErr != nil || pathErr != nil || !os.SameFile(fdInfo, pathInfo) {
			_ = unix.Flock(int(lockFile.Fd()), unix.LOCK_UN)
			_ = lockFile.Close()
			continue
		}

		root := &OwnerRoot{
			BaseRoot: baseRoot,
			OwnerDir: ownerDir,
			lockFile: lockFile,
		}
		// Best-effort sweep of dead sibling owner directories only.
		sweepDeadOwnerDirs(baseRoot, ownerName, uint32(uid))
		return root, nil
	}
	return nil, errors.New("failed to acquire live mcp owner directory lock after concurrent sweep race")
}

// OpenSessionEndpoint allocates a private 0700 per-session directory and binds
// a 0600 Unix domain socket inside this OwnerRoot.
func (r *OwnerRoot) OpenSessionEndpoint(shortID string) (*SessionEndpoint, error) {
	if shortID == "" || strings.ContainsAny(shortID, `/\`) || shortID == "." || shortID == ".." {
		return nil, errors.New("invalid mcp session directory name")
	}
	var closed bool
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		closed = r.closed
		return nil
	})
	if closed {
		return nil, errors.New("mcp owner root is closed")
	}

	sessionDir := filepath.Join(r.OwnerDir, shortID)
	sockPath := filepath.Join(sessionDir, socketFileName)
	if limit := maxUnixSocketPathLen(); limit > 0 && len(sockPath) > limit {
		return nil, fmt.Errorf("mcp socket path %q exceeds OS limit of %d bytes", sockPath, limit)
	}
	if err := os.Mkdir(sessionDir, 0o700); err != nil {
		return nil, fmt.Errorf("create mcp session dir: %w", err)
	}
	if err := os.Chmod(sessionDir, 0o700); err != nil {
		_ = os.RemoveAll(sessionDir)
		return nil, fmt.Errorf("chmod mcp session dir: %w", err)
	}

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = os.RemoveAll(sessionDir)
		return nil, fmt.Errorf("listen mcp session unix socket: %w", err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.RemoveAll(sessionDir)
		return nil, fmt.Errorf("chmod mcp session unix socket: %w", err)
	}
	return &SessionEndpoint{
		SessionDir: sessionDir,
		SocketPath: sockPath,
		Listener:   ln,
	}, nil
}

// WriteSessionFile writes a private 0600 regular file inside this session's
// 0700 directory (e.g. Claude's temporary mcp.json). Ownership stays with the
// SessionEndpoint, which removes it on Close.
func (e *SessionEndpoint) WriteSessionFile(name string, data []byte) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." || name == socketFileName {
		return "", errors.New("invalid mcp session file name")
	}
	var closed bool
	_ = lockscope.WithMutexLock(&e.mu, func() error {
		closed = e.closed
		return nil
	})
	if closed {
		return "", errors.New("mcp session endpoint is closed")
	}
	path := filepath.Join(e.SessionDir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return "", fmt.Errorf("create mcp session file: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("chmod mcp session file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write mcp session file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("sync mcp session file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close mcp session file: %w", err)
	}
	return path, nil
}

// Close closes the Unix socket listener and safely removes the socket and all
// regular files inside this session's private directory. Idempotent.
func (e *SessionEndpoint) Close() error {
	var alreadyClosed bool
	_ = lockscope.WithMutexLock(&e.mu, func() error {
		if e.closed {
			alreadyClosed = true
			return nil
		}
		e.closed = true
		return nil
	})
	if alreadyClosed {
		return nil
	}
	var errs []error
	if e.Listener != nil {
		if err := e.Listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if err := removeSessionDirContents(e.SessionDir); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Close releases this process's .owner.lock and removes its OwnerDir. Idempotent.
func (r *OwnerRoot) Close() error {
	var file *os.File
	var alreadyClosed bool
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		if r.closed {
			alreadyClosed = true
			return nil
		}
		r.closed = true
		file = r.lockFile
		r.lockFile = nil
		return nil
	})
	if alreadyClosed {
		return nil
	}
	var errs []error
	if entries, err := os.ReadDir(r.OwnerDir); err == nil {
		for _, entry := range entries {
			if entry.Name() == ownerLockFileName {
				continue
			}
			full := filepath.Join(r.OwnerDir, entry.Name())
			if info, lerr := os.Lstat(full); lerr == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				if rerr := removeSessionDirContents(full); rerr != nil {
					errs = append(errs, rerr)
				}
			}
		}
	}
	lockPath := filepath.Join(r.OwnerDir, ownerLockFileName)
	if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	if file != nil {
		if err := unix.Flock(int(file.Fd()), unix.LOCK_UN); err != nil {
			errs = append(errs, err)
		}
		if err := file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := os.Remove(r.OwnerDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// DialSession opens a local Unix domain socket connection to socketPath.
func DialSession(socketPath string, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return net.DialTimeout("unix", socketPath, timeout)
}

func selectSafeBaseRoot(baseName, ownerName string) (string, error) {
	limit := maxUnixSocketPathLen()
	// Sample path with 8-char session id + s.sock.
	fits := func(tempBase string) bool {
		if limit <= 0 {
			return true
		}
		sample := filepath.Join(tempBase, baseName, ownerName, "12345678", socketFileName)
		return len(sample) <= limit
	}
	candidates := []string{os.TempDir(), "/tmp"}
	for _, base := range candidates {
		if base == "" {
			continue
		}
		clean := filepath.Clean(base)
		if fits(clean) {
			return filepath.Join(clean, baseName), nil
		}
	}
	return "", fmt.Errorf("unable to construct unix socket path within OS limit (%d bytes)", limit)
}

func ensurePrivateOwnedDir(dir string, expectedUID uint32) error {
	err := os.Mkdir(dir, 0o700)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("create mcp runtime base dir: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspect mcp runtime base dir: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("mcp runtime base path %s is not a real directory", dir)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != expectedUID {
		return fmt.Errorf("mcp runtime base path %s is not owned by current user", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod mcp runtime base dir: %w", err)
	}
	return nil
}

func sweepDeadOwnerDirs(baseRoot, selfOwnerName string, expectedUID uint32) {
	entries, err := os.ReadDir(baseRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == selfOwnerName {
			continue
		}
		dirPath := filepath.Join(baseRoot, name)
		info, err := os.Lstat(dirPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != expectedUID {
			continue
		}
		lockPath := filepath.Join(dirPath, ownerLockFileName)
		linfo, err := os.Lstat(lockPath)
		if err != nil || !linfo.Mode().IsRegular() {
			continue
		}
		f, err := os.OpenFile(lockPath, os.O_RDWR|unix.O_NOFOLLOW, 0o600)
		if err != nil {
			continue
		}
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			// Live sibling owner still holds the lock; never touch its sockets.
			_ = f.Close()
			continue
		}
		// Lock acquired: sibling owner process is dead. Clean up safely.
		if subEntries, err := os.ReadDir(dirPath); err == nil {
			for _, sub := range subEntries {
				if sub.Name() == ownerLockFileName {
					continue
				}
				subPath := filepath.Join(dirPath, sub.Name())
				if sinfo, lerr := os.Lstat(subPath); lerr == nil && sinfo.IsDir() && sinfo.Mode()&os.ModeSymlink == 0 {
					_ = removeSessionDirContents(subPath)
				}
			}
		}
		_ = os.Remove(lockPath)
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		_ = f.Close()
		_ = os.Remove(dirPath)
	}
}

func removeSessionDirContents(sessionDir string) error {
	info, err := os.Lstat(sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("mcp session path %s is not a real directory", sessionDir)
	}
	entries, err := os.ReadDir(sessionDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, entry := range entries {
		p := filepath.Join(sessionDir, entry.Name())
		einfo, lerr := os.Lstat(p)
		if lerr != nil {
			if !errors.Is(lerr, os.ErrNotExist) {
				errs = append(errs, lerr)
			}
			continue
		}
		// Only remove sockets and regular session files; never follow symlinks.
		if einfo.Mode()&os.ModeSocket != 0 || einfo.Mode().IsRegular() {
			if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				errs = append(errs, rmErr)
			}
		}
	}
	if rmErr := os.Remove(sessionDir); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		errs = append(errs, rmErr)
	}
	return errors.Join(errs...)
}

func maxUnixSocketPathLen() int {
	return len(unix.RawSockaddrUnix{}.Path) - 1
}
