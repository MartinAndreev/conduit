//go:build !windows

package transport

import (
	"os"
	"testing"
)

func requireOnlyThisUser(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%s must be private: info=%v err=%v", path, info, err)
	}
}
