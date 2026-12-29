//go:build !windows

package shellenv

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test program stand in for `conduit`.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Command {
		if err := Print(os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func shellWithStartFile(t *testing.T, script string) string {
	t.Helper()
	const shell = "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		t.Skip("no bash")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return shell
}

func self(t *testing.T) string {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A path that the shell would split without quotes.
	link := filepath.Join(t.TempDir(), "it's a conduit")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	return link
}

func TestReadGivesWhatTheStartFilesSet(t *testing.T) {
	shell := shellWithStartFile(t, "echo welcome\nexport PATH=\"/opt/tools:$PATH\"\nexport TWO_LINES=$'a\\nb'\nexport HOME=/elsewhere\n")
	home := os.Getenv("HOME")
	got, err := Read(context.Background(), shell, self(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"TWO_LINES=a\nb", "HOME=" + home} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if !slices.ContainsFunc(got, func(entry string) bool { return strings.HasPrefix(entry, "PATH=/opt/tools:") }) {
		t.Errorf("the PATH of the start file is missing: %q", got)
	}
	for _, entry := range got {
		if name, _, _ := strings.Cut(entry, "="); slices.Contains(ofShell, name) {
			t.Errorf("%q belongs to the shell", entry)
		}
	}
}

func TestReadDoesNotWaitForever(t *testing.T) {
	shell := shellWithStartFile(t, "sleep 60\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Read(ctx, shell, self(t)); err == nil {
		t.Fatal("no error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
}

func TestReadRefusesAnUnknownShell(t *testing.T) {
	for _, shell := range []string{"", "zsh", "/usr/bin/tcsh"} {
		if _, err := Read(context.Background(), shell, "/bin/true"); err == nil {
			t.Errorf("%q was used", shell)
		}
	}
}

func TestNeededOnlyWithoutAShell(t *testing.T) {
	level := func(value string) func(string) string { return func(string) string { return value } }
	if !Needed("darwin", level("")) || Needed("darwin", level("1")) || Needed("windows", level("")) {
		t.Fatal("wrong answer")
	}
}
