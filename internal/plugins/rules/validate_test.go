package rules

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func fullManifest() plugins.Manifest {
	return plugins.Manifest{
		SchemaVersion: 2, ID: "acme.database", Name: "Database", Version: "1.0.0",
		Homepage: "https://example.com", MinConduitVersion: "0.9.0",
		Execution:   plugins.LevelTrustedProcess,
		Permissions: []plugins.Permission{plugins.PermissionFilesRead, plugins.PermissionChatCompose},
		Backend: &plugins.BackendLayerSpec{
			Transport: plugins.TransportStdioJSONRPC, Command: "bin/server", Args: []string{"--port", "0"},
			Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
			CredentialProvider: "database", CredentialEnvVar: "DATABASE_SECRET",
			EnvPassthrough: []string{"PGHOST"}, MaxRestarts: 3,
			Methods: []plugins.MethodSpec{{Name: "db.query", Access: "read"}, {Name: "db.write", Access: "write"}},
			Connections: &plugins.ConnectionsSpec{AllowWriteToggle: true, Fields: []plugins.ConnectionField{
				{ID: "host", Label: "Host", Type: plugins.FieldText, Required: true, Default: "localhost"},
				{ID: "port", Label: "Port", Type: plugins.FieldNumber, Default: 5432.0},
				{ID: "tls", Label: "TLS", Type: plugins.FieldBoolean, Default: true},
				{ID: "kind", Label: "Kind", Type: plugins.FieldSelect, Options: []plugins.ConnectionOption{{Value: "pg", Label: "PostgreSQL"}}, Default: "pg"},
				{ID: "password", Label: "Password", Type: plugins.FieldSecret, Required: true},
			}},
		},
		Contributes: plugins.Contributions{
			Languages: []plugins.LanguageSpec{{
				ID: "zig", Name: "Zig", Extensions: []string{".zig"}, Grammar: "syntaxes/zig.tmLanguage.json", ScopeName: "source.zig",
				Comments: &plugins.CommentSpec{Line: "//", Block: []string{"/*", "*/"}}, Brackets: [][]string{{"{", "}"}},
			}},
			LanguageServers: []plugins.LanguageServerSpec{{LanguageID: "zig", Command: "zls", Extensions: []string{".zig"}, InstallHint: "brew install zls"}},
			Panels:          []plugins.PanelSpec{{ID: "main", Title: "Database", Icon: "database", Location: "center", Kind: "components", Entry: "panel.tsx"}},
			Renderers:       []plugins.RendererSpec{{ID: "model", Title: "3D model", Kind: "model3d", Extensions: []string{".glb"}, Binary: true, Entry: "viewer.html"}},
			Tools: []plugins.ToolSpec{
				{Name: "query", InputSchema: json.RawMessage(`{"type":"object"}`), Access: "read", Method: "db.query"},
				{Name: "write", Access: "write", Method: "db.write"},
			},
		},
	}
}

