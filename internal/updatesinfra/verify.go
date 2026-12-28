package updatesinfra

import (
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
)

const (
	// The first start of a new program can be slow, because the system scans it.
	versionTimeout  = 60 * time.Second
	codesignTimeout = 60 * time.Second

	windowsDiskFull = syscall.Errno(112)
)

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || runtime.GOOS == "windows" && errors.Is(err, windowsDiskFull)
}

// StepError gives an error of the system the problem that the user reads about.
func StepError(err error) error {
	var known *updates.Error
	switch {
	case err == nil, errors.As(err, &known):
		return err
	case isDiskFull(err):
		return &updates.Error{Problem: updates.ProblemDiskFull, Detail: "the disk is full", Err: err}
	case errors.Is(err, fs.ErrPermission):
		return &updates.Error{Problem: updates.ProblemNotWritable, Detail: "the system refused a change", Err: err}
	}
	return &updates.Error{Problem: updates.ProblemInternal, Detail: "the update failed", Err: err}
}

// verify checks that unpacked has the programs of this version for this
// computer, and that it is from the same maker as the running app.
func verify(ctx context.Context, unpacked, running updates.Installation, version string) error {
	wrong := func(format string, args ...any) error {
		return &updates.Error{Problem: updates.ProblemWrongProgram, Detail: fmt.Sprintf(format, args...)}
	}
	for _, program := range []string{DaemonProgram(unpacked), WindowProgram(unpacked)} {
		if !isProgram(program) {
			return wrong("the package has no program %s", filepath.Base(program))
		}
		if err := checkPlatform(program, runtime.GOOS, runtime.GOARCH); err != nil {
			return wrong("%s: %v", filepath.Base(program), err)
		}
	}
	if unpacked.Kind == updates.InstallMacApp {
		if err := verifyApp(ctx, unpacked.Root, running.Root, version); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, DaemonProgram(unpacked), "--version")
	cmd.Dir = unpacked.Root
	cmd.WaitDelay = time.Second
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return wrong("the new program does not start: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "conduit "+version {
		return wrong("the new program says it is %.80q, not %q", got, "conduit "+version)
	}
	return nil
}

func checkPlatform(program, goos, goarch string) error {
	arch, err := "", error(nil)
	switch goos {
	case "darwin":
		var file *macho.File
		if file, err = macho.Open(program); err == nil {
			defer file.Close()
			arch = map[macho.Cpu]string{macho.CpuArm64: "arm64", macho.CpuAmd64: "amd64"}[file.Cpu]
		}
	case "windows":
		var file *pe.File
		if file, err = pe.Open(program); err == nil {
			defer file.Close()
			arch = map[uint16]string{pe.IMAGE_FILE_MACHINE_ARM64: "arm64", pe.IMAGE_FILE_MACHINE_AMD64: "amd64"}[file.Machine]
		}
	default:
		var file *elf.File
		if file, err = elf.Open(program); err == nil {
			defer file.Close()
			arch = map[elf.Machine]string{elf.EM_AARCH64: "arm64", elf.EM_X86_64: "amd64"}[file.Machine]
		}
	}
	if err != nil {
		return fmt.Errorf("not a program for %s: %w", goos, err)
	}
	if arch != goarch {
		return fmt.Errorf("a program for %q, not for %s", arch, goarch)
	}
	return nil
}

// verifyApp trusts codesign for the files of the app. A copy with a Developer ID
// is replaced only by one of the same team.
func verifyApp(ctx context.Context, app, runningApp, version string) error {
	ctx, cancel := context.WithTimeout(ctx, codesignTimeout)
	defer cancel()
	bad := func(format string, args ...any) error {
		return &updates.Error{Problem: updates.ProblemSignature, Detail: fmt.Sprintf(format, args...)}
	}
	team, err := signingTeam(ctx, runningApp)
	if err != nil {
		return bad("the signature of the running app can't be read: %v", err)
	}
	args := []string{"--verify", "--deep", "--strict"}
	if team != "" {
		args = append(args, `-R=anchor apple generic and certificate leaf[subject.OU] = "`+team+`"`)
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", append(args, "--", app)...).CombinedOutput(); err != nil {
		return bad("codesign refused the new app: %v: %.300s", err, out)
	}
	for key, want := range map[string]string{"CFBundleIdentifier": updates.BundleID, "CFBundleShortVersionString": version} {
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", "-o", "-", "--",
			filepath.Join(app, "Contents", "Info.plist")).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			return &updates.Error{Problem: updates.ProblemWrongProgram, Detail: fmt.Sprintf("%s of the new app is %.80q, not %q", key, got, want)}
		}
	}
	return nil
}

// signingTeam is empty for an app without a Developer ID.
func signingTeam(ctx context.Context, app string) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "-dv", "--", app).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "not signed at all") {
			return "", nil
		}
		return "", fmt.Errorf("%w: %.300s", err, out)
	}
	return parseSigningTeam(string(out))
}

func parseSigningTeam(details string) (string, error) {
	for line := range strings.Lines(details) {
		team, found := strings.CutPrefix(strings.TrimSpace(line), "TeamIdentifier=")
		if !found || team == "not set" {
			continue
		}
		for _, char := range team {
			if (char < 'A' || char > 'Z') && (char < '0' || char > '9') {
				return "", fmt.Errorf("unexpected team %q", team)
			}
		}
		return team, nil
	}
	return "", nil
}

// CanOpenWindow is false on Linux when this process runs outside of a desktop session.
func CanOpenWindow() bool {
	return runtime.GOOS != "linux" || os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}
