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

func TestFieldsForOneChoice(t *testing.T) {
	kind := plugins.ConnectionField{ID: "kind", Label: "Kind", Type: plugins.FieldSelect, Required: true, Options: []plugins.ConnectionOption{{Value: "file", Label: "File"}, {Value: "server", Label: "Server"}}}
	when := func(id string, kind plugins.ConnectionFieldType, value string) plugins.ConnectionField {
		return plugins.ConnectionField{ID: id, Label: id, Type: kind, Required: true, ShowWhen: &plugins.ShowWhen{Field: "kind", Value: value}}
	}
	spec := plugins.ConnectionsSpec{Fields: []plugins.ConnectionField{
		kind, when("path", plugins.FieldText, "file"), when("host", plugins.FieldText, "server"), when("password", plugins.FieldSecret, "server"),
	}}
	backend := func(fields ...plugins.ConnectionField) *plugins.BackendLayerSpec {
		return &plugins.BackendLayerSpec{Transport: plugins.TransportStdioJSONRPC, Connections: &plugins.ConnectionsSpec{Fields: fields}}
	}
	if err := validateConnections(backend(spec.Fields...)); err != nil {
		t.Fatal(err)
	}
	for name, fields := range map[string][]plugins.ConnectionField{
		"a later field":     {when("path", plugins.FieldText, "file"), kind},
		"an unknown choice": {kind, when("path", plugins.FieldText, "tape")},
		"not a select":      {{ID: "kind", Label: "Kind", Type: plugins.FieldText}, when("path", plugins.FieldText, "file")},
	} {
		if err := validateConnections(backend(fields...)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	secrets := map[string]string{"password": "old secret"}
	values := map[string]any{"kind": "file", "path": "/a.db", "host": "left over"}
	DropHiddenSecrets(spec, values, secrets)
	got := DecideConnection(ConnectionFacts{Spec: spec, Name: "a", Fields: values, Secrets: secrets})
	if got.Kind != ConnectionValid || len(secrets) != 0 || len(got.Fields) != 2 || got.Fields["host"] != nil {
		t.Errorf("a file: %+v, secrets %v", got, secrets)
	}
	if got := DecideConnection(ConnectionFacts{Spec: spec, Name: "a", Fields: map[string]any{"kind": "server"}}); got.Kind != ConnectionFieldMissing || got.Field != "host" {
		t.Errorf("a server without a host: %+v", got)
	}
}

func TestFieldsForSeveralChoices(t *testing.T) {
	kind := plugins.ConnectionField{ID: "kind", Label: "Kind", Type: plugins.FieldSelect, Options: []plugins.ConnectionOption{{Value: "postgres", Label: "PostgreSQL"}, {Value: "mysql", Label: "MySQL"}, {Value: "sqlite", Label: "SQLite"}}}
	host := func(when plugins.ShowWhen) *plugins.BackendLayerSpec {
		field := plugins.ConnectionField{ID: "host", Label: "Host", Type: plugins.FieldText, Required: true, ShowWhen: &when}
		return &plugins.BackendLayerSpec{Transport: plugins.TransportStdioJSONRPC, Connections: &plugins.ConnectionsSpec{Fields: []plugins.ConnectionField{kind, field}}}
	}
	var servers plugins.ShowWhen
	if err := json.Unmarshal([]byte(`{"field":"kind","values":["postgres","mysql"]}`), &servers); err != nil {
		t.Fatal(err)
	}
	if err := validateConnections(host(servers)); err != nil {
		t.Fatal(err)
	}
	for name, when := range map[string]plugins.ShowWhen{
		"neither":           {Field: "kind"},
		"both":              {Field: "kind", Value: "mysql", Values: []string{"postgres"}},
		"an empty list":     {Field: "kind", Values: []string{}},
		"an unknown choice": {Field: "kind", Values: []string{"postgres", "oracle"}},
	} {
		if err := validateConnections(host(when)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	spec := *host(servers).Connections
	for _, choice := range []string{"postgres", "mysql"} {
		got := DecideConnection(ConnectionFacts{Spec: spec, Name: "a", Fields: map[string]any{"kind": choice}})
		if got.Kind != ConnectionFieldMissing || got.Field != "host" {
			t.Errorf("%s without a host: %+v", choice, got)
		}
	}
	got := DecideConnection(ConnectionFacts{Spec: spec, Name: "a", Fields: map[string]any{"kind": "sqlite", "host": "left over"}})
	if got.Kind != ConnectionValid || got.Fields["host"] != nil {
		t.Errorf("sqlite: %+v", got)
	}
}
