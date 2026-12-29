// Package shellenv reads the environment that a terminal of the user has. A program
// that the desktop starts gets a short PATH, without the folders where agents, Node
// and other tools usually are.
package shellenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// Command is the hidden command of `conduit` that Read runs in the shell.
	Command = "print-environment"
	// readingVariable tells the start files of the shell that no person waits.
	readingVariable = "CONDUIT_READING_ENVIRONMENT"

	marker  = "__conduit_environment__"
	timeout = 10 * time.Second
)

// shells take -l, -i and -c. For another one the environment stays as it is.
var shells = []string{"zsh", "bash", "fish", "sh", "ksh", "dash"}

// ofShell belongs to the one shell that was asked.
var ofShell = []string{"SHLVL", "_", "PWD", "OLDPWD", "TERM", readingVariable}

// ofDesktop stays as the desktop set it: the data folder is found through it.
var ofDesktop = []string{"HOME"}

// Print writes the environment of this process so that Read finds it between the
// other output of the shell.
func Print(out io.Writer) error {
	data, err := json.Marshal(os.Environ())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "\n%s%s%s\n", marker, data, marker)
	return err
}

// Needed reports whether this process was started by the desktop and not from a shell.
func Needed(goos string, getenv func(string) string) bool {
	return goos != "windows" && getenv("SHLVL") == ""
}

// Read starts the login shell of the user, which runs program with Command.
func Read(ctx context.Context, shell, program string) ([]string, error) {
	if !filepath.IsAbs(shell) || !slices.Contains(shells, filepath.Base(shell)) {
		return nil, fmt.Errorf("the environment can't be read with this shell: %q", shell)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", quote(program)+" "+Command)
	cmd.Env = append(os.Environ(), readingVariable+"=1", "TERM=dumb")
	// A program that the start files leave behind can keep the output open.
	cmd.WaitDelay = time.Second
	ownGroup(cmd)
	out, err := cmd.Output()
	environment, found := find(out)
	if !found {
		return nil, errors.Join(errors.New("the shell did not give its environment"), err)
	}
	return merge(environment, os.Environ()), nil
}

func quote(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

func find(out []byte) ([]string, bool) {
	_, rest, found := bytes.Cut(out, []byte(marker))
	if !found {
		return nil, false
	}
	data, _, found := bytes.Cut(rest, []byte(marker))
	var environment []string
	if !found || json.Unmarshal(data, &environment) != nil {
		return nil, false
	}
	return environment, true
}

// merge takes the values of the shell, and from the desktop what the shell does not have.
func merge(shell, desktop []string) []string {
	var merged []string
	seen := map[string]bool{}
	add := func(entries []string, skip []string) {
		for _, entry := range entries {
			name, _, _ := strings.Cut(entry, "=")
			if name == "" || seen[name] || slices.Contains(skip, name) {
				continue
			}
			seen[name] = true
			merged = append(merged, entry)
		}
	}
	add(shell, append(slices.Clone(ofShell), ofDesktop...))
	add(desktop, ofShell)
	return merged
}
