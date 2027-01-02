package claude

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinAndreev/conduit/internal/harnesses/claude/rules"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// Launch policy for a writable workspace with provider.PermissionDeny. This is the spec 007 proposal (acceptEdits, sandboxed
// Bash, no web tools); its equivalence to Codex workspace-write/never is not
// yet verified live, so capabilities report permission behaviour as unknown.
// Without --permission-prompt-tool, `claude -p` denies every other request.
//
// provider.PermissionAsk keeps the same sandbox and settings, sends those other
// requests to Conduit as can_use_tool, and lets the web tools ask too.
//
// The settings add the isolation recorded as configuration I in
// specs/012-project-memory/evidence.md. The deny rules are not redundant: with
// the sandbox alone the agent can still read ~/.conduit. The value is a literal
// so its key order, and therefore the launch hash, is deterministic.
const (
	permissionModeArgument         = "acceptEdits"
	readOnlyPermissionModeArgument = "dontAsk"
	// readOnlyAskPermissionModeArgument sends what a read-only session may not
	// do by itself to Conduit, which shows a card only for MCP tools.
	readOnlyAskPermissionModeArgument = "default"
	disallowedToolsArgument           = "WebFetch,WebSearch"
	readOnlyDisallowedToolsArgument   = "Edit,Write,NotebookEdit,Bash,WebFetch,WebSearch"
	permissionPromptToolArgument      = "stdio"
	settingSourcesArgument            = "project,local"
	launchSettingsArgument            = `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"filesystem":{"denyRead":["~/.conduit"]}},"permissions":{"deny":["Read(~/.conduit/**)"]},"autoMemoryEnabled":false}`
	readOnlyLaunchSettingsArgument    = `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":false,"filesystem":{"denyRead":["~/.conduit"]}},"permissions":{"deny":["Edit","Write","NotebookEdit","Bash","Read(~/.conduit/**)"]},"autoMemoryEnabled":false}`
)

// launchProtocolArguments are the fixed arguments selecting the stream protocol.
func launchProtocolArguments() []string {
	return []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--replay-user-messages",
	}
}

// launchPolicyArguments are the fixed arguments that decide what claude may
// load and reach in a session without the tools of Conduit, such as the one that
// writes reply suggestions. It needs no MCP servers, and --bare is never used because it breaks subscription login.
func launchPolicyArguments() []string {
	return []string{
		"--setting-sources", settingSourcesArgument,
		"--strict-mcp-config",
		"--permission-mode", permissionModeArgument,
		"--settings", launchSettingsArgument,
		"--disallowedTools", disallowedToolsArgument,
	}
}

// launchArguments returns the argument vector after the executable. schema is
// passed only when native result enforcement was negotiated.
func launchArguments(nativeSessionID, model string, schema json.RawMessage) []string {
	return launchArgumentsWithMCP(nativeSessionID, model, schema, nil)
}

// launchArgumentsWithMCP builds the Claude launch vector. When mcpServers is
// empty it returns the exact legacy arguments so launchConfigHash and
// ProtectedPaths evidence remain byte-for-byte unchanged. When mcpServers is
// non-empty it injects --mcp-config (using the lease-owned 0600 config file,
// never inline secrets in argv), pre-approves only mcp__<name>__* tools via
// --allowedTools, and extends --settings denyRead/permissions.deny to hide the
// shared MCP runtime root from sibling sessions.
func launchArgumentsWithMCP(nativeSessionID, model string, schema json.RawMessage, mcpServers []provider.MCPServerConfig) []string {
	return launchArgumentsForSession(nativeSessionID, model, "", "", 0, schema, mcpServers, userMCP{}, true, false, "")
}

