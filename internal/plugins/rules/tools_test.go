package rules

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestAgentToolName(t *testing.T) {
	valid := regexp.MustCompile(`^[A-Za-z0-9_-]{1,50}$`)
	names := map[string]string{}
	for _, tc := range []struct{ plugin, tool, want string }{
		{"acme.database", "query", "plugin__acme_database__query"},
		{"acme-tools.db", "Run-1", "plugin__acme-tools_db__Run-1"},
		{"acme_database", "query", ""},
		{"acme", "database__query", "plugin__acme__database__query"},
		{"acme.database", "query.rows", ""},
		{"acme.database", "query/rows", ""},
		{"acme.database", "запитване", ""},
		{"acme.database", strings.Repeat("long_name_", 9), ""},
		{"acme.database", strings.Repeat("long_name_", 9) + "x", ""},
		{strings.Repeat("a.", 40) + "b", "query", ""},
	} {
		got := AgentToolName(tc.plugin, tc.tool)
		if tc.want != "" && got != tc.want {
			t.Errorf("name of %s/%s = %s, want %s", tc.plugin, tc.tool, got, tc.want)
		}
		if tc.want == "" && !strings.HasPrefix(got, "pluginx__") {
			t.Errorf("the shortened name of %s/%s looks like a full one: %s", tc.plugin, tc.tool, got)
		}
		if !valid.MatchString(got) || !IsAgentToolName(got) {
			t.Errorf("name of %s/%s is not usable: %s", tc.plugin, tc.tool, got)
		}
		if other, taken := names[got]; taken {
			t.Errorf("%s and %s/%s are both %s", other, tc.plugin, tc.tool, got)
		}
		names[got] = tc.plugin + "/" + tc.tool
	}
	if IsAgentToolName("conduit_pr_merge") {
		t.Error("a tool of Conduit counts as a tool of a plugin")
	}
}

func TestAgentToolDescriptionIsMarkedAndBounded(t *testing.T) {
	m := plugins.Manifest{ID: "acme.database", Name: "Database"}
	got := AgentToolDescription(m, "Reads\nrows\u202e\x00 "+strings.Repeat("я", 5000))
	if !strings.HasPrefix(got, `Tool of the plugin "Database" (acme.database), not of Conduit.`) || !strings.Contains(got, ": Reads rows я") {
		t.Fatalf("description = %.200s", got)
	}
	if runes := len([]rune(got)); runes > maxAgentToolDescription+200 {
		t.Fatalf("the description has %d characters", runes)
	}
}

func TestDecideServerToolAccess(t *testing.T) {
	yes, no := true, false
	for name, tc := range map[string]struct {
		read, destructive *bool
		methods           []plugins.MethodSpec
		want              plugins.AccessMode
	}{
		"no annotations":          {nil, nil, nil, plugins.AccessWrite},
		"read-only":               {&yes, nil, nil, plugins.AccessRead},
		"read-only, harmless":     {&yes, &no, nil, plugins.AccessRead},
		"not read-only":           {&no, &no, nil, plugins.AccessWrite},
		"only not destructive":    {nil, &no, nil, plugins.AccessWrite},
		"both":                    {&yes, &yes, nil, plugins.AccessWrite},
		"manifest says it writes": {&yes, nil, []plugins.MethodSpec{{Name: "t", Access: plugins.AccessWrite}}, plugins.AccessWrite},
		"manifest says it reads":  {nil, nil, []plugins.MethodSpec{{Name: "t", Access: plugins.AccessRead}}, plugins.AccessWrite},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecideServerToolAccess(plugins.ServerTool{Name: "t", ReadOnlyHint: tc.read, DestructiveHint: tc.destructive}, tc.methods)
			if got.Kind != tc.want || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestServerToolProblem(t *testing.T) {
	object := json.RawMessage(`{"type":"object"}`)
	for name, tc := range map[string]struct {
		tool plugins.ServerTool
		ok   bool
	}{
		"fine":            {plugins.ServerTool{Name: "db.read_rows", InputSchema: object}, true},
		"no name":         {plugins.ServerTool{InputSchema: object}, false},
		"name with space": {plugins.ServerTool{Name: "a b", InputSchema: object}, false},
		"no schema":       {plugins.ServerTool{Name: "a"}, false},
		"other schema":    {plugins.ServerTool{Name: "a", InputSchema: json.RawMessage(`{"type":"string"}`)}, false},
		"huge schema":     {plugins.ServerTool{Name: "a", InputSchema: json.RawMessage(`{"type":"object","x":"` + strings.Repeat("a", maxInputSchemaBytes) + `"}`)}, false},
	} {
		if got := ServerToolProblem(tc.tool); (got == "") != tc.ok {
			t.Errorf("%s: problem = %q", name, got)
		}
	}
}

func TestSelectAgentTools(t *testing.T) {
	same := plugins.AgentTool{Name: "plugin__a__x", PluginID: "a"}
	twin := plugins.AgentTool{Name: "plugin__a__x", PluginID: "b"}
	got := SelectAgentTools([]plugins.AgentTool{{Name: "plugin__c__z"}, same, twin, {Name: "plugin__b__y"}})
	if len(got) != 2 || got[0].Name != "plugin__b__y" || got[1].Name != "plugin__c__z" {
		t.Fatalf("got %+v", got)
	}
	var many []plugins.AgentTool
	for i := range 40 {
		many = append(many, plugins.AgentTool{Name: AgentToolName("a", strings.Repeat("t", i+1)), InputSchema: make([]byte, 32<<10)})
	}
	if got := SelectAgentTools(many); len(got) != 7 {
		t.Fatalf("%d tools with schemas of 32 KB fit in the list", len(got))
	}
}
