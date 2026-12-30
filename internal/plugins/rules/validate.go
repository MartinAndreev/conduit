package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/semver"
)

const (
	maxNameLength        = 80
	maxDescriptionLength = 4000
	maxArgs              = 64
	maxArgLength         = 4096
	maxEnvPassthrough    = 32
	maxMethods           = 128
	maxLanguages         = 64
	maxLanguageServers   = 32
	maxPanels            = 16
	maxRenderers         = 16
	maxTools             = 64
	maxExtensions        = 64
	maxBrackets          = 32
	maxInputSchemaBytes  = 32 << 10
	maxHealthTimeoutMS   = 60_000
	maxMethodTimeoutMS   = 600_000
)

var (
	pluginIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	contributionRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	languageIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+#.-]{0,63}$`)
	toolNameRe     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	methodNameRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_./-]{0,127}$`)
	providerIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	iconRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	extensionRe    = regexp.MustCompile(`^\.[A-Za-z0-9_+#-][A-Za-z0-9_+#.-]{0,31}$`)
	scopeNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+.-]{0,127}$`)
	envVarRe       = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{1,63}$`)

	validCapabilities = []plugins.ProviderCapability{plugins.CapabilityPM, plugins.CapabilityGitHost}
	panelPermissions  = []plugins.Permission{plugins.PermissionFilesRead, plugins.PermissionClipboardWrite, plugins.PermissionChatCompose}
	validAccessModes  = []plugins.AccessMode{plugins.AccessRead, plugins.AccessWrite}

	grammarExtensions   = []string{".json"}
	htmlExtensions      = []string{".html", ".htm"}
	componentExtensions = []string{".tsx", ".ts", ".jsx", ".js", ".mjs"}
)

// ValidateManifest checks a schema version 2 manifest without its files.
func ValidateManifest(m plugins.Manifest) error {
	if m.SchemaVersion != plugins.CurrentManifestSchemaVersion {
		return fmt.Errorf("unsupported plugin schema_version %d (expected %d)", m.SchemaVersion, plugins.CurrentManifestSchemaVersion)
	}
	if err := validateIdentity(m); err != nil {
		return err
	}
	if m.Execution.Rank() < 0 {
		return fmt.Errorf("unknown execution level %q", m.Execution)
	}
	if err := validateBackend(m); err != nil {
		return fmt.Errorf("backend: %w", err)
	}
	if err := validateContributions(m); err != nil {
		return fmt.Errorf("contributes: %w", err)
	}
	if err := validatePermissions(m); err != nil {
		return err
	}
	if err := validateListening(m); err != nil {
		return err
	}
	if decision := DecideLevel(m); decision.Kind != LevelEnough {
		return errors.New(decision.Reason)
	}
	return nil
}

func validateIdentity(m plugins.Manifest) error {
	if !pluginIDRe.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q: must match %s", m.ID, pluginIDRe.String())
	}
	if err := requireLabel("plugin name", m.Name); err != nil {
		return err
	}
	if !semver.Valid(m.Version) || len(m.Version) > maxNameLength {
		return fmt.Errorf("invalid plugin version %q: must be semver (e.g. 1.0.0)", m.Version)
	}
	if m.MinConduitVersion != "" && !semver.Valid(m.MinConduitVersion) {
		return fmt.Errorf("invalid min_conduit_version %q: must be semver (e.g. 1.0.0)", m.MinConduitVersion)
	}
	if !isPlainText(m.Description) || utf8.RuneCountInString(m.Description) > maxDescriptionLength {
		return errors.New("plugin description is too long or has invisible characters")
	}
	if !isPlainLine(m.Author) || utf8.RuneCountInString(m.Author) > maxNameLength {
		return errors.New("plugin author is too long or has invisible characters")
	}
	if m.Homepage != "" {
		parsed, err := url.Parse(m.Homepage)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || len(m.Homepage) > maxPathLength {
			return fmt.Errorf("invalid homepage %q: must be an http or https address", m.Homepage)
		}
	}
	return nil
}