func launchArgumentsForSession(nativeSessionID, model, effort, speedMode string, contextWindowTokens int64, schema json.RawMessage, mcpServers []provider.MCPServerConfig, own userMCP, writable, asksPermission bool, workspacePath string) []string {
	args := launchProtocolArguments()
	args = append(args, "--session-id", nativeSessionID, "--model", model)
	if trimmedEffort := strings.TrimSpace(effort); trimmedEffort != "" && !strings.EqualFold(trimmedEffort, "default") {
		args = append(args, "--effort", trimmedEffort)
	}
	if contextWindowTokens >= 100_000 {
		args = append(args, "--autocompact", strconv.FormatInt(contextWindowTokens, 10))
	}
	if len(schema) != 0 {
		args = append(args, "--json-schema", string(schema))
	}
	normSpeed := strings.ToLower(strings.TrimSpace(speedMode))
	fastMode := normSpeed == "fast" || normSpeed == "ultrafast"
	inConduitDir := isInsideConduitStateDir(workspacePath)
	if writable && !asksPermission && len(mcpServers) == 0 && !inConduitDir && !fastMode {
		return append(args, launchPolicyArguments()...)
	}
	permMode := permissionModeArgument
	disallowedTools := disallowedToolsArgument
	settingsArg := launchSettingsWithMCP(mcpServers, own.rejected, writable, workspacePath, fastMode)
	if !writable {
		permMode = readOnlyPermissionMode(asksPermission)
		disallowedTools = readOnlyDisallowedToolsArgument
	}
	args = append(args, "--setting-sources", settingSourcesArgument)
	if !own.allowed {
		args = append(args, "--strict-mcp-config")
	}
	if asksPermission {
		disallowedTools = askDisallowedToolsArgument(writable)
		args = append(args, "--permission-prompt-tool", permissionPromptToolArgument)
	}
	var allowedTools []string
	if !writable {
		// Under --permission-mode dontAsk, Claude denies tools that are not
		// explicitly allowed. Pre-allow workspace read/search tools while
		// --disallowedTools and settings.permissions.deny keep write/bash/
		// ~/.conduit access strictly blocked.
		allowedTools = append(allowedTools, "Read", "Glob", "Grep", "LS")
	}
	if own.configFile != "" {
		args = append(args, "--mcp-config", own.configFile)
	}
	for _, srv := range mcpServers {
		if srv.ConfigFilePath != "" {
			args = append(args, "--mcp-config", srv.ConfigFilePath)
		}
		if srv.Name != "" {
			allowedTools = append(allowedTools, "mcp__"+srv.Name+"__*")
		}
	}
	if len(allowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(allowedTools, ","))
	}
	args = append(args,
		"--permission-mode", permMode,
		"--settings", settingsArg,
		"--disallowedTools", disallowedTools,
	)
	return args
}

// askDisallowedToolsArgument removes the tools that would ask for more than a
// yes or no, so claude does not try them. A read-only session also loses the
// tools that change something.
func askDisallowedToolsArgument(writable bool) string {
	tools := strings.Join(rules.InteractionTools, ",")
	if !writable {
		tools = readOnlyDisallowedToolsArgument + "," + tools
	}
	return tools
}

func readOnlyPermissionMode(asksPermission bool) string {
	if asksPermission {
		return readOnlyAskPermissionModeArgument
	}
	return readOnlyPermissionModeArgument
}

func isInsideConduitStateDir(workspacePath string) bool {
	trimmed := strings.TrimSpace(workspacePath)
	if trimmed == "" {
		return false
	}
	cleaned := filepath.Clean(trimmed)
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		conduitDir := filepath.Clean(filepath.Join(home, ".conduit"))
		if rel, rerr := filepath.Rel(conduitDir, cleaned); rerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	// Fallback when tests or custom HOME paths place .conduit elsewhere.
	slash := filepath.ToSlash(cleaned)
	return strings.Contains(slash, "/.conduit/")
}

func conduitStateTargetedDenyPermissions(workspacePath string) []string {
	denies := []string{
		"Read(~/.conduit/*.db*)",
		"Read(~/.conduit/*.yaml)",
		"Read(~/.conduit/*.yml)",
		"Read(~/.conduit/*.json)",
		"Read(~/.conduit/*.lock)",
		"Read(~/.conduit/*.sock)",
		"Read(~/.conduit/attachments/**)",
		"Read(~/.conduit/bots/**)",
		"Read(~/.conduit/browser-profiles/**)",
		"Read(~/.conduit/mcp/**)",
		"Read(~/.conduit/plugins/**)",
		"Read(~/.conduit/visuals/**)",
	}
	slash := filepath.ToSlash(filepath.Clean(strings.TrimSpace(workspacePath)))
	if !strings.Contains(slash, "/.conduit/home-workspace") {
		denies = append(denies, "Read(~/.conduit/home-workspace/**)")
	}
	return denies
}

