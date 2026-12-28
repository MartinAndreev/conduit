package antigravity

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"

	"github.com/MartinAndreev/conduit/internal/harnesses/acp"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
)

// acpArguments start `agy acp` with Antigravity's own terminal sandbox enabled
// and default user customizations disabled (spec 012, Martin 2026-11-23). An
// external macOS sandbox-exec wrapper is not used because agy invokes
// sandbox-exec internally for run_command and macOS rejects nested
// sandbox_apply (recorded 2026-11-23).
var acpArguments = []string{"acp", "--sandbox", "--include-default-customizations=false"}

// executablePlaceholder replaces the configured executable path in the hashed
// launch vector, so the launch hash does not depend on where `agy` is installed.
const executablePlaceholder = "<antigravity>"

func planLaunch(execPath, workspaceDir, platform string) acp.LaunchPlan {
	if platform == "" {
		platform = runtime.GOOS
	}
	return acp.LaunchPlan{
		Spec: processruntime.Spec{
			Path: execPath,
			Args: append([]string(nil), acpArguments...),
			Dir:  workspaceDir,
		},
		ConfigHash:     launchConfigHash(),
		Platform:       platform,
		SandboxApplied: true,
	}
}

// launchConfigHash hashes the launch vector with the executable replaced by a
// placeholder. It excludes the working directory and environment and uses the
// same length-prefixed SHA-256 scheme as Codex and OpenCode.
func launchConfigHash() string {
	return hashLaunchArguments(append([]string{executablePlaceholder}, acpArguments...))
}

func hashLaunchArguments(args []string) string {
	digest := sha256.New()
	for _, arg := range args {
		fmt.Fprintf(digest, "%d:%s", len(arg), arg)
	}
	return hex.EncodeToString(digest.Sum(nil))
}
