package panelbundle

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
)

const (
	// ReservedFolder is where a page finds the files of Conduit itself.
	ReservedFolder = "_conduit"
	// FramePage is the only page of a `components` panel.
	FramePage = ReservedFolder + "/frame.html"
	// entryPage stands for the entry of an html panel in its own folder. The
	// webview library of the desktop app adds its own scripts to every page
	// called index.html, and this name keeps them out.
	entryPage = "_conduit.html"
	// HTMLRuntime is the module behind `@conduit/plugin/html`.
	HTMLRuntime = ReservedFolder + "/html.js"
	// StaticPolicy is for the files of an html panel that are not pages. An SVG
	// that the browser opens as a page runs nothing.
	StaticPolicy = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

	// realmGuard stands before every script of an html panel. No browser lets a
	// policy block WebRTC, and some desktop webviews offer their native bridge to
	// every frame. A page can also start scripts in an iframe with srcdoc, so the
	// first page alone is not enough. WebKit does not let pages change
	// window.webkit, so its contents go too.
	realmGuard = "{const hide=(o,...names)=>{for(const n of names)try{Object.defineProperty(o,n,{value:undefined,configurable:false,writable:false})}catch{}};" +
		"const bridge=globalThis.webkit;if(bridge)hide(Object.getPrototypeOf(bridge),'messageHandlers'),hide(bridge,'messageHandlers');" +
		"hide(globalThis,'RTCPeerConnection','webkitRTCPeerConnection','webkit','chrome')}"
)

