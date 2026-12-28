package panelbundle

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/panelui"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const maxPageBytes = 5 << 20

// CheckFolder reads a plugin folder the way the daemon does, builds its panels
// and renderers without running them, and lists the mistakes. The plugin works
// only without mistakes. The installer, the development mode and
// `conduit plugin check` all ask here.
func CheckFolder(ctx context.Context, dir string) (pluginsinfra.DiscoveredPlugin, []string, []plugins.BuildProblem) {
	item, files, warnings, err := pluginsinfra.LoadPluginFiles(ctx, dir, plugins.SourceDev)
	if err != nil {
		return pluginsinfra.DiscoveredPlugin{}, warnings, []plugins.BuildProblem{pluginsinfra.DescribeLoadError(dir, err)}
	}
	var mistakes []plugins.BuildProblem
	for _, problem := range checkPanels(files, item.Manifest.Contributes) {
		if problem.Severity != SeverityError {
			warnings = append(warnings, problem.String())
			continue
		}
		mistakes = append(mistakes, plugins.BuildProblem{File: problem.File, Line: problem.Line, Column: problem.Column, Message: problem.Message})
	}
	return item, warnings, mistakes
}

func checkPanels(files Files, contributes plugins.Contributions) []Problem {
	var problems []Problem
	pages := map[string]bool{}
	for _, panel := range contributes.Panels {
		if panel.Kind == plugins.PanelHTML {
			pages[panel.Entry] = true
			continue
		}
		problems = append(problems, Build(files, panel.Entry).Problems...)
	}
	for _, panel := range contributes.Panels {
		if panel.Icon != "" && !slices.Contains(panelui.Icons(), panel.Icon) {
			problems = append(problems, Problem{Severity: SeverityWarning, File: "plugin.json", Message: fmt.Sprintf("panel %q: there is no icon %q; `conduit plugin docs icons` lists them", panel.ID, panel.Icon)})
		}
	}
	for _, renderer := range contributes.Renderers {
		pages[renderer.Entry] = true
	}
	for page := range pages {
		problems = append(problems, checkPage(files, page)...)
	}
	slices.SortFunc(problems, compareProblems)
	return slices.CompactFunc(problems, func(a, b Problem) bool { return compareProblems(a, b) == 0 })
}

func compareProblems(a, b Problem) int {
	if order := strings.Compare(a.File, b.File); order != 0 {
		return order
	}
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	if a.Column != b.Column {
		return a.Column - b.Column
	}
	return strings.Compare(a.Message, b.Message)
}

var (
	commentRe    = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptRe     = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script`)
	scriptSrcRe  = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	scriptTypeRe = regexp.MustCompile(`(?i)\btype\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// checkPage finds the scripts of an html page that the browser would refuse.
func checkPage(files Files, page string) []Problem {
	source, err := files.Read(page, maxPageBytes)
	if err != nil {
		return []Problem{{Severity: SeverityError, File: page, Message: err.Error()}}
	}
	// Spaces in place of comments keep the positions.
	source = commentRe.ReplaceAllFunc(source, func(comment []byte) []byte {
		return bytes.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, comment)
	})
	var problems []Problem
	for _, match := range scriptRe.FindAllSubmatchIndex(source, -1) {
		report := func(severity Severity, format string, args ...any) {
			line := 1 + bytes.Count(source[:match[0]], []byte("\n"))
			column := match[0] - bytes.LastIndexByte(source[:match[0]], '\n')
			problems = append(problems, Problem{Severity: severity, File: page, Line: line, Column: column, Message: fmt.Sprintf(format, args...)})
		}
		attributes := source[match[2]:match[3]]
		kind := strings.ToLower(attribute(scriptTypeRe, attributes))
		src := attribute(scriptSrcRe, attributes)
		switch {
		case kind == "importmap":
			report(SeverityError, "a page cannot have its own import map; use relative paths")
		case kind != "" && kind != "module" && kind != "text/javascript":
		case src == "":
			if len(bytes.TrimSpace(source[match[4]:match[5]])) > 0 {
				report(SeverityError, "scripts inside the page do not run; move this one to a file")
			}
		case strings.HasPrefix(src, "/"), strings.Contains(src, ":"):
			report(SeverityError, "cannot load %q: use a relative path to a file of the plugin", src)
		default:
			src, _, _ = strings.Cut(src, "?")
			problems = append(problems, checkScript(files, page, src, kind == "module", report)...)
		}
	}
	return problems
}

func checkScript(files Files, page, src string, module bool, report func(Severity, string, ...any)) []Problem {
	name := path.Join(path.Dir(page), src)
	found, ok := files.Resolve(name)
	switch {
	case !ok:
		report(SeverityError, "cannot load %q: there is no such file in the plugin folder", src)
		return nil
	case rules.DecidePanelAsset(name).Kind != rules.PanelAssetAllowed:
		report(SeverityError, "cannot load %q: %s", src, rules.DecidePanelAsset(name).Reason)
		return nil
	case !runsInPage(found):
		report(SeverityError, "cannot load %q: only .js, .mjs and .ts files run in a page", src)
		return nil
	case !module:
		return nil
	}
	resolver := &resolver{files: files, entry: found, inPage: true, startup: "import " + quoteJS("./"+found) + ";\n"}
	return resolver.build("conduit:startup").Problems
}

func attribute(re *regexp.Regexp, attributes []byte) string {
	match := re.FindSubmatch(attributes)
	if match == nil {
		return ""
	}
	return strings.TrimSpace(string(bytes.Join(match[1:], nil)))
}
