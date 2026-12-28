// Package updatesinfra finds, fetches, checks and replaces a copy of Conduit.
package updatesinfra

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
)

const (
	macDaemonProgram = "Contents/Resources/bin/conduit"
	macWindowProgram = "Contents/MacOS/Conduit"
)

// RunningInstallation is the copy of Conduit that this process belongs to.
func RunningInstallation() updates.Installation {
	program, err := os.Executable()
	if err != nil {
		return updates.Installation{Kind: updates.InstallUnknown}
	}
	return Locate(program)
}

// Locate finds the app or the folder around one of its two programs.
func Locate(program string) updates.Installation {
	program, err := filepath.EvalSymlinks(program)
	if err != nil {
		return updates.Installation{Kind: updates.InstallUnknown}
	}
	for _, inside := range []string{macDaemonProgram, macWindowProgram} {
		root, found := strings.CutSuffix(program, string(filepath.Separator)+filepath.FromSlash(inside))
		if !found || !strings.HasSuffix(root, ".app") {
			continue
		}
		app := updates.Installation{Kind: updates.InstallMacApp, Root: root}
		if isProgram(DaemonProgram(app)) && isProgram(WindowProgram(app)) {
			return app
		}
		return updates.Installation{Kind: updates.InstallUnknown, Root: root}
	}
	folder := updates.Installation{Kind: updates.InstallFolder, Root: filepath.Dir(program)}
	hasDaemon, hasWindow := isProgram(DaemonProgram(folder)), isProgram(WindowProgram(folder))
	switch {
	case hasDaemon && hasWindow:
	case hasDaemon:
		folder.Kind = updates.InstallCLI
	default:
		folder.Kind = updates.InstallUnknown
	}
	return folder
}

func isProgram(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func programName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// DaemonProgram is the path of `conduit`.
func DaemonProgram(i updates.Installation) string {
	if i.Kind == updates.InstallMacApp {
		return filepath.Join(i.Root, filepath.FromSlash(macDaemonProgram))
	}
	return filepath.Join(i.Root, programName("conduit"))
}

// WindowProgram is the path of the desktop window.
func WindowProgram(i updates.Installation) string {
	if i.Kind == updates.InstallMacApp {
		return filepath.Join(i.Root, filepath.FromSlash(macWindowProgram))
	}
	return filepath.Join(i.Root, programName("conduit-gui"))
}

// Writable reports whether the app can be moved away and replaced.
func Writable(i updates.Installation) bool {
	if i.Root == "" || !isWritable(i.Root) {
		return false
	}
	return i.Kind != updates.InstallMacApp || isWritable(filepath.Dir(i.Root))
}

// HoldWindow marks that a window of this copy is open, until the process ends or
// lets go. An update waits for all of them. The lock is on the program itself, so there
// is nothing to leave behind.
func HoldWindow(i updates.Installation) (letGo func()) {
	nothing := func() {}
	if i.Kind != updates.InstallMacApp && i.Kind != updates.InstallFolder {
		return nothing
	}
	file, err := os.Open(WindowProgram(i))
	if err != nil {
		return nothing
	}
	for range 20 {
		if locked, err := tryLock(file, false); locked {
			heldWindow = file
			return func() { _ = file.Close() }
		} else if err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = file.Close()
	return nothing
}

// heldWindow keeps the file from being closed by the garbage collector.
var heldWindow *os.File

// WindowOpen reports whether a window of this copy is open.
func WindowOpen(i updates.Installation) bool {
	file, err := os.Open(WindowProgram(i))
	if err != nil {
		return false
	}
	defer file.Close()
	locked, err := tryLock(file, true)
	return err == nil && !locked
}
