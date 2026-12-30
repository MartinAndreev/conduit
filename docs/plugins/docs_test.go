package plugindocs

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

var exampleRe = regexp.MustCompile("(?ms)^```\\w+ file=(\\S+)\n(.*?)^```$")

// Every example with a file name is a real plugin: Conduit accepts it and
// TypeScript finds no mistakes in it.
func TestExamplesWork(t *testing.T) {
	tsc, err := filepath.Abs("../../internal/presentation/gui/frontend/node_modules/typescript/bin/tsc")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	plugins := 0
	for _, topic := range Topics() {
		text, err := Topic(topic, "1.2.3")
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range exampleRe.FindAllStringSubmatch(text, -1) {
			target := filepath.Join(root, topic, filepath.FromSlash(match[1]))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, target, match[2])
		}
	}
	writeFile(t, filepath.Join(root, "manifest", "panel.tsx"), `import { definePanel } from "@conduit/plugin"; definePanel(() => "tasks");`)

	manifests, _ := filepath.Glob(filepath.Join(root, "*", "plugin.json"))
	nested, _ := filepath.Glob(filepath.Join(root, "*", "*", "plugin.json"))
	for _, manifest := range append(manifests, nested...) {
		plugins++
		item, warnings, problems := panelbundle.CheckFolder(context.Background(), filepath.Dir(manifest))
		if len(warnings)+len(problems) > 0 {
			t.Errorf("%s: %v %v", manifest, warnings, problems)
		}
		if item.Manifest.Backend != nil && item.Manifest.Backend.Command == "node" {
			checkProcess(t, filepath.Dir(manifest), processChecks[item.Manifest.ID])
		}
	}
	if plugins != 9 {
		t.Errorf("found %d examples", plugins)
	}

	if _, err := os.Stat(tsc); err != nil {
		t.Skip("the packages of the interface are not installed")
	}
	writeFile(t, filepath.Join(root, "conduit.d.ts"), panelui.TypeDefinitions("1.2.3"))
	writeFile(t, filepath.Join(root, "tsconfig.json"), panelui.TSConfig)
	command := exec.Command("node", tsc, "-p", root)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

type processCheck struct {
	input string
	// answers has what Conduit answers to the requests of the process.
	answers map[string]string
	want    []string
}

// processChecks has what Conduit sends to the example processes, by plugin.
var processChecks = map[string]processCheck{
	"acme.notes": {
		input: `{"jsonrpc":"2.0","id":1,"method":"health.ping","params":{}}
{"jsonrpc":"2.0","id":2,"method":"connections.open","params":{"id":"a","name":"Work","fields":{},"access":"read"}}
{"jsonrpc":"2.0","id":3,"method":"notes.add","params":{"connection":"a","text":"x"}}
{"jsonrpc":"2.0","method":"$/cancel","params":{"id":3}}
{"jsonrpc":"2.0","id":4,"method":"toString"}
`,
		want: []string{`"id":1,"result":{"ok":true}`, `"id":2,"result":{}`, `"id":3,"error":{"code":-32000,"message":"Work is only for reading"}`, `unknown method toString`},
	},
	"acme.watcher": {
		input: `{"jsonrpc":"2.0","id":1,"method":"health.ping","params":{}}
{"jsonrpc":"2.0","id":2,"method":"events.handle","params":{"id":"e","kind":"ci.failed","data":{"number":7,"checks":["lint","test"]}}}
{"jsonrpc":"2.0","id":3,"method":"events.handle","params":{"id":"f","kind":"ci.failed","data":{"number":8,"checks":[]}}}
{"jsonrpc":"2.0","id":4,"method":"toString"}
`,
		answers: map[string]string{
			`"id":"c1","method"`: `{"jsonrpc":"2.0","id":"c1","result":{}}`,
			`"id":"c2","method"`: `{"jsonrpc":"2.0","id":"c2","error":{"code":-32000,"message":"too often","data":{"code":"rate_limited"}}}`,
		},
		want: []string{
			`"id":1,"result":{"ok":true}`, `"method":"conduit.notify","params":{"title":"CI failed for #7","text":"lint, test"}`,
			`"id":2,"result":{}`, `"id":3,"error":{"code":-32000,"message":"too often"}`, `unknown method toString`,
		},
	},
}

func checkProcess(t *testing.T, dir string, check processCheck) {
	t.Helper()
	if len(check.want) == 0 {
		t.Errorf("%s has a process without a check", dir)
	}
	if _, err := exec.LookPath("node"); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "server.mjs")
	command.Dir = dir
	var problems strings.Builder
	command.Stderr = &problems
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(input, check.input)
	var said string
	missing := func(want string) bool { return !strings.Contains(said, want) }
	for lines := bufio.NewScanner(output); lines.Scan(); {
		said += lines.Text() + "\n"
		for request, answer := range check.answers {
			if strings.Contains(lines.Text(), request) {
				_, _ = io.WriteString(input, answer+"\n")
			}
		}
		if !slices.ContainsFunc(check.want, missing) {
			// The process has to end by itself now.
			_ = input.Close()
		}
	}
	if err = command.Wait(); err != nil || slices.ContainsFunc(check.want, missing) {
		t.Errorf("%s: %v, want %q in\n%s%s", dir, err, check.want, said, &problems)
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEveryTopicIsInTheList(t *testing.T) {
	start, err := Topic(Start, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	files, err := texts.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if want := len(files) + 2; len(Topics()) != want {
		t.Errorf("%d topics, want %d", len(Topics()), want)
	}
	for _, topic := range Topics()[1:] {
		if !strings.Contains(start, "| `"+topic+"` |") {
			t.Errorf("start does not name %s", topic)
		}
	}
	if _, err := Topic("../README", "1.2.3"); err == nil {
		t.Error("a file outside the documentation was read")
	}
}

// The website shows the types and has no Go to make them, so they are a file too.
func TestTypesOnTheWebsiteAreCurrent(t *testing.T) {
	const file = "conduit.d.ts"
	want := panelui.TypeDefinitions("main")
	if os.Getenv("CONDUIT_UPDATE_DOCS") != "" {
		if err := os.WriteFile(file, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
		t.Errorf("%s is old; run CONDUIT_UPDATE_DOCS=1 go test ./docs/plugins", file)
	}
}
