// Package plugindocs is the documentation for authors of plugins. The files are
// for people on GitHub and for `conduit plugin docs`, which agents read too.
package plugindocs

import (
	"embed"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
)

//go:embed *.md
var texts embed.FS

const (
	// Start is the topic that names all others.
	Start = "start"
	// Types is a file for the plugin folder and not a text.
	Types = "types"
	icons = "icons"
)

// Topics lists the topics in the order to read them.
func Topics() []string {
	return []string{Start, "manifest", "panels", "viewers", "process", "events", "languages", "publish", Types, icons}
}

// Topic returns one text for a version of Conduit.
func Topic(name, version string) (string, error) {
	switch name {
	case Types:
		return panelui.TypeDefinitions(version), nil
	case icons:
		return strings.Join(panelui.Icons(), "\n") + "\n", nil
	case "html":
		// The name of a template, whose page is described with the panels.
		name = "panels"
	}
	raw, err := texts.ReadFile(name + ".md")
	if err != nil {
		return "", fmt.Errorf("unknown topic %q; use one of %s", name, strings.Join(Topics(), ", "))
	}
	return string(raw), nil
}
