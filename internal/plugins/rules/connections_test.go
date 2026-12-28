package rules

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestDecideConnection(t *testing.T) {
	valid := func() ConnectionFacts {
		return ConnectionFacts{
			Spec: *fullManifest().Backend.Connections, Name: "Production",
			Fields:  map[string]any{"host": "db.local", "port": 5433.0, "tls": false, "kind": "pg"},
			Secrets: map[string]string{"password": "hunter22"},
			Others:  []string{"Staging"},
		}
	}
	for name, tc := range map[string]struct {
		change func(*ConnectionFacts)
		kind   ConnectionKind
		field  string
	}{
		"complete":              {func(*ConnectionFacts) {}, ConnectionValid, ""},
		"optional left out":     {func(f *ConnectionFacts) { f.Fields = map[string]any{"host": "a", "kind": ""} }, ConnectionValid, ""},
		"private key":           {func(f *ConnectionFacts) { f.Secrets["password"] = "-----BEGIN\nabc\n-----END" }, ConnectionValid, ""},
		"no name":               {func(f *ConnectionFacts) { f.Name = " " }, ConnectionNameInvalid, ""},
		"name of another":       {func(f *ConnectionFacts) { f.Name = "staging" }, ConnectionNameTaken, ""},
		"too many":              {func(f *ConnectionFacts) { f.Others = make([]string, MaxConnections) }, ConnectionTooMany, ""},
		"required missing":      {func(f *ConnectionFacts) { f.Fields["host"] = "  " }, ConnectionFieldMissing, "host"},
		"secret missing":        {func(f *ConnectionFacts) { f.Secrets = nil }, ConnectionFieldMissing, "password"},
		"secret too short":      {func(f *ConnectionFacts) { f.Secrets["password"] = "abc" }, ConnectionFieldInvalid, "password"},
		"secret too long":       {func(f *ConnectionFacts) { f.Secrets["password"] = strings.Repeat("a", 2001) }, ConnectionFieldInvalid, "password"},
		"secret with a control": {func(f *ConnectionFacts) { f.Secrets["password"] = "abcd\x00" }, ConnectionFieldInvalid, "password"},
		"number as text":        {func(f *ConnectionFacts) { f.Fields["port"] = "5432" }, ConnectionFieldInvalid, "port"},
		"switch as text":        {func(f *ConnectionFacts) { f.Fields["tls"] = "yes" }, ConnectionFieldInvalid, "tls"},
		"other option":          {func(f *ConnectionFacts) { f.Fields["kind"] = "mysql" }, ConnectionFieldInvalid, "kind"},
		"hidden characters":     {func(f *ConnectionFacts) { f.Fields["host"] = "db\u202elacol" }, ConnectionFieldInvalid, "host"},
		"unknown field":         {func(f *ConnectionFacts) { f.Fields["path"] = "/" }, ConnectionFieldUnknown, "path"},
		"unknown secret":        {func(f *ConnectionFacts) { f.Secrets["token"] = "abcdef" }, ConnectionFieldUnknown, "token"},
		"secret among fields":   {func(f *ConnectionFacts) { f.Fields["password"] = "hunter22" }, ConnectionFieldUnknown, "password"},
	} {
		t.Run(name, func(t *testing.T) {
			facts := valid()
			tc.change(&facts)
			got := DecideConnection(facts)
			if got.Kind != tc.kind || got.Field != tc.field || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s for %q", got, tc.kind, tc.field)
			}
			if strings.Contains(got.Reason, "hunter22") {
				t.Fatalf("the reason has the secret: %s", got.Reason)
			}
		})
	}
}

func TestDecideConnectionAccess(t *testing.T) {
	for name, tc := range map[string]struct {
		wanted            plugins.AccessMode
		offered, confirms bool
		want              ConnectionAccessKind
	}{
		"read":                  {plugins.AccessRead, false, false, ConnectionReadOnly},
		"write, confirmed":      {plugins.AccessWrite, true, true, ConnectionReadWrite},
		"write, not confirmed":  {plugins.AccessWrite, true, false, ConnectionNotConfirmed},
		"write, plugin has not": {plugins.AccessWrite, false, true, ConnectionWriteDenied},
		"nonsense":              {"admin", true, true, ConnectionAccessInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecideConnectionAccess(ConnectionAccessFacts{
				Spec: plugins.ConnectionsSpec{AllowWriteToggle: tc.offered}, Wanted: tc.wanted, Confirmed: tc.confirms,
			})
			if got.Kind != tc.want || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestWritingEndsWhenTheConnectionLeadsElsewhere(t *testing.T) {
	before := plugins.Connection{Access: plugins.AccessWrite, Fields: map[string]any{"host": "test"}}
	if got := AccessAfterEdit(before, map[string]any{"host": "test"}); got != plugins.AccessWrite {
		t.Fatalf("a new name turned writing off: %s", got)
	}
	if got := AccessAfterEdit(before, map[string]any{"host": "production"}); got != plugins.AccessRead {
		t.Fatalf("writing stayed on for another host: %s", got)
	}
	if got := ConnectionAccess(plugins.ConnectionsSpec{}, plugins.AccessWrite); got != plugins.AccessRead {
		t.Fatalf("writing stayed on after the plugin stopped offering it: %s", got)
	}
}

func TestConnectionOptionForms(t *testing.T) {
	var got []plugins.ConnectionOption
	if err := json.Unmarshal([]byte(`["pg",{"value":"my","label":"MySQL"},{"value":"lite"}]`), &got); err != nil {
		t.Fatal(err)
	}
	want := []plugins.ConnectionOption{{Value: "pg", Label: "pg"}, {Value: "my", Label: "MySQL"}, {Value: "lite", Label: "lite"}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("options = %+v, want %+v", got, want)
		}
	}
}