func validatePermissions(m plugins.Manifest) error {
	if err := requireUnique("permission", m.Permissions, func(p plugins.Permission) string { return string(p) }); err != nil {
		return err
	}
	for _, permission := range m.Permissions {
		if !slices.Contains(panelPermissions, permission) && !slices.Contains(processPermissions, permission) {
			return fmt.Errorf("unknown permission %q", permission)
		}
	}
	if len(m.Permissions) > 0 && m.Execution == plugins.LevelData {
		return errors.New("a plugin with execution \"data\" is never asked about, so it cannot have permissions")
	}
	return nil
}

func validateBackend(m plugins.Manifest) error {
	b := m.Backend
	if b == nil {
		return nil
	}
	switch b.Transport {
	case plugins.TransportStdioJSONRPC, plugins.TransportMCPStdio:
		if err := validateCommand(b.Command, b.Args); err != nil {
			return err
		}
	case plugins.TransportBuiltin:
		if !m.Builtin {
			return errors.New("transport \"builtin\" is only for plugins that are part of Conduit")
		}
	default:
		return fmt.Errorf("unsupported backend transport %q", b.Transport)
	}
	if err := validateStart(b); err != nil {
		return err
	}
	if err := requireUnique("capability", b.Capabilities, func(c plugins.ProviderCapability) string { return string(c) }); err != nil {
		return err
	}
	for _, capName := range b.Capabilities {
		if !slices.Contains(validCapabilities, capName) {
			return fmt.Errorf("unsupported provider capability %q", capName)
		}
	}
	if b.CredentialProvider != "" && !providerIDRe.MatchString(b.CredentialProvider) {
		return fmt.Errorf("invalid credential_provider %q", b.CredentialProvider)
	}
	if strings.HasPrefix(strings.ToLower(b.CredentialProvider), ConnectionSecretPrefix) {
		return fmt.Errorf("credential_provider %q is reserved for connections", b.CredentialProvider)
	}
	if b.CredentialEnvVar != "" && !envVarRe.MatchString(b.CredentialEnvVar) {
		return fmt.Errorf("invalid credential_env_var %q", b.CredentialEnvVar)
	}
	if err := validateEnvPassthrough(b.EnvPassthrough); err != nil {
		return err
	}
	if b.HealthTimeoutMS < 0 || b.HealthTimeoutMS > maxHealthTimeoutMS {
		return fmt.Errorf("health_timeout_ms %d out of bounds (0..%d)", b.HealthTimeoutMS, maxHealthTimeoutMS)
	}
	if b.MaxRestarts < 0 || b.MaxRestarts > 20 {
		return fmt.Errorf("max_restarts %d out of bounds (0..20)", b.MaxRestarts)
	}
	if err := validateMethods(b.Methods); err != nil {
		return err
	}
	return validateConnections(b)
}

func validateEnvPassthrough(keys []string) error {
	if len(keys) > maxEnvPassthrough {
		return fmt.Errorf("more than %d env_passthrough keys", maxEnvPassthrough)
	}
	for _, key := range keys {
		if !envVarRe.MatchString(key) {
			return fmt.Errorf("invalid env_passthrough key %q", key)
		}
		if IsSecretVariable(key) {
			return fmt.Errorf("env_passthrough must not forward sensitive host variable %q (use OS Keychain credential_provider instead)", key)
		}
	}
	return nil
}

// IsSecretVariable reports whether an environment variable looks like it holds
// a secret, so that no plugin gets it.
func IsSecretVariable(name string) bool {
	upper := strings.ToUpper(name)
	return slices.ContainsFunc([]string{"SECRET", "TOKEN", "PASSWORD", "KEY"}, func(word string) bool {
		return strings.Contains(upper, word)
	})
}