var (
	frameScript  = internalScript("frame.ts", api.FormatIIFE)
	bootScript   = internalScript("html-boot.ts", api.FormatIIFE)
	htmlRuntime  = internalScript("html.ts", api.FormatESModule)
	doctypeStart = []byte("<!doctype")

	hostRe     = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:.]+\])(?::\d{1,5})?$`)
	basePathRe = regexp.MustCompile(`^(?:/[A-Za-z0-9_-]+)+/$`)
)

// HTMLRuntimeModule returns the code of `@conduit/plugin/html`.
func HTMLRuntimeModule() []byte { return htmlRuntime() }

// EntryAddress is the name under which the browser loads the entry of an html panel.
func EntryAddress(entry string) string { return path.Join(path.Dir(entry), entryPage) }

// NewNonce returns a value for the CSP of one page.
func NewNonce() string {
	var raw [18]byte
	_, _ = rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

// Frame returns the page of a `components` panel. A panel that did not build
// gets a page that reports the problems.
func Frame(bundle Bundle, nonce string) []byte {
	data := struct {
		Code    string          `json:"code"`
		Map     json.RawMessage `json:"map"`
		Problem string          `json:"problem"`
		Limits  panelui.Limits  `json:"limits"`
	}{Code: string(bundle.Code), Map: bundle.SourceMap, Limits: panelui.Load().Limits}
	if bundle.Failed() {
		data.Code, data.Map = "", nil
		data.Problem = describe(bundle.Problems)
	}
	// Marshal escapes <, > and &, so the text cannot end the script element.
	raw, err := json.Marshal(data)
	if err != nil {
		raw, _ = json.Marshal(map[string]any{"problem": "the panel could not be prepared", "limits": data.Limits})
	}
	return fmt.Appendf(nil, "<!doctype html><html><head><meta charset=\"utf-8\"><title>Conduit panel</title></head><body>"+
		"<script type=\"application/json\" id=\"conduit-panel\">%s</script><script nonce=\"%s\">%s</script></body></html>",
		raw, nonce, scriptText(frameScript()))
}

func describe(problems []Problem) string {
	var lines []string
	for _, problem := range problems {
		if problem.Severity == SeverityError {
			lines = append(lines, problem.String())
		}
	}
	return strings.Join(lines, "\n")
}

// IsPage reports whether a file of an html panel is a page.
func IsPage(name string) bool {
	extension := strings.ToLower(path.Ext(name))
	return extension == ".html" || extension == ".htm"
}

// PrepareAsset returns a file of an html panel in the form that a browser runs.
func PrepareAsset(name string, content []byte, basePath, nonce string) []byte {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return Page(content, basePath, nonce)
	case ".ts":
		return TypeScriptModule(name, content)
	case ".js", ".mjs":
		// On the first line, so that the numbers of the lines stay right.
		return append([]byte(realmGuard), content...)
	}
	return content
}

// Page prepares an html page of a plugin: it adds the script that receives the
// first message of the app and makes `@conduit/plugin/html` known. basePath is
// the address of the plugin folder and ends with a slash.
func Page(source []byte, basePath, nonce string) []byte {
	imports, _ := json.Marshal(map[string]any{"imports": map[string]string{htmlModule: basePath + HTMLRuntime}})
	added := fmt.Appendf(nil, "<script nonce=\"%s\">%s%s</script><script type=\"importmap\" nonce=\"%s\">%s</script>",
		nonce, realmGuard, scriptText(bootScript()), nonce, imports)
	at := afterDoctype(source)
	return bytes.Join([][]byte{source[:at], added, source[at:]}, nil)
}

// afterDoctype finds the first place where a script does not switch the page
// to quirks mode.
func afterDoctype(source []byte) int {
	at := 0
	if bytes.HasPrefix(source, []byte("\ufeff")) {
		at = len("\ufeff")
	}
	for {
		rest := source[at:]
		trimmed := bytes.TrimLeft(rest, " \t\r\n\f")
		start := at + len(rest) - len(trimmed)
		if bytes.HasPrefix(trimmed, []byte("<!--")) {
			end := bytes.Index(trimmed[4:], []byte("-->"))
			if end < 0 {
				return at
			}
			at = start + 4 + end + 3
			continue
		}
		if len(trimmed) >= len(doctypeStart) && bytes.EqualFold(trimmed[:len(doctypeStart)], doctypeStart) {
			if end := bytes.IndexByte(trimmed, '>'); end >= 0 {
				return start + end + 1
			}
		}
		return at
	}
}

func scriptText(code []byte) []byte {
	return bytes.ReplaceAll(code, []byte("</script"), []byte(`<\/script`))
}

// TypeScriptModule turns one TypeScript file of an html page into JavaScript. A
// file with a mistake becomes a module that reports it.
func TypeScriptModule(name string, source []byte) []byte {
	result := api.Transform(string(source), api.TransformOptions{
		LogLevel:       api.LogLevelSilent,
		LogLimit:       maxProblems,
		Loader:         api.LoaderTS,
		Format:         api.FormatESModule,
		Target:         api.ES2022,
		Charset:        api.CharsetUTF8,
		Sourcefile:     path.Base(name),
		Sourcemap:      api.SourceMapInline,
		SourcesContent: api.SourcesContentExclude,
		TsconfigRaw:    "{}",
		Banner:         realmGuard,
	})
	if len(result.Errors) == 0 {
		return result.Code
	}
	problems := problemsOf(result.Errors, SeverityError)
	for i := range problems {
		problems[i].File = name
	}
	return fmt.Appendf(nil, "throw new Error(%s);\n", quoteJS(describe(problems)))
}

var errNoOrigin = errors.New("the address of the page is not valid")

// PagePolicy returns the Content-Security-Policy of a page. host and basePath
// are where the browser sees the plugin folder; basePath ends with a slash.
func PagePolicy(kind PageKind, nonce, host, basePath string) (string, error) {
	common := "default-src 'none'; base-uri 'none'; form-action 'none'; object-src 'none'; frame-src 'none'; sandbox allow-scripts; worker-src blob:; "
	if kind == PageFrame {
		return common + "script-src 'nonce-" + nonce + "' blob:; connect-src 'none'", nil
	}
	if !hostRe.MatchString(host) || !basePathRe.MatchString(basePath) {
		return "", errNoOrigin
	}
	// The whole address and not 'self': on the same origin is the API of Conduit.
	// The scheme is written out, because WebKit cannot fill it in for a page
	// without an origin. http covers https too.
	folder := "http://" + host + basePath + " wails://" + host + basePath
	return common + "script-src 'nonce-" + nonce + "' " + folder + " blob:; connect-src " + folder + " blob: data:; " +
		"style-src " + folder + " 'unsafe-inline'; img-src " + folder + " blob: data:; font-src " + folder + " data:; media-src " + folder + " blob: data:", nil
}

// PageKind says whose code a page runs.
type PageKind string

const (
	// PageFrame is the page of Conduit around the worker of a panel.
	PageFrame PageKind = "frame"
	// PagePlugin is an html page of the plugin.
	PagePlugin PageKind = "plugin"
)