func TestValidateManifestAcceptsEverything(t *testing.T) {
	if err := ValidateManifest(fullManifest()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateManifestRejects(t *testing.T) {
	cases := map[string]struct {
		change func(*plugins.Manifest)
		want   string
	}{
		"old schema":             {func(m *plugins.Manifest) { m.SchemaVersion = 1 }, "schema_version"},
		"id":                     {func(m *plugins.Manifest) { m.ID = "../x" }, "plugin id"},
		"no name":                {func(m *plugins.Manifest) { m.Name = " " }, "name is required"},
		"long name":              {func(m *plugins.Manifest) { m.Name = strings.Repeat("a", 81) }, "too long"},
		"reversed name":          {func(m *plugins.Manifest) { m.Name = "ok\u202eko" }, "invisible"},
		"version":                {func(m *plugins.Manifest) { m.Version = "1" }, "version"},
		"minimum version":        {func(m *plugins.Manifest) { m.MinConduitVersion = "new" }, "min_conduit_version"},
		"homepage":               {func(m *plugins.Manifest) { m.Homepage = "javascript:alert(1)" }, "homepage"},
		"unknown level":          {func(m *plugins.Manifest) { m.Execution = "root" }, "execution level"},
		"level too low":          {func(m *plugins.Manifest) { m.Execution = plugins.LevelSandboxedUI }, "trusted-process"},
		"unknown permission":     {func(m *plugins.Manifest) { m.Permissions = []plugins.Permission{"files.write"} }, "unknown permission"},
		"permission twice":       {func(m *plugins.Manifest) { m.Permissions = append(m.Permissions, m.Permissions[0]) }, "duplicate permission"},
		"built-in transport":     {func(m *plugins.Manifest) { m.Backend.Transport = plugins.TransportBuiltin }, "part of Conduit"},
		"unknown transport":      {func(m *plugins.Manifest) { m.Backend.Transport = "http" }, "transport"},
		"no command":             {func(m *plugins.Manifest) { m.Backend.Command = "" }, "command"},
		"command outside":        {func(m *plugins.Manifest) { m.Backend.Command = "../server" }, "command"},
		"command outside win":    {func(m *plugins.Manifest) { m.Backend.Command = `bin\..\..\server` }, "command"},
		"hidden line in args":    {func(m *plugins.Manifest) { m.Backend.Args = []string{"a\nb"} }, "invisible"},
		"argument in .git":       {func(m *plugins.Manifest) { m.Backend.Args = []string{"--file=.GIT/hook.js"} }, ".git"},
		"too many args":          {func(m *plugins.Manifest) { m.Backend.Args = make([]string, 65) }, "args"},
		"secret from the host":   {func(m *plugins.Manifest) { m.Backend.EnvPassthrough = []string{"GITHUB_TOKEN"} }, "sensitive"},
		"credential variable":    {func(m *plugins.Manifest) { m.Backend.CredentialEnvVar = "a=b" }, "credential_env_var"},
		"credential provider":    {func(m *plugins.Manifest) { m.Backend.CredentialProvider = "a b" }, "credential_provider"},
		"restarts":               {func(m *plugins.Manifest) { m.Backend.MaxRestarts = 21 }, "max_restarts"},
		"health timeout":         {func(m *plugins.Manifest) { m.Backend.HealthTimeoutMS = -1 }, "health_timeout_ms"},
		"method access":          {func(m *plugins.Manifest) { m.Backend.Methods[0].Access = "" }, "access"},
		"method twice":           {func(m *plugins.Manifest) { m.Backend.Methods[1].Name = "db.query" }, "duplicate method"},
		"grammar outside":        {func(m *plugins.Manifest) { m.Contributes.Languages[0].Grammar = "../g.json" }, "stay in the plugin folder"},
		"grammar type":           {func(m *plugins.Manifest) { m.Contributes.Languages[0].Grammar = "g.plist" }, "must end in"},
		"language extension":     {func(m *plugins.Manifest) { m.Contributes.Languages[0].Extensions = []string{"zig"} }, "extension"},
		"language matches none":  {func(m *plugins.Manifest) { m.Contributes.Languages[0].Extensions = nil }, "needs extensions"},
		"filename with a folder": {func(m *plugins.Manifest) { m.Contributes.Languages[0].Filenames = []string{"a/b"} }, "filename"},
		"half a block comment":   {func(m *plugins.Manifest) { m.Contributes.Languages[0].Comments.Block = []string{"/*"} }, "block comment"},
		"half a bracket":         {func(m *plugins.Manifest) { m.Contributes.Languages[0].Brackets = [][]string{{"{"}} }, "bracket"},
		"panel entry windows":    {func(m *plugins.Manifest) { m.Contributes.Panels[0].Entry = `..\panel.tsx` }, "must use /"},
		"panel entry absolute":   {func(m *plugins.Manifest) { m.Contributes.Panels[0].Entry = "/panel.tsx" }, "stay in the plugin folder"},
		"panel entry in .git":    {func(m *plugins.Manifest) { m.Contributes.Panels[0].Entry = ".Git/panel.tsx" }, ".git"},
		"panel location":         {func(m *plugins.Manifest) { m.Contributes.Panels[0].Location = "top" }, "location"},
		"panel kind":             {func(m *plugins.Manifest) { m.Contributes.Panels[0].Kind = "native" }, "kind"},
		"html panel with code":   {func(m *plugins.Manifest) { m.Contributes.Panels[0].Kind = "html" }, "must end in"},
		"same view id":           {func(m *plugins.Manifest) { m.Contributes.Renderers[0].ID = "main" }, "duplicate panel or renderer"},
		"tool twice":             {func(m *plugins.Manifest) { m.Contributes.Tools[1].Name = "query" }, "duplicate tool"},
		"tool without method":    {func(m *plugins.Manifest) { m.Contributes.Tools[0].Method = "db.drop" }, "backend.methods"},
		"tool hides a write":     {func(m *plugins.Manifest) { m.Contributes.Tools[1].Access = "read" }, "only reads"},
		"tool schema":            {func(m *plugins.Manifest) { m.Contributes.Tools[0].InputSchema = json.RawMessage(`[]`) }, "JSON object"},
		"connections over MCP": {func(m *plugins.Manifest) {
			m.Backend.Transport, m.Contributes.Tools = plugins.TransportMCPStdio, nil
		}, "stdio_jsonrpc"},
		"tools of an MCP server":   {func(m *plugins.Manifest) { m.Backend.Transport, m.Backend.Connections = plugins.TransportMCPStdio, nil }, "lists its own tools"},
		"connection without field": {func(m *plugins.Manifest) { m.Backend.Connections.Fields = nil }, "1 to 32 fields"},
		"connection field id":      {func(m *plugins.Manifest) { m.Backend.Connections.Fields[0].ID = "Host Name" }, "field id"},
		"connection field twice":   {func(m *plugins.Manifest) { m.Backend.Connections.Fields[1].ID = "host" }, "duplicate connection field"},
		"connection field label":   {func(m *plugins.Manifest) { m.Backend.Connections.Fields[0].Label = "" }, "label"},
		"connection field type":    {func(m *plugins.Manifest) { m.Backend.Connections.Fields[0].Type = "file" }, "unknown type"},
		"select without options":   {func(m *plugins.Manifest) { m.Backend.Connections.Fields[3].Options = nil }, "only a select has options"},
		"text with options": {func(m *plugins.Manifest) {
			m.Backend.Connections.Fields[0].Options = m.Backend.Connections.Fields[3].Options
		}, "only a select has options"},
		"default of another type":    {func(m *plugins.Manifest) { m.Backend.Connections.Fields[1].Default = "5432" }, "must be a number"},
		"default not an option":      {func(m *plugins.Manifest) { m.Backend.Connections.Fields[3].Default = "mysql" }, "one of the options"},
		"secret in the manifest":     {func(m *plugins.Manifest) { m.Backend.Connections.Fields[4].Default = "hunter22" }, "a secret has no default"},
		"method of Conduit":          {func(m *plugins.Manifest) { m.Backend.Methods[0].Name = "connections.open" }, "belong to Conduit"},
		"credential of a connection": {func(m *plugins.Manifest) { m.Backend.CredentialProvider = "Plugin-Connection.abc" }, "reserved"},
		"data with permissions": {func(m *plugins.Manifest) {
			m.Execution, m.Backend = plugins.LevelData, nil
			m.Contributes = plugins.Contributions{Languages: m.Contributes.Languages}
		}, "cannot have permissions"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m := fullManifest()
			tc.change(&m)
			if err := ValidateManifest(m); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one about %q", err, tc.want)
			}
		})
	}
}

