package panelui

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

//go:embed author.d.ts
var authorTypes string

// TSConfig is a tsconfig.json for the sources of a plugin. Only the editor and
// tsc of the author read it; Conduit does not.
const TSConfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "allowJs": true,
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "bundler",
    "allowImportingTsExtensions": true,
    "lib": ["ES2022", "DOM"],
    "types": [],
    "jsx": "react-jsx",
    "jsxImportSource": "@conduit/plugin"
  },
  "include": ["**/*"]
}
`

const componentsMark = "  // <components>\n"

// handlerObjects names the types of handler arguments that the schema only
// calls "object".
var handlerObjects = map[string]string{"Table.onSort": "TableSort"}

// TypeDefinitions returns the TypeScript types of `@conduit/plugin` and
// `@conduit/plugin/html` for one version of Conduit. They need no package: a
// plugin keeps them in a .d.ts file next to its sources.
func TypeDefinitions(version string) string {
	header := fmt.Sprintf("// Types for plugins of Conduit %s. `conduit plugin` writes this file; do not edit it.\n\n", version)
	return header + strings.Replace(authorTypes, componentsMark, componentTypes(Load()), 1)
}

func componentTypes(schema Schema) string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(schema.Types)) {
		fmt.Fprintf(&out, "  export interface %s %s\n\n", name, typeText(schema.Types[name], name, "  "))
	}
	for _, name := range slices.Sorted(maps.Keys(schema.Components)) {
		component := schema.Components[name]
		fmt.Fprintf(&out, "  export interface %sProps {\n", name)
		for _, prop := range sortedFields(component.Props) {
			writeField(&out, prop, component.Props[prop], name+"."+prop, "    ")
		}
		switch component.Children {
		case ChildrenNodes:
			out.WriteString("    children?: Node;\n")
		case ChildrenText:
			out.WriteString("    children?: string | number | (string | number)[];\n")
		}
		fmt.Fprintf(&out, "  }\n  export const %s: Component<%sProps>;\n\n", name, name)
	}
	return out.String()
}

// sortedFields puts the required fields first.
func sortedFields(fields map[string]Type) []string {
	names := slices.Sorted(maps.Keys(fields))
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case fields[a].Required == fields[b].Required:
			return 0
		case fields[a].Required:
			return -1
		}
		return 1
	})
	return names
}

func writeField(out *strings.Builder, name string, t Type, place, indent string) {
	optional := "?"
	if t.Required {
		optional = ""
	}
	fmt.Fprintf(out, "%s%s%s: %s;\n", indent, name, optional, typeText(t, place, indent))
}

func typeText(t Type, place, indent string) string {
	switch t.Kind {
	case TypeString, TypeNumber, TypeBoolean:
		return string(t.Kind)
	case TypeEnum:
		var values []string
		for _, value := range t.Enum {
			raw, _ := json.Marshal(value)
			values = append(values, string(raw))
		}
		return strings.Join(values, " | ")
	case TypeNode:
		return "Node"
	case TypeRef:
		return t.Ref
	case TypeArray:
		item := typeText(*t.Items, place, indent)
		if strings.Contains(item, " | ") && !strings.HasPrefix(item, "{") {
			item = "(" + item + ")"
		}
		return item + "[]"
	case TypeRecord:
		return "Record<string, " + typeText(*t.Values, place, indent) + ">"
	case TypeObject:
		var out strings.Builder
		out.WriteString("{\n")
		for _, name := range sortedFields(t.Fields) {
			writeField(&out, name, t.Fields[name], place+"."+name, indent+"  ")
		}
		out.WriteString(indent + "}")
		return out.String()
	case TypeHandler:
		return handlerText(t.Args, place)
	}
	return "unknown"
}

func handlerText(args []string, place string) string {
	var params []string
	for i, arg := range args {
		if arg == "object" {
			arg = handlerObjects[place]
		}
		name := "value"
		if len(args) > 1 {
			name = fmt.Sprintf("value%d", i+1)
		}
		params = append(params, name+": "+arg)
	}
	return "(" + strings.Join(params, ", ") + ") => void | Promise<void>"
}