// readRuleFor covers everything under dir. Claude compares Windows paths in their
// POSIX form, where C:\Users is //c/Users.
func readRuleFor(dir string) string {
	if drive, rest, ok := strings.Cut(dir, ":"); ok && len(drive) == 1 {
		dir = "//" + strings.ToLower(drive) + strings.ReplaceAll(rest, `\`, "/")
	}
	return "Read(" + dir + "/**)"
}

func launchSettingsWithMCP(mcpServers []provider.MCPServerConfig, rejectedProjectServers []string, writable bool, workspacePath string, fastMode bool) string {
	inConduitDir := isInsideConduitStateDir(workspacePath)
	if !writable && len(mcpServers) == 0 && !inConduitDir && !fastMode {
		return readOnlyLaunchSettingsArgument
	}
	denyRead := []string{"~/.conduit"}
	allowRead := []string{}
	var denyPerm []string
	if !writable {
		denyPerm = append(denyPerm, "Edit", "Write", "NotebookEdit", "Bash")
	}
	if inConduitDir {
		// Thread worktrees live under ~/.conduit/worktrees/<project>/<branch>.
		// Carve out ONLY this workspace in sandbox allowRead and protect every
		// sensitive Conduit state file/subdir explicitly so Claude's built-in
		// Read/Glob/Grep tools can inspect the worktree without accessing DBs,
		// daemon tokens, bot configs, or sibling MCP runtime files.
		allowRead = append(allowRead, filepath.Clean(workspacePath))
		denyPerm = append(denyPerm, conduitStateTargetedDenyPermissions(workspacePath)...)
	} else {
		denyPerm = append(denyPerm, "Read(~/.conduit/**)")
	}
	allowPerm := []string{}
	seenRoots := make(map[string]struct{})
	seenDirs := make(map[string]struct{})
	for _, srv := range mcpServers {
		if root := strings.TrimSpace(srv.RuntimeRoot); root != "" {
			if _, dup := seenRoots[root]; !dup {
				seenRoots[root] = struct{}{}
				denyRead = append(denyRead, root)
				denyPerm = append(denyPerm, readRuleFor(root))
			}
		}
		if dir := strings.TrimSpace(srv.SessionDir); dir != "" {
			if _, dup := seenDirs[dir]; !dup {
				seenDirs[dir] = struct{}{}
				allowRead = append(allowRead, dir)
				allowPerm = append(allowPerm, readRuleFor(dir))
			}
		}
	}
	fsSettings := map[string]any{
		"denyRead": denyRead,
	}
	if len(allowRead) > 0 {
		fsSettings["allowRead"] = allowRead
	}
	permSettings := map[string]any{
		"deny": denyPerm,
	}
	if len(allowPerm) > 0 {
		permSettings["allow"] = allowPerm
	}
	sandboxSettings := map[string]any{
		"enabled":                  true,
		"autoAllowBashIfSandboxed": writable,
		"filesystem":               fsSettings,
	}
	if writable {
		// Permit loopback port binding (e.g. PHPStan workers, local test
		// runners) inside the sandbox without opening external network access.
		sandboxSettings["network"] = map[string]any{
			"allowLocalBinding": true,
		}
	}
	payload := map[string]any{
		"sandbox":           sandboxSettings,
		"permissions":       permSettings,
		"autoMemoryEnabled": false,
	}
	if fastMode {
		payload["fastMode"] = true
	}
	if len(rejectedProjectServers) > 0 {
		payload["disabledMcpjsonServers"] = rejectedProjectServers
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		if !writable {
			return readOnlyLaunchSettingsArgument
		}
		return launchSettingsArgument
	}
	return string(encoded)
}

// launchConfigHash identifies the launch configuration evidence is bound to.
// It covers every fixed argument: the protocol flags, setting sources, strict
// MCP mode, permission mode, settings JSON and disallowed tools. It excludes
// per-session values (session id, model, JSON schema, workspace directory) and
// the child environment, whose sanitisation is separate from this policy.
func launchConfigHash() string {
	return launchConfigHashFor(false)
}

// launchConfigHashFor returns the legacy hash when mcpEnabled is false, and a
// distinct placeholder-normalized hash when MCP injection is enabled so
// ProtectedPaths stays honestly unverified until live MCP evidence is recorded.
func launchConfigHashFor(mcpEnabled bool) string {
	return launchConfigHashForSession(mcpEnabled, true, false)
}

func launchConfigHashForSession(mcpEnabled, writable, asksPermission bool) string {
	if writable && !mcpEnabled && !asksPermission {
		return hashLaunchArguments(append(launchProtocolArguments(), launchPolicyArguments()...))
	}
	permMode := permissionModeArgument
	disallowedTools := disallowedToolsArgument
	settingsPlaceholder := "<mcp-settings>"
	if !writable {
		permMode = readOnlyPermissionMode(asksPermission)
		disallowedTools = readOnlyDisallowedToolsArgument
		if !mcpEnabled {
			settingsPlaceholder = readOnlyLaunchSettingsArgument
		}
	}
	args := append(launchProtocolArguments(), "--setting-sources", settingSourcesArgument)
	if mcpEnabled {
		args = append(args, "<user-mcp-servers>")
	} else {
		args = append(args, "--strict-mcp-config")
	}
	if asksPermission {
		disallowedTools = askDisallowedToolsArgument(writable)
		args = append(args, "--permission-prompt-tool", permissionPromptToolArgument)
	}
	if mcpEnabled || !writable {
		if mcpEnabled {
			args = append(args, "--mcp-config", "<mcp-config>")
		}
		args = append(args, "--allowedTools", "<mcp-allowed-tools>")
	}
	args = append(args,
		"--permission-mode", permMode,
		"--settings", settingsPlaceholder,
		"--disallowedTools", disallowedTools,
	)
	return hashLaunchArguments(args)
}

// hashLaunchArguments length-prefixes each argument, so moving text between
// adjacent arguments changes the hash.
func hashLaunchArguments(args []string) string {
	digest := sha256.New()
	for _, arg := range args {
		fmt.Fprintf(digest, "%d:%s", len(arg), arg)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// strippedEnvironmentNames are removed from the child environment exactly;
// every name with a stripped prefix is removed as well. An API key or token
// would take precedence over the user's subscription login in `-p` mode, and
// Claude Code session variables would make the child join a foreign session.
var (
	strippedEnvironmentNames = []string{
		"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDECODE",
		"CLAUDE_EFFORT", "CLAUDE_PID", "CLAUDE_AGENT_SDK_VERSION",
	}
	strippedEnvironmentPrefixes = []string{"CLAUDE_CODE_"}
)

// strippedEnvironmentName reports whether name is removed. Windows treats
// environment names case-insensitively, so foldCase compares without case
// there; elsewhere names are case-sensitive and compared exactly.
func strippedEnvironmentName(name string, foldCase bool) bool {
	if foldCase {
		name = strings.ToUpper(name)
	}
	if slices.Contains(strippedEnvironmentNames, name) {
		return true
	}
	for _, prefix := range strippedEnvironmentPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// launchEnvironment returns the complete child environment: parent in order
// without the stripped variables. It is launched with Spec.ReplaceEnv, so a
// stripped variable is absent in the child rather than set to an empty value.
func launchEnvironment(parent []string) []string {
	return filterEnvironment(parent, runtime.GOOS == "windows")
}

// filterEnvironment removes stripped names and keeps every retained entry
// unchanged and in order. foldCase selects case-insensitive name matching.
func filterEnvironment(parent []string, foldCase bool) []string {
	result := make([]string, 0, len(parent))
	for _, entry := range parent {
		name, _, _ := strings.Cut(entry, "=")
		if !strippedEnvironmentName(name, foldCase) {
			result = append(result, entry)
		}
	}
	return result
}

// newUUID returns a random RFC 4122 version 4 UUID. It never substitutes a
// predictable fallback when the random source fails.
func newUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate native UUID: %w", err)
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}