func TestDecideLevel(t *testing.T) {
	server := func(command string) plugins.Contributions {
		return plugins.Contributions{LanguageServers: []plugins.LanguageServerSpec{{Command: command}}}
	}
	backend := func(transport plugins.TransportKind, command string) *plugins.BackendLayerSpec {
		return &plugins.BackendLayerSpec{Transport: transport, Command: command}
	}
	for name, tc := range map[string]struct {
		manifest plugins.Manifest
		want     plugins.ExecutionLevel
	}{
		"language":                 {plugins.Manifest{Contributes: plugins.Contributions{Languages: []plugins.LanguageSpec{{}}}}, plugins.LevelData},
		"language server":          {plugins.Manifest{Contributes: server("zls")}, plugins.LevelDeclarative},
		"language server path":     {plugins.Manifest{Contributes: server("bin/zls")}, plugins.LevelTrustedProcess},
		"mcp program":              {plugins.Manifest{Backend: backend(plugins.TransportMCPStdio, "github-mcp-server")}, plugins.LevelDeclarative},
		"mcp package":              {plugins.Manifest{Backend: backend(plugins.TransportMCPStdio, "npx")}, plugins.LevelTrustedProcess},
		"server in an interpreter": {plugins.Manifest{Contributes: server("python3.13")}, plugins.LevelTrustedProcess},
		"mcp file":                 {plugins.Manifest{Backend: backend(plugins.TransportMCPStdio, "./server")}, plugins.LevelTrustedProcess},
		"mcp windows file":         {plugins.Manifest{Backend: backend(plugins.TransportMCPStdio, `bin\server.exe`)}, plugins.LevelTrustedProcess},
		"json-rpc program":         {plugins.Manifest{Backend: backend(plugins.TransportStdioJSONRPC, "node")}, plugins.LevelTrustedProcess},
		"panel":                    {plugins.Manifest{Contributes: plugins.Contributions{Panels: []plugins.PanelSpec{{}}}}, plugins.LevelSandboxedUI},
		"renderer":                 {plugins.Manifest{Contributes: plugins.Contributions{Renderers: []plugins.RendererSpec{{}}}}, plugins.LevelSandboxedUI},
	} {
		t.Run(name, func(t *testing.T) {
			tc.manifest.Execution = tc.want
			if got := DecideLevel(tc.manifest); got.Kind != LevelEnough || got.Required != tc.want {
				t.Fatalf("decision = %+v, want %s", got, tc.want)
			}
			tc.manifest.Execution = plugins.LevelTrustedProcess
			if got := DecideLevel(tc.manifest); got.Kind != LevelEnough {
				t.Fatalf("a higher level was refused: %+v", got)
			}
		})
	}
}

