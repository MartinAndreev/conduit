// Package panelbundle turns the source files of a plugin panel into the page
// that Conduit shows. It reads only files of the plugin, never writes to disk
// and never runs code of the plugin.
package panelbundle

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	maxSourceBytes  = 5 << 20
	maxSourcesBytes = 20 << 20
	maxSources      = 1000
	maxOutputBytes  = 8 << 20
	maxProblems     = 50

	pluginNamespace  = "plugin"
	conduitNamespace = "conduit"

	authorModule = "@conduit/plugin"
	jsxModule    = "@conduit/plugin/jsx-runtime"
	htmlModule   = "@conduit/plugin/html"
)

//go:embed runtime/*.ts
var runtimeFiles embed.FS

// Files are the files of one plugin. Names use forward slashes.
type Files interface {
	// Resolve follows links and returns the name of the real file.
	Resolve(name string) (string, bool)
	Read(name string, limit int64) ([]byte, error)
}

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Problem is a mistake in the source of a plugin. Line and Column count from 1
// and are 0 when the problem is about the whole file.
type Problem struct {
	Severity Severity `json:"severity"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Message  string   `json:"message"`
	Source   string   `json:"source,omitempty"`
}

func (p Problem) String() string {
	switch {
	case p.File == "":
		return p.Message
	case p.Line == 0:
		return p.File + ": " + p.Message
	}
	return fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Column, p.Message)
}

// Bundle is the code of a panel, or the problems that prevented it.
type Bundle struct {
	Code      []byte
	SourceMap []byte
	Problems  []Problem
	// Stale is set when files changed after the plugin was checked.
	Stale bool
}

// Failed reports whether there is no code to run.
func (b Bundle) Failed() bool { return hasError(b.Problems) }

func hasError(problems []Problem) bool {
	return slices.ContainsFunc(problems, func(p Problem) bool { return p.Severity == SeverityError })
}

// Build bundles the entry of a `components` panel with everything it imports.
func Build(files Files, entry string) Bundle {
	resolver := &resolver{files: files, entry: entry, startup: fmt.Sprintf(
		"import { start } from 'conduit:runtime/worker.ts';\nimport %s;\nstart();\n", quoteJS("./"+entry))}
	return resolver.build("conduit:startup")
}

type resolver struct {
	files   Files
	entry   string
	startup string
	// inPage follows the rules of a browser that loads modules one by one.
	inPage bool

	sources atomic.Int64
	bytes   atomic.Int64
	stale   atomic.Bool
}

func (r *resolver) build(entry string) Bundle {
	format := api.FormatIIFE
	if r.inPage {
		format = api.FormatESModule
	}
	result := api.Build(api.BuildOptions{
		EntryPoints:     []string{entry},
		Outfile:         "panel.js",
		Bundle:          true,
		Write:           false,
		LogLevel:        api.LogLevelSilent,
		LogLimit:        maxProblems,
		Format:          format,
		Platform:        api.PlatformBrowser,
		Target:          api.ES2022,
		Charset:         api.CharsetUTF8,
		LegalComments:   api.LegalCommentsNone,
		JSX:             api.JSXAutomatic,
		JSXImportSource: authorModule,
		KeepNames:       true,
		Sourcemap:       api.SourceMapExternal,
		SourcesContent:  api.SourcesContentExclude,
		TsconfigRaw:     "{}",
		Plugins:         []api.Plugin{{Name: "conduit", Setup: r.setup}},
	})
	out := Bundle{
		Problems: append(problemsOf(result.Errors, SeverityError), problemsOf(result.Warnings, SeverityWarning)...),
		Stale:    r.stale.Load(),
	}
	if len(result.Errors) > 0 {
		return out
	}
	for _, file := range result.OutputFiles {
		if strings.HasSuffix(file.Path, ".map") {
			out.SourceMap = cleanSourceMap(file.Contents)
		} else {
			out.Code = file.Contents
		}
	}
	if len(out.Code)+len(out.SourceMap) > maxOutputBytes {
		out.Code, out.SourceMap = nil, nil
		out.Problems = append(out.Problems, Problem{Severity: SeverityError, File: r.entry, Message: fmt.Sprintf("the panel is over %d MB with everything it imports", maxOutputBytes>>20)})
	}
	return out
}

// setup answers every import and every load, so esbuild itself never looks at
// the disk: no tsconfig.json, package.json or node_modules is ever read.
func (r *resolver) setup(build api.PluginBuild) {
	build.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
		name, namespace, err := r.resolve(args)
		if err != nil {
			return api.OnResolveResult{Errors: []api.Message{{Text: err.Error()}}}, nil
		}
		return api.OnResolveResult{Path: name, Namespace: namespace}, nil
	})
	build.OnLoad(api.OnLoadOptions{Filter: ".*"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
		source, err := r.load(args)
		if err != nil {
			return api.OnLoadResult{Errors: []api.Message{{Text: err.Error(), Location: &api.Location{File: args.Path, Namespace: args.Namespace}}}}, nil
		}
		return api.OnLoadResult{Contents: &source, Loader: loaders[path.Ext(args.Path)]}, nil
	})
}

var loaders = map[string]api.Loader{
	".ts": api.LoaderTS, ".tsx": api.LoaderTSX, ".js": api.LoaderJSX, ".jsx": api.LoaderJSX, ".mjs": api.LoaderJS, ".json": api.LoaderJSON,
}

func (r *resolver) resolve(args api.OnResolveArgs) (name, namespace string, err error) {
	if args.Namespace == conduitNamespace || args.Kind == api.ResolveEntryPoint {
		name, namespace = resolveInternal(args)
		if namespace != "" {
			return name, namespace, nil
		}
	}
	switch {
	case args.Path == htmlModule && !r.inPage, args.Path == authorModule && r.inPage:
		return "", "", fmt.Errorf("%q is for the other kind of panel; use %q here", args.Path, map[bool]string{true: htmlModule, false: authorModule}[r.inPage])
	case args.Path == htmlModule:
		return "runtime/html.ts", conduitNamespace, nil
	case !r.inPage && (args.Path == authorModule || args.Path == jsxModule):
		return args.Path, conduitNamespace, nil
	case strings.HasPrefix(args.Path, "./"), strings.HasPrefix(args.Path, "../"), args.Path == ".", args.Path == "..":
		name, err = r.resolveFile(args)
		return name, pluginNamespace, err
	case strings.HasPrefix(args.Path, "/"), strings.Contains(args.Path, ":"), strings.Contains(args.Path, `\`):
		return "", "", fmt.Errorf("cannot import %q: use a relative path to a file of the plugin", args.Path)
	}
	return "", "", fmt.Errorf("cannot import the package %q: a panel can use only %q and files of its own folder", args.Path, r.ownModule())
}

func (r *resolver) ownModule() string {
	if r.inPage {
		return htmlModule
	}
	return authorModule
}

// resolveInternal finds the parts of the runtime. The namespace stays empty for
// the import of the plugin's own entry.
func resolveInternal(args api.OnResolveArgs) (string, string) {
	if name, ok := strings.CutPrefix(args.Path, "conduit:"); ok {
		return name, conduitNamespace
	}
	switch {
	case args.Importer == "startup":
		return "", ""
	case strings.HasSuffix(args.Path, "/components.json"):
		return "components.json", conduitNamespace
	case strings.HasPrefix(args.Path, "./"):
		return path.Join("runtime", args.Path) + ".ts", conduitNamespace
	}
	return "", ""
}

func (r *resolver) resolveFile(args api.OnResolveArgs) (string, error) {
	folder := "."
	if args.Namespace == pluginNamespace {
		folder = path.Dir(args.Importer)
	}
	name := path.Join(folder, args.Path)
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("cannot import %q: it is outside the plugin folder", args.Path)
	}
	candidates := []string{name}
	if !r.inPage {
		candidates = append(candidates, guesses(name)...)
	}
	for _, candidate := range candidates {
		if found, ok := r.files.Resolve(candidate); ok {
			if decision := rules.DecidePanelAsset(found); decision.Kind != rules.PanelAssetAllowed {
				return "", fmt.Errorf("cannot import %q: %s", args.Path, decision.Reason)
			}
			if _, ok := loaders[path.Ext(found)]; !ok || r.inPage && !runsInPage(found) {
				return "", fmt.Errorf("cannot import %q: only %s files can be imported", args.Path, r.importable())
			}
			return found, nil
		}
	}
	return "", fmt.Errorf("cannot import %q: there is no such file in the plugin folder", args.Path)
}

func (r *resolver) importable() string {
	if r.inPage {
		return ".js, .mjs and .ts"
	}
	return ".ts, .tsx, .js, .jsx, .mjs and .json"
}

func runsInPage(name string) bool {
	return slices.Contains([]string{".js", ".mjs", ".ts"}, path.Ext(name))
}

// guesses are the names that a TypeScript author may leave out or, for .js,
// write in place of the source file.
func guesses(name string) []string {
	extensions := []string{".tsx", ".ts", ".jsx", ".js", ".mjs", ".json"}
	var out []string
	for _, extension := range extensions {
		out = append(out, name+extension)
	}
	switch base := strings.TrimSuffix(name, path.Ext(name)); path.Ext(name) {
	case ".js":
		out = append(out, base+".ts", base+".tsx")
	case ".jsx":
		out = append(out, base+".tsx")
	}
	for _, extension := range extensions {
		out = append(out, path.Join(name, "index"+extension))
	}
	return out
}

func (r *resolver) load(args api.OnLoadArgs) (string, error) {
	if args.Namespace == conduitNamespace {
		return r.loadInternal(args.Path)
	}
	if r.sources.Add(1) > maxSources {
		return "", fmt.Errorf("the panel imports more than %d files", maxSources)
	}
	raw, err := r.files.Read(args.Path, maxSourceBytes)
	switch {
	case errors.Is(err, pluginsinfra.ErrPluginFileTooLarge):
		return "", fmt.Errorf("the file is over %d MB", maxSourceBytes>>20)
	case errors.Is(err, pluginsinfra.ErrPluginFileChanged):
		r.stale.Store(true)
		return "", errors.New("the file changed since the plugin was checked")
	case err != nil:
		return "", err
	}
	if r.bytes.Add(int64(len(raw))) > maxSourcesBytes {
		return "", fmt.Errorf("the files of the panel are over %d MB together", maxSourcesBytes>>20)
	}
	return string(raw), nil
}

func (r *resolver) loadInternal(name string) (string, error) {
	switch name {
	case "startup":
		return r.startup, nil
	case "components.json":
		return string(panelui.JSON()), nil
	case jsxModule:
		return "export { Fragment, jsx, jsxs } from 'conduit:runtime/jsx.ts';\n", nil
	case authorModule:
		return authorSource(), nil
	}
	raw, err := runtimeFiles.ReadFile(name)
	return string(raw), err
}

// authorSource adds the components of the schema to the hand-written exports.
func authorSource() string {
	var out strings.Builder
	out.WriteString("export * from 'conduit:runtime/author.ts';\n")
	for _, name := range slices.Sorted(maps.Keys(panelui.Load().Components)) {
		fmt.Fprintf(&out, "export const %s = %s;\n", name, quoteJS(name))
	}
	return out.String()
}

func problemsOf(messages []api.Message, severity Severity) []Problem {
	var out []Problem
	for _, message := range messages {
		problem := Problem{Severity: severity, Message: strings.ReplaceAll(message.Text, pluginNamespace+":", "")}
		if location := message.Location; location != nil {
			problem.File = strings.TrimPrefix(location.File, pluginNamespace+":")
			if location.Line > 0 {
				problem.Line, problem.Column = location.Line, location.Column+1
			}
			problem.Source = clip(location.LineText, 300)
		}
		out = append(out, problem)
	}
	return out
}

func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

type sourceMap struct {
	Sources  []string `json:"sources"`
	Mappings string   `json:"mappings"`
}

// cleanSourceMap keeps what is needed to find a position.
func cleanSourceMap(raw []byte) []byte {
	var parsed sourceMap
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	for i, source := range parsed.Sources {
		parsed.Sources[i] = strings.TrimPrefix(source, pluginNamespace+":")
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil
	}
	return out
}

func quoteJS(text string) string {
	raw, _ := json.Marshal(text)
	return string(raw)
}

// internalScript builds one of the scripts that Conduit puts in a page.
func internalScript(name string, format api.Format) func() []byte {
	return sync.OnceValue(func() []byte {
		result := api.Build(api.BuildOptions{
			EntryPoints:      []string{"conduit:runtime/" + name},
			Outfile:          "script.js",
			Bundle:           true,
			LogLevel:         api.LogLevelSilent,
			Format:           format,
			Platform:         api.PlatformBrowser,
			Target:           api.ES2022,
			Charset:          api.CharsetASCII,
			MinifyWhitespace: true,
			MinifySyntax:     true,
			TsconfigRaw:      "{}",
			Plugins:          []api.Plugin{{Name: "conduit", Setup: (&resolver{}).setup}},
		})
		if len(result.Errors) > 0 {
			panic(fmt.Sprintf("panelbundle: %s: %s", name, result.Errors[0].Text))
		}
		return result.OutputFiles[0].Contents
	})
}