func validateMethods(methods []plugins.MethodSpec) error {
	if len(methods) > maxMethods {
		return fmt.Errorf("more than %d methods", maxMethods)
	}
	for _, method := range methods {
		if !methodNameRe.MatchString(method.Name) {
			return fmt.Errorf("invalid method name %q", method.Name)
		}
		for _, reserved := range reservedMethodPrefixes {
			if strings.HasPrefix(method.Name, reserved) {
				return fmt.Errorf("method %q: names that start with %q belong to Conduit", method.Name, reserved)
			}
		}
		if !slices.Contains(validAccessModes, method.Access) {
			return fmt.Errorf("method %q needs access \"read\" or \"write\"", method.Name)
		}
		if method.TimeoutMS < 0 || method.TimeoutMS > maxMethodTimeoutMS {
			return fmt.Errorf("method %q timeout_ms %d out of bounds (0..%d)", method.Name, method.TimeoutMS, maxMethodTimeoutMS)
		}
	}
	return requireUnique("method", methods, func(m plugins.MethodSpec) string { return m.Name })
}

func validateContributions(m plugins.Manifest) error {
	c := m.Contributes
	for _, check := range []func() error{
		func() error { return validateLanguages(c.Languages) },
		func() error { return validateLanguageServers(c.LanguageServers) },
		func() error { return validatePanels(c.Panels) },
		func() error { return validateRenderers(c.Renderers) },
		func() error { return validateTools(c.Tools, m.Backend) },
	} {
		if err := check(); err != nil {
			return err
		}
	}
	views := make([]string, 0, len(c.Panels)+len(c.Renderers))
	for _, panel := range c.Panels {
		views = append(views, panel.ID)
	}
	for _, renderer := range c.Renderers {
		views = append(views, renderer.ID)
	}
	return requireUnique("panel or renderer", views, func(id string) string { return id })
}

func validateLanguages(languages []plugins.LanguageSpec) error {
	if len(languages) > maxLanguages {
		return fmt.Errorf("more than %d languages", maxLanguages)
	}
	for _, language := range languages {
		if !languageIDRe.MatchString(language.ID) {
			return fmt.Errorf("invalid language id %q", language.ID)
		}
		label := fmt.Sprintf("language %q", language.ID)
		if err := requireLabel(label+" name", language.Name); err != nil {
			return err
		}
		if len(language.Extensions)+len(language.Filenames) == 0 {
			return fmt.Errorf("%s needs extensions or filenames", label)
		}
		if err := validateFileMatch(label, language.Extensions, language.Filenames); err != nil {
			return err
		}
		if err := validateEntry(label+" grammar", language.Grammar, grammarExtensions); err != nil {
			return err
		}
		if !scopeNameRe.MatchString(language.ScopeName) {
			return fmt.Errorf("%s has invalid scope_name %q", label, language.ScopeName)
		}
		if err := validateMarkers(label, language); err != nil {
			return err
		}
	}
	return requireUnique("language", languages, func(l plugins.LanguageSpec) string { return l.ID })
}

func validateMarkers(label string, language plugins.LanguageSpec) error {
	isMarker := func(s string) bool { return s != "" && len(s) <= 16 && isPlainLine(s) }
	if comments := language.Comments; comments != nil {
		if comments.Line != "" && !isMarker(comments.Line) {
			return fmt.Errorf("%s has an invalid line comment", label)
		}
		if comments.Block != nil && (len(comments.Block) != 2 || !isMarker(comments.Block[0]) || !isMarker(comments.Block[1])) {
			return fmt.Errorf("%s needs a start and an end for its block comment", label)
		}
	}
	if len(language.Brackets) > maxBrackets {
		return fmt.Errorf("%s has more than %d bracket pairs", label, maxBrackets)
	}
	for _, pair := range language.Brackets {
		if len(pair) != 2 || !isMarker(pair[0]) || !isMarker(pair[1]) {
			return fmt.Errorf("%s has an invalid bracket pair", label)
		}
	}
	return nil
}

