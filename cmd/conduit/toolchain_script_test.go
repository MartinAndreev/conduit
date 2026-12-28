package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMacOSToolchainEnvHelper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "scripts", "macos-toolchain-env.sh"))
	if err != nil {
		t.Fatal(err)
	}

	writeStub := func(t *testing.T, dir, name, body string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	runCase := func(t *testing.T, unameOS, selectedDev, xcodeVer, sdkPath, sdkVer, initialDevDir string, cltDir string) string {
		t.Helper()
		binDir := t.TempDir()
		writeStub(t, binDir, "uname", "printf '%s\\n' "+shellQuote(unameOS))
		writeStub(t, binDir, "xcode-select", "printf '%s\\n' "+shellQuote(selectedDev))
		writeStub(t, binDir, "xcodebuild", "printf 'Xcode %s\\nBuild version 26F1\\n' "+shellQuote(xcodeVer))
		writeStub(t, binDir, "xcrun", `case "$1" in --show-sdk-path) printf '%s\n' `+shellQuote(sdkPath)+`;; --show-sdk-version) printf '%s\n' `+shellQuote(sdkVer)+`;; esac`)

		cmd := exec.Command("/bin/sh", "-c", `. "$1"; printf '%s' "${DEVELOPER_DIR:-}"`, "_", scriptPath)
		env := []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"CONDUIT_CLT_DIR=" + cltDir,
		}
		if initialDevDir != "" {
			env = append(env, "DEVELOPER_DIR="+initialDevDir)
		}
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("helper failed: %v (%s)", err, out)
		}
		return string(out)
	}

	setupCLT := func(t *testing.T, targetName string) (cltDir, symlinkPath string) {
		t.Helper()
		cltDir = t.TempDir()
		sdks := filepath.Join(cltDir, "SDKs")
		target := filepath.Join(sdks, targetName)
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		symlinkPath = filepath.Join(sdks, "MacOSX.sdk")
		if err := os.Symlink(targetName, symlinkPath); err != nil {
			t.Fatal(err)
		}
		return cltDir, symlinkPath
	}

	t.Run("xcode 26 with CLT MacOSX.sdk symlink to MacOSX27.0.sdk switches DEVELOPER_DIR", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "MacOSX27.0.sdk")
		got := runCase(t, "Darwin", "/Applications/Xcode.app/Contents/Developer", "26.6", symlinkSDK, "27.0", "", cltDir)
		if got != cltDir {
			t.Fatalf("DEVELOPER_DIR = %q, want %q", got, cltDir)
		}
	})

	t.Run("xcode 26 with CLT sdk version 27.1 and generic dir name switches DEVELOPER_DIR", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "CustomSDK.sdk")
		got := runCase(t, "Darwin", "/Applications/Xcode.app/Contents/Developer", "26.6", symlinkSDK, "27.1", "", cltDir)
		if got != cltDir {
			t.Fatalf("DEVELOPER_DIR = %q, want %q", got, cltDir)
		}
	})

	t.Run("xcode 27 leaves DEVELOPER_DIR unset", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "MacOSX27.0.sdk")
		got := runCase(t, "Darwin", "/Applications/Xcode.app/Contents/Developer", "27.2", symlinkSDK, "27.0", "", cltDir)
		if got != "" {
			t.Fatalf("DEVELOPER_DIR = %q, want empty", got)
		}
	})

	t.Run("explicit DEVELOPER_DIR is preserved", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "MacOSX27.0.sdk")
		got := runCase(t, "Darwin", "/Applications/Xcode.app/Contents/Developer", "26.6", symlinkSDK, "27.0", "/custom/dev", cltDir)
		if got != "/custom/dev" {
			t.Fatalf("DEVELOPER_DIR = %q, want /custom/dev", got)
		}
	})

	t.Run("xcode 26 with CLT SDK 26.5 leaves DEVELOPER_DIR unset", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "MacOSX26.5.sdk")
		got := runCase(t, "Darwin", "/Applications/Xcode.app/Contents/Developer", "26.6", symlinkSDK, "26.5", "", cltDir)
		if got != "" {
			t.Fatalf("DEVELOPER_DIR = %q, want empty", got)
		}
	})

	t.Run("linux leaves DEVELOPER_DIR unset", func(t *testing.T) {
		cltDir, symlinkSDK := setupCLT(t, "MacOSX27.0.sdk")
		got := runCase(t, "Linux", "/Applications/Xcode.app/Contents/Developer", "26.6", symlinkSDK, "27.0", "", cltDir)
		if got != "" {
			t.Fatalf("DEVELOPER_DIR = %q, want empty", got)
		}
	})
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