func TestDecideProgram(t *testing.T) {
	for line, want := range map[string]ProgramKind{
		"gopls":                             ProgramInstalled,
		"zls":                               ProgramInstalled,
		"gleam lsp":                         ProgramInstalled,
		"rust-analyzer":                     ProgramInstalled,
		"typescript-language-server":        ProgramInstalled,
		"pyright-langserver --stdio":        ProgramInstalled,
		"nodemon":                           ProgramInstalled,
		"node server.mjs":                   ProgramRunsCode,
		"NODE.EXE server.mjs":               ProgramRunsCode,
		"node. server.mjs":                  ProgramRunsCode,
		"nodejs server.mjs":                 ProgramRunsCode,
		"python -m server":                  ProgramRunsCode,
		"python3.13 server.py":              ProgramRunsCode,
		"python3.13t.exe server.py":         ProgramRunsCode,
		"pwsh -File server.ps1":             ProgramRunsCode,
		"/bin/sh -c ./server":               ProgramRunsCode,
		"env node server.mjs":               ProgramRunsCode,
		"java -jar server.jar":              ProgramRunsCode,
		"dotnet server.dll":                 ProgramRunsCode,
		"cargo r":                           ProgramRunsCode,
		"bun server.ts":                     ProgramRunsCode,
		"bun x server":                      ProgramDownloadsCode,
		"go run example.com/server@latest":  ProgramDownloadsCode,
		"deno run jsr:@acme/server":         ProgramDownloadsCode,
		"npx -y server@latest":              ProgramDownloadsCode,
		"npx.cmd -y server":                 ProgramDownloadsCode,
		"uvx server":                        ProgramDownloadsCode,
		"docker run -i server":              ProgramDownloadsCode,
		"cmd /c npx -y server":              ProgramDownloadsCode,
		`C:\nodejs\npx.cmd -y server`:       ProgramDownloadsCode,
		"env A=1 /usr/local/bin/npx server": ProgramDownloadsCode,
	} {
		words := strings.Fields(line)
		if got := DecideProgram(words[0], words[1:]); got.Kind != want || got.Reason == "" {
			t.Errorf("%s: %+v, want %s", line, got, want)
		}
	}
	if got := DecideProgram("sh", []string{"-c", "cd x;npx -y server"}); got.Kind != ProgramDownloadsCode {
		t.Errorf("a package runner in a script: %+v", got)
	}
	access := DescribeAccess(plugins.Manifest{Backend: &plugins.BackendLayerSpec{Transport: plugins.TransportMCPStdio, Command: "npx"},
		Contributes: plugins.Contributions{LanguageServers: []plugins.LanguageServerSpec{{Command: "zls"}, {Command: "uvx"}}}})
	if p := access.Processes; !p[0].DownloadsCode || p[1].DownloadsCode || !p[2].DownloadsCode {
		t.Errorf("the summary does not say what downloads: %+v", p)
	}
}