func validateLanguageServers(servers []plugins.LanguageServerSpec) error {
	if len(servers) > maxLanguageServers {
		return fmt.Errorf("more than %d language servers", maxLanguageServers)
	}
	for _, server := range servers {
		if !languageIDRe.MatchString(server.LanguageID) {
			return fmt.Errorf("language server has invalid language_id %q", server.LanguageID)
		}
		label := fmt.Sprintf("language server %q", server.LanguageID)
		if err := validateCommand(server.Command, server.Args); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if err := validateFileMatch(label, server.Extensions, server.Filenames); err != nil {
			return err
		}
		if !isPlainLine(server.InstallHint) || len(server.InstallHint) > maxPathLength {
			return fmt.Errorf("%s has an invalid install_hint", label)
		}
	}
	return requireUnique("language server", servers, func(s plugins.LanguageServerSpec) string {
		return s.LanguageID + " " + CommandLine(s.Command, s.Args)
	})
}

func validatePanels(panels []plugins.PanelSpec) error {
	if len(panels) > maxPanels {
		return fmt.Errorf("more than %d panels", maxPanels)
	}
	for _, panel := range panels {
		if !contributionRe.MatchString(panel.ID) {
			return fmt.Errorf("invalid panel id %q", panel.ID)
		}
		label := fmt.Sprintf("panel %q", panel.ID)
		if err := requireLabel(label+" title", panel.Title); err != nil {
			return err
		}
		if panel.Icon != "" && !iconRe.MatchString(panel.Icon) {
			return fmt.Errorf("%s has invalid icon %q", label, panel.Icon)
		}
		if panel.Location != plugins.PanelCenter && panel.Location != plugins.PanelRight {
			return fmt.Errorf("%s needs location \"center\" or \"right\"", label)
		}
		extensions := componentExtensions
		switch panel.Kind {
		case plugins.PanelComponents:
		case plugins.PanelHTML:
			extensions = htmlExtensions
		default:
			return fmt.Errorf("%s needs kind \"components\" or \"html\"", label)
		}
		if err := validateEntry(label+" entry", panel.Entry, extensions); err != nil {
			return err
		}
	}
	return nil
}

func validateRenderers(renderers []plugins.RendererSpec) error {
	if len(renderers) > maxRenderers {
		return fmt.Errorf("more than %d renderers", maxRenderers)
	}
	for _, renderer := range renderers {
		if !contributionRe.MatchString(renderer.ID) {
			return fmt.Errorf("invalid renderer id %q", renderer.ID)
		}
		label := fmt.Sprintf("renderer %q", renderer.ID)
		if err := requireLabel(label+" title", renderer.Title); err != nil {
			return err
		}
		if !contributionRe.MatchString(renderer.Kind) {
			return fmt.Errorf("%s has invalid kind %q", label, renderer.Kind)
		}
		if err := validateFileMatch(label, renderer.Extensions, nil); err != nil {
			return err
		}
		if err := validateEntry(label+" entry", renderer.Entry, htmlExtensions); err != nil {
			return err
		}
	}
	return nil
}

