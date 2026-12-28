package scaffold

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

func TestTemplatesPassTheCheck(t *testing.T) {
	want := map[string]plugins.ExecutionLevel{
		"language": plugins.LevelData,
		"panel":    plugins.LevelSandboxedUI,
		"html":     plugins.LevelSandboxedUI,
		"process":  plugins.LevelTrustedProcess,
	}
	if got := Templates(); len(got) != len(want) {
		t.Fatalf("templates = %v", got)
	}
	for name, level := range want {
		dir := filepath.Join(t.TempDir(), "my-new_plugin")
		if _, err := Create(context.Background(), dir, Options{Template: name}); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		item, warnings, problems := panelbundle.CheckFolder(context.Background(), dir)
		if len(warnings)+len(problems) > 0 || item.Manifest.Execution != level || item.Manifest.ID != "my-new-plugin" || item.Manifest.Name != "My new plugin" {
			t.Errorf("%s: %+v %v %v", name, item.Manifest, warnings, problems)
		}
		if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
			t.Errorf("%s: agents get no instructions: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
			t.Errorf("%s needs packages", name)
		}
		_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, _ error) error {
			if raw, err := os.ReadFile(path); !entry.IsDir() && (err != nil || strings.Contains(string(raw), "__PLUGIN")) {
				t.Errorf("%s: %s still has a placeholder (%v)", name, path, err)
			}
			return nil
		})
	}
}

func TestTemplatesHaveNoTypeMistakes(t *testing.T) {
	tsc, err := filepath.Abs("../../presentation/gui/frontend/node_modules/typescript/bin/tsc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tsc); err != nil {
		t.Skip("the packages of the interface are not installed")
	}
	for _, name := range []string{"panel", "html", "process"} {
		dir := filepath.Join(t.TempDir(), name)
		if _, err := Create(context.Background(), dir, Options{Template: name}); err != nil {
			t.Fatal(err)
		}
		command := exec.Command("node", tsc, "-p", dir)
		if out, err := command.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestCreateRefuses(t *testing.T) {
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		dir     string
		options Options
	}{
		"full folder":      {full, Options{Template: "panel"}},
		"unknown template": {t.TempDir(), Options{Template: "other"}},
		"parent template":  {t.TempDir(), Options{Template: "../templates/panel"}},
		"bad id":           {t.TempDir(), Options{Template: "panel", ID: "Bad ID"}},
		"bad name":         {t.TempDir(), Options{Template: "html", ID: "acme.x", Name: `</title><script>`}},
	} {
		if _, err := Create(context.Background(), tc.dir, tc.options); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// The components and their props have to be ones that a panel can use.
func TestPanelsUseKnownComponents(t *testing.T) {
	raw, err := os.ReadFile("../../plugins/panelui/components.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Components map[string]struct {
			Props map[string]any `json:"props"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	other := []string{"definePanel", "host", "useEffect", "useState"}
	imports := regexp.MustCompile(`import \{ ([^}]+) \} from "@conduit/plugin"`)
	tags := regexp.MustCompile(`<([A-Z]\w+)((?:\s+\w+(?:="[^"]*"|=\{(?:[^{}]|\{[^{}]*\})*\})?)*)\s*/?>`)
	props := regexp.MustCompile(`(?:^|\s)(\w+)=`)
	for _, name := range []string{"panel", "process"} {
		source, err := templates.ReadFile("templates/" + name + "/panel.tsx")
		if err != nil {
			t.Fatal(err)
		}
		for _, imported := range strings.Split(imports.FindStringSubmatch(string(source))[1], ", ") {
			if _, known := schema.Components[imported]; !known && !slices.Contains(other, imported) {
				t.Errorf("%s imports %s", name, imported)
			}
		}
		found := tags.FindAllStringSubmatch(string(source), -1)
		if len(found) < 4 {
			t.Fatalf("%s: found only %d components", name, len(found))
		}
		for _, tag := range found {
			for _, prop := range props.FindAllStringSubmatch(tag[2], -1) {
				if _, known := schema.Components[tag[1]].Props[prop[1]]; !known && prop[1] != "key" {
					t.Errorf("%s: %s has no %s", name, tag[1], prop[1])
				}
			}
		}
	}
}

func TestProcessTemplateAnswers(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := filepath.Join(t.TempDir(), "tool")
	item, err := Create(context.Background(), dir, Options{Template: "process"})
	if err != nil {
		t.Fatal(err)
	}
	host := pluginsinfra.NewProcessHost(item.Manifest, pluginsinfra.HostOptions{BaseDir: dir, MayStart: func(context.Context) error { return nil }})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := host.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Stop(context.Background()) }()
	var health struct{ OK bool }
	if err := host.Call(ctx, "health.ping", map[string]any{}, &health); err != nil || !health.OK {
		t.Fatalf("health = %+v, %v", health, err)
	}
	method := item.Manifest.Backend.Methods[0].Name
	var info struct{ System string }
	if err := host.Call(ctx, method, nil, &info); err != nil || info.System == "" {
		t.Fatalf("%s = %+v, %v", method, info, err)
	}
	if err := host.Call(ctx, "toString", nil, nil); err == nil {
		t.Fatal("an unknown method got an answer")
	}
}
