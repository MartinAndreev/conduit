// Package scaffold writes new plugins from the templates that are part of Conduit.
package scaffold

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

//go:embed templates common
var templates embed.FS

const templatesDir = "templates"

// Options describe the new plugin. An empty ID or Name comes from the folder.
type Options struct {
	Template string
	ID       string
	Name     string
}

// Templates lists the names that Create accepts.
func Templates() []string {
	entries, err := templates.ReadDir(templatesDir)
	if err != nil {
		panic(err) // The templates are part of the program.
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

var (
	notInIDRe = regexp.MustCompile(`[^a-z0-9]+`)
	// The name goes into JSON, HTML and JavaScript, so it has no quotes or tags.
	plainNameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N} ._+()&#-]*$`)
	idRe        = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]+$`)
)

// Create writes a plugin to dir, which has to be new or empty, and returns what
// it wrote as Conduit reads it.
func Create(ctx context.Context, dir string, options Options) (pluginsinfra.DiscoveredPlugin, error) {
	var none pluginsinfra.DiscoveredPlugin
	if !slices.Contains(Templates(), options.Template) {
		return none, fmt.Errorf("unknown template %q; use one of %s", options.Template, strings.Join(Templates(), ", "))
	}
	source, err := fs.Sub(templates, path.Join(templatesDir, options.Template))
	if err != nil {
		return none, err
	}
	common, err := fs.Sub(templates, "common")
	if err != nil {
		return none, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return none, err
	}
	options = withDefaults(options, filepath.Base(dir))
	if !idRe.MatchString(options.ID) {
		return none, fmt.Errorf("%q is not a plugin id; use small Latin letters, digits, dots and dashes, like acme.database", options.ID)
	}
	if !plainNameRe.MatchString(options.Name) {
		return none, fmt.Errorf("%q is not a plugin name; use letters, digits and spaces", options.Name)
	}

	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return none, err
	}
	if len(entries) > 0 {
		return none, fmt.Errorf("%s is not empty", dir)
	}
	names := strings.NewReplacer("__PLUGIN_ID__", options.ID, "__PLUGIN_NAME__", options.Name)
	for _, files := range []fs.FS{source, common} {
		if err := write(files, dir, names); err != nil {
			return none, err
		}
	}
	if options.Template != "language" {
		for name, content := range map[string]string{"conduit.d.ts": panelui.TypeDefinitions(buildinfo.Version()), "tsconfig.json": panelui.TSConfig} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				return none, err
			}
		}
	}
	item, _, problems := panelbundle.CheckFolder(ctx, dir)
	if len(problems) > 0 {
		return none, fmt.Errorf("the new plugin has a mistake in %s: %s", problems[0].File, problems[0].Message)
	}
	return item, nil
}

func withDefaults(options Options, folder string) Options {
	if options.ID == "" {
		options.ID = strings.Trim(notInIDRe.ReplaceAllString(strings.ToLower(folder), "-"), "-")
	}
	if options.Name == "" {
		words := strings.Fields(strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(folder))
		options.Name = strings.Join(words, " ")
		if first, size := firstRune(options.Name); size > 0 {
			options.Name = strings.ToUpper(first) + options.Name[size:]
		}
	}
	return options
}

func firstRune(s string) (string, int) {
	for index, r := range s {
		return string(r), index + len(string(r))
	}
	return "", 0
}

func write(source fs.FS, dir string, names *strings.Replacer) error {
	return fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, writeErr := names.WriteString(file, string(raw))
		return errors.Join(writeErr, file.Close())
	})
}
