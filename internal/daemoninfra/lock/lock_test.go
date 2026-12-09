package lock

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon"
)

func shortTempDir(t *testing.T) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "cnd-l-*")
	if err != nil {
		dir, err = os.MkdirTemp("", "cnd-l-*")
		if err != nil {
			t.Fatalf("create short temp dir: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestAcquireContentionAndRelease(t *testing.T) {
	dir := shortTempDir(t)
	paths, err := PathsFromDataDir(filepath.Join(dir, ".conduit"))
	if err != nil {
		t.Fatalf("PathsFromDataDir: %v", err)
	}

	first, err := Acquire(context.Background(), paths)
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}

	info := daemon.RuntimeInfo{
		InstanceID: "daemon-1",
		PID:        os.Getpid(),
		StartedAt:  time.Now().UTC().Truncate(time.Second),
		HTTPURL:    "http://127.0.0.1:4242",
		AuthToken:  "token-1",
	}
	if err := first.PublishDescriptor(context.Background(), info); err != nil {
		t.Fatalf("PublishDescriptor: %v", err)
	}
	// Verify no temporary descriptor files leak into the data directory.
	if matches, _ := filepath.Glob(filepath.Join(paths.DataDir, ".daemon-*.tmp")); len(matches) != 0 {
		t.Fatalf("unexpected temporary files leaked: %v", matches)
	}

	// Second acquire in same process must fail with ErrAlreadyRunning and leave daemon.json intact.
	second, err := Acquire(context.Background(), paths)
	if !errors.Is(err, daemon.ErrAlreadyRunning) {
		t.Fatalf("second Acquire err = %v, want ErrAlreadyRunning", err)
	}
	if second != nil {
		t.Fatalf("expected nil handle on contention")
	}

	readBack, err := ReadDescriptor(context.Background(), paths.DescriptorFile)
	if err != nil {
		t.Fatalf("ReadDescriptor after failed contender: %v", err)
	}
	if readBack.InstanceID != info.InstanceID || readBack.AuthToken != info.AuthToken {
		t.Fatalf("descriptor corrupted: got %+v, want %+v", readBack, info)
	}

	if runtime.GOOS != "windows" {
		st, err := os.Stat(paths.DescriptorFile)
		if err != nil {
			t.Fatalf("stat descriptor: %v", err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("descriptor mode = %o, want 0600", st.Mode().Perm())
		}
		lockSt, err := os.Stat(paths.LockFile)
		if err != nil {
			t.Fatalf("stat lock file: %v", err)
		}
		if lockSt.Mode().Perm() != 0o600 {
			t.Fatalf("lock file mode = %o, want 0600", lockSt.Mode().Perm())
		}
		dirSt, err := os.Stat(paths.DataDir)
		if err != nil {
			t.Fatalf("stat data dir: %v", err)
		}
		if dirSt.Mode().Perm() != 0o700 {
			t.Fatalf("data dir mode = %o, want 0700", dirSt.Mode().Perm())
		}
	}

	if err := first.Release(); err != nil {
		t.Fatalf("first Release: %v", err)
	}
	// Idempotent release and post-release CleanupArtifacts rejection.
	if err := first.Release(); err != nil {
		t.Fatalf("second Release: %v", err)
	}
	if err := first.CleanupArtifacts(context.Background()); !errors.Is(err, ErrLockReleased) {
		t.Fatalf("CleanupArtifacts after Release err = %v, want ErrLockReleased", err)
	}
	if _, err := ReadDescriptor(context.Background(), paths.DescriptorFile); !errors.Is(err, daemon.ErrDescriptorNotFound) {
		t.Fatalf("descriptor should be removed after Release; err = %v", err)
	}

	// After release, a new lock can be acquired cleanly.
	third, err := Acquire(context.Background(), paths)
	if err != nil {
		t.Fatalf("third Acquire after release: %v", err)
	}
	if err := third.Release(); err != nil {
		t.Fatalf("third Release: %v", err)
	}
}

func TestStaleUnixSocketCleanupAndFileProtection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket test only applies on non-Windows")
	}
	dir := shortTempDir(t)
	paths, err := PathsFromDataDir(filepath.Join(dir, ".conduit"))
	if err != nil {
		t.Fatalf("PathsFromDataDir: %v", err)
	}

	handle, err := Acquire(context.Background(), paths)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer func() { _ = handle.Release() }()

	// Create a real stale Unix socket file by binding and closing without unlink.
	ln, err := net.Listen("unix", paths.SocketFile)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	if uln, ok := ln.(*net.UnixListener); ok {
		uln.SetUnlinkOnClose(false)
	}
	_ = ln.Close()

	sockPath, err := handle.PrepareUnixSocket(context.Background())
	if err != nil {
		t.Fatalf("PrepareUnixSocket stale cleanup failed: %v", err)
	}
	if sockPath != paths.SocketFile {
		t.Fatalf("sockPath = %q, want %q", sockPath, paths.SocketFile)
	}
	if _, err := os.Lstat(paths.SocketFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale socket to be removed; lstat err = %v", err)
	}

	// Regular file at socket path must be rejected and NEVER deleted.
	if err := os.WriteFile(paths.SocketFile, []byte("precious"), 0o600); err != nil {
		t.Fatalf("write regular file: %v", err)
	}
	if _, err := handle.PrepareUnixSocket(context.Background()); !errors.Is(err, daemon.ErrNotSocket) {
		t.Fatalf("PrepareUnixSocket on regular file err = %v, want ErrNotSocket", err)
	}
	data, err := os.ReadFile(paths.SocketFile)
	if err != nil || string(data) != "precious" {
		t.Fatalf("regular file at socket path was modified or deleted: data=%q err=%v", string(data), err)
	}
	_ = os.Remove(paths.SocketFile)

	// Symlink at socket path must also be rejected and NEVER deleted.
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Symlink(target, paths.SocketFile); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := handle.PrepareUnixSocket(context.Background()); !errors.Is(err, daemon.ErrNotSocket) {
		t.Fatalf("PrepareUnixSocket on symlink err = %v, want ErrNotSocket", err)
	}
	if _, err := os.Lstat(paths.SocketFile); err != nil {
		t.Fatalf("symlink at socket path must not be removed: %v", err)
	}
}

