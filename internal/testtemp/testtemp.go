// Package testtemp has what tests need to run on every system. It is only for
// tests.
package testtemp

import (
	"path/filepath"
	"runtime"
)

// Root is the parent for os.MkdirTemp when a test puts a socket in the folder:
// the usual temporary folder of macOS is too long for one.
func Root() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	return "/tmp"
}

// Abs is an absolute path of this system for a path such as /repo/main.go.
func Abs(path string) string {
	if runtime.GOOS == "windows" {
		return "C:" + filepath.FromSlash(path)
	}
	return path
}
