package plugindocs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
			checkProcess(t, filepath.Dir(manifest))
		}
	}
	if plugins != 8 {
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

func checkProcess(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		return
	}
	command := exec.Command("node", "server.mjs")
	command.Dir = dir
	command.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"health.ping","params":{}}
{"jsonrpc":"2.0","id":2,"method":"connections.open","params":{"id":"a","name":"Work","fields":{},"access":"read"}}
{"jsonrpc":"2.0","id":3,"method":"notes.add","params":{"connection":"a","text":"x"}}
{"jsonrpc":"2.0","method":"$/cancel","params":{"id":3}}
{"jsonrpc":"2.0","id":4,"method":"toString"}
`)
	out, err := command.CombinedOutput()
	for _, want := range []string{`"id":1,"result":{"ok":true}`, `"id":2,"result":{}`, `"id":3,"error":{"code":-32000,"message":"Work is only for reading"}`, `unknown method toString`} {
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("no %s in %v\n%s", want, err, out)
		}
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
