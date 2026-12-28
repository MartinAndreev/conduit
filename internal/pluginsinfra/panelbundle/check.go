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
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const maxPageBytes = 5 << 20

// Report is the result of a check. ContentHash identifies the checked files, so
// a caller that watches a folder can tell whether anything changed.
type Report struct {
	Manifest    plugins.Manifest `json:"manifest"`
	ContentHash string           `json:"content_hash"`
	Problems    []Problem        `json:"problems,omitempty"`
}

// OK reports whether every panel can be shown.
func (r Report) OK() bool { return !hasError(r.Problems) }

// Check reads a plugin folder the way the daemon does and builds its panels and
// renderers without running them. The error is about the manifest or the
// folder; mistakes in the source files are problems in the report.
func Check(ctx context.Context, dir string) (Report, error) {
	item, files, err := pluginsinfra.LoadPluginFiles(ctx, dir, plugins.SourceUserDir)
	if err != nil {
		return Report{}, err
	}
	report := Report{Manifest: item.Manifest, ContentHash: item.ContentHash}
	pages := map[string]bool{}
	for _, panel := range item.Manifest.Contributes.Panels {
		if panel.Kind == plugins.PanelHTML {
			pages[panel.Entry] = true
			continue
		}
		report.Problems = append(report.Problems, Build(files, panel.Entry).Problems...)
	}
	for _, renderer := range item.Manifest.Contributes.Renderers {
		pages[renderer.Entry] = true
	}
	for page := range pages {
		report.Problems = append(report.Problems, checkPage(files, page)...)
	}
	slices.SortFunc(report.Problems, compareProblems)
	report.Problems = slices.CompactFunc(report.Problems, func(a, b Problem) bool { return compareProblems(a, b) == 0 })
	return report, ctx.Err()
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