func validateTools(tools []plugins.ToolSpec, backend *plugins.BackendLayerSpec) error {
	if len(tools) > maxTools {
		return fmt.Errorf("more than %d tools", maxTools)
	}
	if len(tools) > 0 && backend != nil && backend.Transport == plugins.TransportMCPStdio {
		return errors.New("an MCP server lists its own tools, so tools must be empty with transport \"mcp_stdio\"")
	}
	methods := map[string]plugins.AccessMode{}
	if backend != nil {
		for _, method := range backend.Methods {
			methods[method.Name] = method.Access
		}
	}
	for _, tool := range tools {
		if !toolNameRe.MatchString(tool.Name) {
			return fmt.Errorf("invalid tool name %q", tool.Name)
		}
		label := fmt.Sprintf("tool %q", tool.Name)
		if !isPlainText(tool.Description) || utf8.RuneCountInString(tool.Description) > maxDescriptionLength {
			return fmt.Errorf("%s has a description that is too long or has invisible characters", label)
		}
		if !slices.Contains(validAccessModes, tool.Access) {
			return fmt.Errorf("%s needs access \"read\" or \"write\"", label)
		}
		methodAccess, known := methods[tool.Method]
		if !known {
			return fmt.Errorf("%s calls method %q, which is not in backend.methods", label, tool.Method)
		}
		if tool.Access == plugins.AccessRead && methodAccess == plugins.AccessWrite {
			return fmt.Errorf("%s says it only reads, but method %q writes", label, tool.Method)
		}
		if len(tool.InputSchema) > maxInputSchemaBytes {
			return fmt.Errorf("%s has an input_schema over %d bytes", label, maxInputSchemaBytes)
		}
		var schema map[string]any
		if len(tool.InputSchema) > 0 && (json.Unmarshal(tool.InputSchema, &schema) != nil || schema == nil) {
			return fmt.Errorf("%s input_schema must be a JSON object", label)
		}
	}
	return requireUnique("tool", tools, func(t plugins.ToolSpec) string { return t.Name })
}

func validateCommand(command string, args []string) error {
	if decision := ClassifyCommand(command); decision.Kind == CommandInvalid {
		return fmt.Errorf("command %q: %s", command, decision.Reason)
	}
	if len(args) > maxArgs {
		return fmt.Errorf("more than %d args", maxArgs)
	}
	for _, arg := range args {
		if len(arg) > maxArgLength || !isPlainLine(arg) {
			return fmt.Errorf("argument %q is too long or has invisible characters", arg)
		}
		if pointsIntoGitFolder(arg) {
			return fmt.Errorf("argument %q must not point into .git", arg)
		}
	}
	return nil
}

func pointsIntoGitFolder(arg string) bool {
	segments := strings.FieldsFunc(arg, func(r rune) bool { return strings.ContainsRune(`/\=:`, r) })
	for i, segment := range segments {
		if IsGitFolderName(segment) && i < len(segments)-1 {
			return true
		}
	}
	return false
}

func validateEntry(label, entry string, extensions []string) error {
	if reason := unsafePathReason(entry); reason != "" {
		return fmt.Errorf("%s %q: %s", label, entry, reason)
	}
	if !slices.Contains(extensions, strings.ToLower(path.Ext(entry))) {
		return fmt.Errorf("%s %q must end in %s", label, entry, strings.Join(extensions, ", "))
	}
	return nil
}

func validateFileMatch(label string, extensions, filenames []string) error {
	if len(extensions) > maxExtensions || len(filenames) > maxExtensions {
		return fmt.Errorf("%s has more than %d extensions or filenames", label, maxExtensions)
	}
	for _, extension := range extensions {
		if !extensionRe.MatchString(extension) {
			return fmt.Errorf("%s has invalid extension %q", label, extension)
		}
	}
	for _, name := range filenames {
		if name == "" || name == "." || name == ".." || len(name) > 128 || strings.ContainsAny(name, `/\`) || !isPlainLine(name) {
			return fmt.Errorf("%s has invalid filename %q", label, name)
		}
	}
	return nil
}

func requireLabel(what, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", what)
	}
	if !isPlainLine(value) || utf8.RuneCountInString(value) > maxNameLength {
		return fmt.Errorf("%s is too long or has invisible characters", what)
	}
	return nil
}

func requireUnique[T any](what string, items []T, key func(T) string) error {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		k := key(item)
		if seen[k] {
			return fmt.Errorf("duplicate %s %q", what, k)
		}
		seen[k] = true
	}
	return nil
}

// isPlainLine accepts text that a person sees exactly as it is: no control
// characters, no line breaks and nothing that reorders or hides characters.
func isPlainLine(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// isPlainText also accepts line breaks and the joiners some scripts need.
func isPlainText(s string) bool {
	return isPlainLine(strings.NewReplacer("\n", "", "\r", "", "\t", "", "\u200c", "", "\u200d", "").Replace(s))
}