func TestCrashRecoveryAndForeignDescriptorPreservation(t *testing.T) {
	dir := shortTempDir(t)
	paths, err := PathsFromDataDir(filepath.Join(dir, ".conduit"))
	if err != nil {
		t.Fatalf("PathsFromDataDir: %v", err)
	}
	if err := os.MkdirAll(paths.DataDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// Simulate stale daemon.json left behind after a crash.
	if err := os.WriteFile(paths.DescriptorFile, []byte(`{"instance_id":"daemon-crashed","http_url":"http://127.0.0.1:1"}`), 0o600); err != nil {
		t.Fatalf("write stale descriptor: %v", err)
	}

	h, err := Acquire(context.Background(), paths)
	if err != nil {
		t.Fatalf("Acquire after crash: %v", err)
	}
	fresh := daemon.RuntimeInfo{
		InstanceID: "daemon-fresh",
		PID:        os.Getpid(),
		StartedAt:  time.Now().UTC(),
		HTTPURL:    "http://127.0.0.1:9999",
		AuthToken:  "fresh-token",
	}
	if err := h.PublishDescriptor(context.Background(), fresh); err != nil {
		t.Fatalf("PublishDescriptor over stale: %v", err)
	}
	got, err := ReadDescriptor(context.Background(), paths.DescriptorFile)
	if err != nil || got.InstanceID != "daemon-fresh" {
		t.Fatalf("expected overwritten fresh descriptor, got %+v err=%v", got, err)
	}

	// Simulate an external replacement with another instance_id: CleanupArtifacts must NOT delete it.
	if err := os.WriteFile(paths.DescriptorFile, []byte(`{"instance_id":"daemon-other","http_url":"http://127.0.0.1:8888"}`), 0o600); err != nil {
		t.Fatalf("write foreign descriptor: %v", err)
	}
	if err := h.CleanupArtifacts(context.Background()); err != nil {
		t.Fatalf("CleanupArtifacts: %v", err)
	}
	foreign, err := ReadDescriptor(context.Background(), paths.DescriptorFile)
	if err != nil || foreign.InstanceID != "daemon-other" {
		t.Fatalf("foreign descriptor must be preserved; got %+v err=%v", foreign, err)
	}
	if err := h.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

func TestMultiProcessLockContention(t *testing.T) {
	if os.Getenv("CONDUIT_TEST_LOCK_HELPER") == "1" {
		dataDir := os.Getenv("CONDUIT_TEST_LOCK_DIR")
		paths, err := PathsFromDataDir(dataDir)
		if err != nil {
			os.Exit(10)
		}
		h, err := Acquire(context.Background(), paths)
		if errors.Is(err, daemon.ErrAlreadyRunning) {
			os.Exit(42)
		}
		if err != nil {
			os.Exit(11)
		}
		_ = h.Release()
		os.Exit(0)
	}

	dir := shortTempDir(t)
	paths, err := PathsFromDataDir(filepath.Join(dir, ".conduit"))
	if err != nil {
		t.Fatalf("PathsFromDataDir: %v", err)
	}
	holder, err := Acquire(context.Background(), paths)
	if err != nil {
		t.Fatalf("Acquire holder: %v", err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestMultiProcessLockContention$")
	cmd.Env = append(os.Environ(),
		"CONDUIT_TEST_LOCK_HELPER=1",
		"CONDUIT_TEST_LOCK_DIR="+paths.DataDir,
	)
	err = cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 {
		t.Fatalf("expected child process exit code 42 (ErrAlreadyRunning), got err=%v", err)
	}

	if err := holder.Release(); err != nil {
		t.Fatalf("Release holder: %v", err)
	}

	cmd2 := exec.Command(os.Args[0], "-test.run=^TestMultiProcessLockContention$")
	cmd2.Env = append(os.Environ(),
		"CONDUIT_TEST_LOCK_HELPER=1",
		"CONDUIT_TEST_LOCK_DIR="+paths.DataDir,
	)
	if err := cmd2.Run(); err != nil {
		t.Fatalf("expected child process to acquire lock after release, got err=%v", err)
	}
}
