package pluginsinfra

import (
	"slices"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestUnknownFields(t *testing.T) {
	raw := `{"$schema": "x", "id": "a.b", "colour": 1, "backend": {
		"methods": [{"name": "a"}, {"name": "b", "acess": "read"}],
		"connections": {"fields": [{"id": "x", "placeholder": "", "options": ["one", {"value": "two", "text": "2"}], "default": {"any": 1}}]}
	}, "contributes": {"tools": [{"name": "t", "input_schema": {"type": "object", "own": true}}]}}`
	want := []string{
		"backend.connections.fields[0].options[1].text", "backend.connections.fields[0].placeholder",
		"backend.methods[1].acess", "colour",
	}
	if got := unknownFields([]byte(raw), plugins.Manifest{}); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