func TestClassifyCommand(t *testing.T) {
	for command, want := range map[string]CommandDecision{
		"node":               {Kind: CommandOnPath},
		"./server":           {Kind: CommandInPlugin, File: "server"},
		"bin/server":         {Kind: CommandInPlugin, File: "bin/server"},
		`bin\server.exe`:     {Kind: CommandInPlugin, File: "bin/server.exe"},
		"/usr/bin/node":      {Kind: CommandAbsolute},
		`C:\tools\node.exe`:  {Kind: CommandAbsolute},
		"C:node.exe":         {Kind: CommandInvalid},
		`\node.exe`:          {Kind: CommandInvalid},
		`\\host\share\x.exe`: {Kind: CommandInvalid},
		"//host/share/x":     {Kind: CommandInvalid},
		"bin/../../server":   {Kind: CommandInvalid},
		"..":                 {Kind: CommandInvalid},
		"./":                 {Kind: CommandInvalid},
		".git/hooks/x":       {Kind: CommandInvalid},
		"GIT~1/hooks/x":      {Kind: CommandInvalid},
		".git./hooks/x":      {Kind: CommandInvalid},
		" node":              {Kind: CommandInvalid},
		"no\u200bde":         {Kind: CommandInvalid},
		"":                   {Kind: CommandInvalid},
	} {
		if got := ClassifyCommand(command); got.Kind != want.Kind || got.File != want.File {
			t.Errorf("ClassifyCommand(%q) = %+v, want %+v", command, got, want)
		}
	}
}

func TestDecideConduitVersion(t *testing.T) {
	for _, tc := range []struct {
		minimum, current string
		development      bool
		want             VersionKind
	}{
		{"", "0.1.0", false, VersionSupported},
		{"0.9.0", "0.9.0", false, VersionSupported},
		{"0.9.0", "0.10.0", false, VersionSupported},
		{"0.10.0", "0.9.9", false, VersionTooOld},
		{"1.0.0", "1.0.0-rc.1", false, VersionTooOld},
		{"1.0.0-rc.2", "1.0.0-rc.10", false, VersionSupported},
		{"99.0.0", "0.0.0-dev+abc", true, VersionSupported},
		{"0.1.0", "custom", false, VersionTooOld},
	} {
		if got := DecideConduitVersion(tc.minimum, tc.current, tc.development); got.Kind != tc.want {
			t.Errorf("minimum %q on %q: %+v, want %s", tc.minimum, tc.current, got, tc.want)
		}
	}
}

func TestCommandLineShowsArgumentsApart(t *testing.T) {
	if got := CommandLine("sh", []string{"-c", `echo "a b"`, ""}); got != `sh -c "echo \"a b\"" ""` {
		t.Fatalf("command line = %s", got)
	}
}
