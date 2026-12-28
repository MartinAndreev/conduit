package panelbundle

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const manifest = `{"schema_version":2,"id":"test.panel","name":"Panel","version":"1.0.0","execution":"sandboxed-ui",
	"contributes":{"panels":[{"id":"main","title":"Main","location":"center","kind":"%KIND%","entry":"%ENTRY%"}]}}`

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writePlugin(t *testing.T, kind plugins.PanelKind, entry string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"plugin.json": strings.NewReplacer("%KIND%", string(kind), "%ENTRY%", entry).Replace(manifest)})
	writeFiles(t, dir, files)
	return dir
}

func load(t *testing.T, dir string) *pluginsinfra.PluginFiles {
	t.Helper()
	_, files, _, err := pluginsinfra.LoadPluginFiles(context.Background(), dir, plugins.SourceUserDir)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestCheckAcceptsTheExample(t *testing.T) {
	item, warnings, problems := CheckFolder(context.Background(), "testdata/notes")
	if len(warnings) != 0 || len(problems) != 0 || item.Manifest.ID != "test.notes" || item.ContentHash == "" {
		t.Fatalf("%+v %v %v", item, warnings, problems)
	}
}

func TestBuildFindsFilesTheWayAuthorsWriteThem(t *testing.T) {
	dir := writePlugin(t, plugins.PanelComponents, "ui/panel.tsx", map[string]string{
		"ui/panel.tsx": `import { definePanel, Text } from "@conduit/plugin";
import a from "./a"; import b from "../lib/b.js"; import { c } from "../lib"; import d from "./d.json"; import e from "./e.mjs";
import type { Mesh } from "three";
definePanel(() => <Text>{a + b + c + d.value + e}</Text>);`,
		"ui/a.ts": `export default "marker-a"`, "lib/b.ts": `export default "marker-b"`, "lib/index.tsx": `export const c = "marker-c"`,
		"ui/d.json": `{"value":"marker-d"}`, "ui/e.mjs": `export default "marker-e"`,
	})
	bundle := Build(load(t, dir), "ui/panel.tsx")
	if len(bundle.Problems) != 0 {
		t.Fatalf("problems: %v", bundle.Problems)
	}
	for _, marker := range []string{"marker-a", "marker-b", "marker-c", "marker-d", "marker-e"} {
		if !strings.Contains(string(bundle.Code), marker) {
			t.Errorf("%s is not in the bundle", marker)
		}
	}
	var parsed sourceMap
	if err := json.Unmarshal(bundle.SourceMap, &parsed); err != nil || !strings.Contains(strings.Join(parsed.Sources, " "), "ui/panel.tsx") {
		t.Fatalf("source map: %v %v", parsed.Sources, err)
	}
	if strings.Contains(string(bundle.Code)+string(bundle.SourceMap), dir) {
		t.Error("the bundle names a folder of this computer")
	}
}

func TestBuildRefusesWhatIsNotInThePlugin(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.ts")
	if err := os.WriteFile(outside, []byte(`export default "secret"`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct{ code, want string }{
		"package":              {`import x from "react";`, `cannot import the package "react"`},
		"package in require":   {`const x = require("fs");`, `cannot import the package "fs"`},
		"dynamic import":       {`import("lodash");`, `cannot import the package "lodash"`},
		"part of our package":  {`import x from "@conduit/plugin/other";`, `cannot import the package`},
		"html runtime":         {`import x from "@conduit/plugin/html";`, "is for the other kind of panel"},
		"internals":            {`import x from "conduit:runtime/panel.ts";`, "use a relative path"},
		"address":              {`import x from "https://example.com/x.js";`, "use a relative path"},
		"data address":         {`import x from "data:text/javascript,1";`, "use a relative path"},
		"absolute path":        {`import x from "` + filepath.ToSlash(outside) + `";`, "use a relative path"},
		"file address":         {`import x from "file://` + filepath.ToSlash(outside) + `";`, "use a relative path"},
		"parent folder":        {`import x from "../../secret.ts";`, "outside the plugin folder"},
		"missing":              {`import x from "./missing";`, "there is no such file"},
		"style sheet":          {`import "./style.css";`, "only .ts, .tsx, .js, .jsx, .mjs and .json files"},
		"manifest":             {`import x from "../plugin.json";`, "the manifest is not for panels"},
		"hidden file":          {`import x from "./.hidden.ts";`, "hidden files"},
		"installed package":    {`import x from "installed";`, `cannot import the package "installed"`},
		"other jsx runtime":    {"/** @jsxImportSource react */\nconst a = 1;\nexport default <b/>;", `cannot import the package "react/jsx-runtime"`},
		"syntax":               {`const = 1;`, "Expected identifier"},
		"tsconfig is not read": {`import x from "alias/x";`, `cannot import the package "alias/x"`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writePlugin(t, plugins.PanelComponents, "ui/panel.tsx", map[string]string{
				"ui/panel.tsx": "// first line\n" + test.code + " console.log(x);", "ui/style.css": "", "ui/.hidden.ts": "export default 1",
				"node_modules/installed/index.js": "export default 1", "package.json": `{"browser":{"react":"./ui/panel.tsx"},"imports":{"#x":"./x.js"}}`,
				"tsconfig.json": `{"compilerOptions":{"baseUrl":".","paths":{"alias/*":["./ui/*"]},"jsxImportSource":"react"}}`,
			})
			bundle := Build(load(t, dir), "ui/panel.tsx")
			if !bundle.Failed() || bundle.Code != nil {
				t.Fatalf("it was built: %v", bundle.Problems)
			}
			problem := bundle.Problems[0]
			if !strings.Contains(problem.Message, test.want) || problem.File != "ui/panel.tsx" || problem.Line < 2 || problem.Column < 1 {
				t.Fatalf("problem = %+v", problem)
			}
		})
	}
}

func TestBuildFollowsLinksOnlyInsideThePlugin(t *testing.T) {
	dir := writePlugin(t, plugins.PanelComponents, "panel.ts", map[string]string{
		"panel.ts":      `import { definePanel } from "@conduit/plugin"; import x from "./linked"; import y from "./folder/x"; definePanel(() => x + y);`,
		"real/x.ts":     `export default "marker"`,
		"real/other.ts": "",
	})
	if err := os.Symlink("real/x.ts", filepath.Join(dir, "linked.ts")); err != nil {
		t.Skip("no links here:", err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "folder")); err != nil {
		t.Fatal(err)
	}
	files := load(t, dir)
	if bundle := Build(files, "panel.ts"); bundle.Failed() || strings.Count(string(bundle.Code), `"marker"`) != 1 {
		t.Fatalf("problems: %v", bundle.Problems)
	}

	// A link that leaves the folder stops the whole plugin.
	outside := filepath.Join(t.TempDir(), "secret.ts")
	if err := os.WriteFile(outside, []byte(`export default "secret"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "linked.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked.ts")); err != nil {
		t.Fatal(err)
	}
	if _, _, problems := CheckFolder(context.Background(), dir); len(problems) != 1 || !strings.Contains(problems[0].Message, "leaves the plugin folder") {
		t.Fatalf("problems = %v", problems)
	}
	// One that is swapped after the check does not reach the bundle either.
	writeFiles(t, dir, map[string]string{"real/x.ts": `export default "other"`})
	if bundle := Build(files, "panel.ts"); !bundle.Failed() || !strings.Contains(bundle.Problems[0].Message, "changed since") {
		t.Fatalf("problems: %v", bundle.Problems)
	}
}

func TestBuildLimits(t *testing.T) {
	big := "export default '" + strings.Repeat("x", maxSourceBytes) + "'"
	dir := writePlugin(t, plugins.PanelComponents, "panel.ts", map[string]string{"panel.ts": `import "./big"`, "big.ts": big})
	if bundle := Build(load(t, dir), "panel.ts"); !bundle.Failed() || !strings.Contains(bundle.Problems[0].Message, "the file is over 5 MB") {
		t.Fatalf("problems: %v", bundle.Problems)
	}

	half := strings.Repeat("x", maxSourceBytes-100)
	dir = writePlugin(t, plugins.PanelComponents, "panel.ts", map[string]string{
		"panel.ts": `import a from "./a"; import b from "./b"; console.log(a, b)`, "a.ts": "export default '" + half + "'", "b.ts": "export default '" + half + "'",
	})
	if bundle := Build(load(t, dir), "panel.ts"); !bundle.Failed() || !strings.Contains(bundle.Problems[0].Message, "with everything it imports") {
		t.Fatalf("problems: %v", bundle.Problems)
	}
}

func TestCheckFindsScriptsThatAPageCannotRun(t *testing.T) {
	dir := writePlugin(t, plugins.PanelHTML, "ui/index.html", map[string]string{
		"ui/index.html": `<!doctype html>
<!-- <script>commented()</script>
-->
<script type="module" src="./good.ts"></script>
<script type="module" src="./bad.ts"></script>
<script>inline()</script>
<script src="https://cdn.example.com/x.js"></script>
<script src="./missing.js"></script>
<script type="importmap">{}</script>
<script type="application/json">{"data":1}</script>
<script src="../lib/classic.js"></script>`,
		"ui/good.ts":     `import { connect } from "@conduit/plugin/html"; import { a } from "./dep.ts"; connect(); console.log(a);`,
		"ui/dep.ts":      `export const a = 1;`,
		"ui/bad.ts":      "import { a } from './dep';\nimport { Stack } from '@conduit/plugin';\nimport * as three from 'three';\nconsole.log(a, Stack, three);",
		"lib/classic.js": "var x = 1;",
	})
	_, _, problems := CheckFolder(context.Background(), dir)
	var got []string
	for _, problem := range problems {
		got = append(got, fmt.Sprintf("%s:%d:%d: %s", problem.File, problem.Line, problem.Column, problem.Message))
	}
	want := []string{
		`ui/bad.ts:1:19: cannot import "./dep": there is no such file in the plugin folder`,
		`ui/bad.ts:2:23: "@conduit/plugin" is for the other kind of panel; use "@conduit/plugin/html" here`,
		`ui/bad.ts:3:24: cannot import the package "three": a panel can use only "@conduit/plugin/html" and files of its own folder`,
		`ui/index.html:6:1: scripts inside the page do not run; move this one to a file`,
		`ui/index.html:7:1: cannot load "https://cdn.example.com/x.js": use a relative path to a file of the plugin`,
		`ui/index.html:8:1: cannot load "./missing.js": there is no such file in the plugin folder`,
		`ui/index.html:9:1: a page cannot have its own import map; use relative paths`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFrameKeepsPluginTextOutOfTheMarkup(t *testing.T) {
	dir := writePlugin(t, plugins.PanelComponents, "panel.ts", map[string]string{
		"panel.ts": `console.log("</script><script>alert(1)</script><!--")`,
	})
	page := string(Frame(Build(load(t, dir), "panel.ts"), "NONCE"))
	if strings.Count(page, "</script>") != 2 || strings.Contains(page, "alert(1)</script>") || strings.Contains(page, "<!--") {
		t.Fatal("text of the plugin can end the script element")
	}
	if strings.Count(page, `nonce="NONCE"`) != 1 {
		t.Fatal("the page needs exactly one script with the nonce")
	}
	page = string(Frame(Bundle{Problems: []Problem{{Severity: SeverityError, File: "panel.ts", Line: 2, Column: 3, Message: "no </script>"}}}, "NONCE"))
	if !strings.Contains(page, `panel.ts:2:3: no \u003c/script\u003e`) {
		t.Fatal("the problem is not in the page")
	}
}

func TestPagePutsItsScriptsAfterTheDoctype(t *testing.T) {
	for source, want := range map[string]string{
		"<!DOCTYPE html><html>":                       "<!DOCTYPE html>",
		"\ufeff <!-- a > b --> <!doctype html>\n<p>x": "\ufeff <!-- a > b --> <!doctype html>",
		"<html><body>":                                "",
		"<!-- never closed":                           "",
		"":                                            "",
	} {
		page := string(Page([]byte(source), "/api/v1/plugin-panels/T/"))
		if !strings.HasPrefix(page, want+"<script>{const ") || !strings.HasSuffix(page, "</script>"+strings.TrimPrefix(source, want)) {
			t.Errorf("%q became %.80q", source, page)
		}
		if !strings.Contains(page, `{"imports":{"@conduit/plugin/html":"/api/v1/plugin-panels/T/_conduit/html.js"}}`) {
			t.Errorf("%q has no import map", source)
		}
	}
}

func TestPagePolicy(t *testing.T) {
	const folder = "/api/v1/plugin-panels/T/"
	frame := FramePolicy("N")
	page, err := PagePolicy("wails.localhost:34115", folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, policy := range []string{frame, page} {
		for _, part := range []string{"default-src 'none'", "form-action 'none'", "base-uri 'none'", "frame-src 'none'", "sandbox allow-scripts", "worker-src blob:"} {
			if !strings.Contains(policy, part) {
				t.Errorf("%q is missing in %q", part, policy)
			}
		}
		for _, part := range []string{"'self'", "'unsafe-eval'", "allow-same-origin", "*", "http: ", "https:", "webrtc"} {
			if strings.Contains(policy, part) {
				t.Errorf("%q must not be in %q", part, policy)
			}
		}
	}
	if !strings.Contains(frame, "script-src 'nonce-N' blob:;") || !strings.Contains(frame, "connect-src 'none'") {
		t.Errorf("frame policy = %q", frame)
	}

	from := "http://wails.localhost:34115" + folder + " wails://wails.localhost:34115" + folder
	if !strings.Contains(page, "connect-src "+from+" blob: data:;") || strings.Contains(page, "nonce") {
		t.Errorf("page policy = %q", page)
	}
	// Both have to agree: the hashes for scripts in the page, the folder for files.
	first, second, _ := strings.Cut(page, ", ")
	if second != "worker-src blob:; script-src "+from+" 'unsafe-inline'" {
		t.Errorf("second policy = %q", second)
	}
	scripts := regexp.MustCompile("(?s)<script[^>]*>(.*?)</script>").FindAllStringSubmatch(string(Page(nil, folder)), -1)
	var hashes []string
	for _, script := range scripts {
		sum := sha256.Sum256([]byte(script[1]))
		hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	if len(hashes) != 2 || !strings.Contains(first, "; script-src "+strings.Join(hashes, " ")+" "+from+"; ") {
		t.Errorf("first policy = %q, want the hashes %v", first, hashes)
	}

	for _, host := range []string{"", "*", "a b", "a;script-src *", "a/b", "a,b", "a'b", "a\nb", "host:port"} {
		if policy, err := PagePolicy(host, "/x/"); err == nil {
			t.Errorf("host %q gives %q", host, policy)
		}
	}
	for _, host := range []string{"127.0.0.1:8080", "[::1]:80", "a-b.example.com"} {
		if _, err := PagePolicy(host, "/x/"); err != nil {
			t.Errorf("host %q: %v", host, err)
		}
	}
}

func TestEveryScriptOfAPageStartsWithTheGuard(t *testing.T) {
	for name, source := range map[string]string{
		"a.js": "function globalThis(){}", "A.JS": "x()", "a.mjs": "import './b.js'", "a.ts": "import './b.ts'; 'use strict'; x()", "b.ts": "#!/bin/x\nx()",
	} {
		code := string(PrepareAsset(name, []byte(source), "/x/"))
		if strings.HasPrefix(code, "#!") {
			_, code, _ = strings.Cut(code, "\n")
		}
		if !strings.HasPrefix(code, realmGuard) {
			t.Errorf("%s: %.120s", name, code)
		}
	}
}

func TestTypeScriptModule(t *testing.T) {
	code := string(TypeScriptModule("ui/a.ts", []byte("const a: number = 1;\nexport default a as unknown;")))
	if strings.Contains(code, "number") || !strings.Contains(code, "sourceMappingURL=data:application/json;base64,") {
		t.Fatalf("code = %s", code)
	}
	code = string(TypeScriptModule("ui/a.ts", []byte("const a = 1;\nconst = 2;")))
	if !strings.HasPrefix(code, `throw new Error("ui/a.ts:2:7: `) {
		t.Fatalf("code = %s", code)
	}
}
