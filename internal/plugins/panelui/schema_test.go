package panelui

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaIsComplete(t *testing.T) {
	schema := Load()
	if schema.Limits.Nodes == 0 || schema.Limits.Depth == 0 || schema.Limits.Bytes == 0 || len(schema.Components) == 0 {
		t.Fatalf("schema = %+v", schema)
	}
	var check func(place string, value Type)
	check = func(place string, value Type) {
		switch value.Kind {
		case TypeString, TypeNumber, TypeBoolean, TypeNode:
		case TypeEnum:
			if len(value.Enum) == 0 {
				t.Errorf("%s has no values", place)
			}
		case TypeHandler:
			for _, arg := range value.Args {
				if arg == "object" && handlerObjects[place] == "" {
					t.Errorf("%s has an argument without a type for authors", place)
				}
			}
		case TypeArray:
			check(place, *value.Items)
		case TypeObject:
			for name, field := range value.Fields {
				check(place+"."+name, field)
			}
		case TypeRecord:
			check(place, *value.Values)
		case TypeRef:
			if _, ok := schema.Types[value.Ref]; !ok {
				t.Errorf("%s names the unknown type %q", place, value.Ref)
			}
		default:
			t.Errorf("%s has the unknown kind %q", place, value.Kind)
		}
	}
	for name, value := range schema.Types {
		check(name, value)
	}
	for name, component := range schema.Components {
		if component.Children != ChildrenNone && component.Children != ChildrenText && component.Children != ChildrenNodes {
			t.Errorf("%s has unknown children %q", name, component.Children)
		}
		for prop, value := range component.Props {
			check(name+"."+prop, value)
		}
	}
}

func TestTypeDefinitionsNameEveryComponent(t *testing.T) {
	text := TypeDefinitions("1.2.3")
	if !strings.Contains(text, "Conduit 1.2.3") || strings.Contains(text, componentsMark) || strings.Contains(text, "unknown;\n    }") {
		t.Fatal("the types were not filled in")
	}
	for name, component := range Load().Components {
		if !strings.Contains(text, "export const "+name+": Component<"+name+"Props>;") {
			t.Errorf("%s is missing", name)
		}
		_, props, _ := strings.Cut(text, "export interface "+name+"Props {\n")
		props, _, _ = strings.Cut(props, "\n  }\n")
		for prop := range component.Props {
			if !strings.Contains("\n"+props, "\n    "+prop+":") && !strings.Contains("\n"+props, "\n    "+prop+"?:") {
				t.Errorf("%s.%s is missing", name, prop)
			}
		}
	}
}

func TestTypeDefinitionsWorkInTypeScript(t *testing.T) {
	tsc, err := filepath.Abs("../../presentation/gui/frontend/node_modules/typescript/bin/tsc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tsc); err != nil {
		t.Skip("the packages of the interface are not installed")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../pluginsinfra/panelbundle/testdata/notes")); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"tsconfig.json":  TSConfig,
		"conduit.d.ts":   TypeDefinitions("1.2.3"),
		"package.json":   "{}",
		"mistakes.tsx":   mistakes,
		"everything.tsx": everything,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("node", tsc, "-p", dir)
	command.Dir = dir
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const mistakes = `import { Badge, definePanel, Input, Table, Tabs } from '@conduit/plugin';
// @ts-expect-error unknown value
export const a = <Badge tone="pink">x</Badge>;
// @ts-expect-error no className
export const b = <Badge className="x">x</Badge>;
// @ts-expect-error no HTML
export const c = <div />;
// @ts-expect-error a required prop is missing
export const d = <Tabs value="x" items={[]} />;
// @ts-expect-error a wrong argument
export const e = <Input onChange={(value: number) => console.log(value)} />;
// @ts-expect-error no children
export const f = <Table columns={[]} rows={[]}>x</Table>;
// @ts-expect-error an unknown editor
export const g = <Table columns={[{ id: 'a', header: 'A', editor: { type: 'color' } }]} rows={[]} />;
// @ts-expect-error a value can be NULL
export const h = <Table columns={[]} rows={[]} onEdit={({ value }) => value.trim()} />;
// @ts-expect-error not a component
definePanel('x');
`

const everything = `import {
  Badge, Code, definePanel, Fragment, Grid, host, HostError, Stack, Table, Tree, useCallback, useEffect, useInput, useMemo, useReducer, useRef, useState, useTheme,
  type Component, type Node, type TreeNode, type TableSort,
  CodeEditor, Diagram, type CodeRun, type CodeSelection, type TableCell, type TableEdit,
} from '@conduit/plugin';

const Row: Component<{ name: string; children?: Node }> = ({ name, children }) => <Badge>{name}{children}</Badge>;
function List() {
  return [<Row key={1} name="a" />, 'text', null];
}
const tree: TreeNode[] = [{ id: 'a', label: 'A', children: [{ id: 'b', label: 'B' }] }];

definePanel(function App() {
  const [sort, setSort] = useState<TableSort>({ column: 'a', direction: 'asc' });
  const [maybe, setMaybe] = useState<string>();
  const [count, bump] = useReducer((n: number, by: number) => n + by, 0);
  const latest = useRef<AbortController | null>(null);
  const label = useMemo(() => String(count), [count]);
  const go = useCallback(async () => {
    latest.current = new AbortController();
    try {
      const rows = await host.backend.call<{ id: string }[]>('db.query', { sql: 'select 1' }, { signal: latest.current.signal });
      setMaybe(rows[0]?.id);
    } catch (error) {
      if (error instanceof HostError) await host.toast({ text: error.code, tone: 'danger' });
    }
  }, []);
  useEffect(() => () => latest.current?.abort(), []);
  const theme = useTheme();
  const input = useInput<{ id: string }>();
  return (
    <>
      <Grid columns="auto"><List /></Grid>
      <Table
        columns={[{ id: 'a', header: 'A', sortable: true }]}
        rows={[{ id: '1', cells: { a: <Row name="x">{maybe}</Row> } }]}
        sort={sort}
        onSort={setSort}
        onOpen={() => go()}
        onLoadMore={() => bump(1)}
      />
      <Tree nodes={tree} />
      <Table
        columns={[{ id: 'a', header: 'A', editor: { type: 'select', nullable: true, options: [{ value: 'x', label: 'X' }] } }]}
        rows={[{ id: '1', cells: { a: 'x' }, values: { a: null }, tone: 'added', changed: ['a'], locked: [], loading: ['a'] }]}
        onEdit={(edit: TableEdit) => setMaybe(edit.value ?? edit.row)}
        onEditStart={({ column }: TableCell) => setMaybe(column)}
      />
      <CodeEditor
        language="postgresql"
        schema={{ 'public.users': ['id'] }}
        completions={[{ label: 'now', kind: 'function' }]}
        onRun={({ text, from, to }: CodeRun) => setMaybe(text.slice(from, to))}
        onSelection={({ from }: CodeSelection) => bump(from)}
      />
      <Diagram
        tables={[{ id: 'u', title: 'users', group: 'public', fields: [{ name: 'id', type: 'int', key: 'primary' }] }]}
        links={[{ from: { table: 'u', field: 'id' }, to: { table: 'u', field: 'id' } }]}
        selected={maybe}
        onSelect={setMaybe}
        onOpen={(id) => host.toast(id)}
        height={300}
      />
      <Code block>{label} {theme.colorScheme} {input?.id ?? ''}</Code>
      <Fragment><Stack>{[1, 2].map((n) => <Badge key={n}>{n}</Badge>)}</Stack></Fragment>
    </>
  );
});
`

func TestSchemaHasNoUnknownFields(t *testing.T) {
	decoder := json.NewDecoder(bytes.NewReader(JSON()))
	decoder.DisallowUnknownFields()
	var schema Schema
	if err := decoder.Decode(&schema); err != nil {
		t.Fatal(err)
	}
}
