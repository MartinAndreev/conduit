# Panels

Every panel runs apart from Conduit. It has no cookies, no `localStorage` and no access to the app, and its code cannot
load or send anything over the network directly. It reaches Conduit only through `host`.

Choose `components` unless you need your own drawing. Such a panel looks like Conduit, follows its theme and cannot
freeze the window.

## A panel with components

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.files",
  "name": "File size",
  "version": "1.0.0",
  "execution": "sandboxed-ui",
  "permissions": ["files.read"],
  "contributes": {
    "panels": [
      { "id": "main", "title": "File size", "icon": "file-text", "location": "right", "kind": "components", "entry": "panel.tsx" }
    ]
  }
}
```

```tsx file=panel.tsx
import { Button, Callout, HostError, Input, Row, Stack, Table, definePanel, host, useState } from "@conduit/plugin";

interface Item {
  path: string;
  size: number;
}

function Panel() {
  const [path, setPath] = useState("");
  const [items, setItems] = useState<Item[]>([]);
  const [problem, setProblem] = useState("");

  async function add() {
    setProblem("");
    try {
      const { size } = await host.files.read(path);
      setItems((before) => [...before, { path, size }]);
      setPath("");
    } catch (error) {
      setProblem(error instanceof HostError && error.code === "file_not_found" ? `There is no ${path}` : String(error));
    }
  }

  return (
    <Stack gap="md">
      <Row gap="sm">
        <Input value={path} onChange={setPath} onSubmit={add} placeholder="src/main.go" />
        <Button tone="primary" icon="plus" onClick={add} disabled={!path}>
          Add
        </Button>
      </Row>
      {problem && <Callout tone="danger">{problem}</Callout>}
      <Table
        columns={[
          { id: "path", header: "File" },
          { id: "size", header: "Bytes", align: "end" },
        ]}
        rows={items.map((item) => ({ id: item.path, cells: { path: item.path, size: item.size } }))}
        empty="No files yet"
      />
    </Stack>
  );
}

export default definePanel(Panel);
```

- Import only `@conduit/plugin` and files of the plugin with a relative path. There are no npm packages. Copy a library
  into the folder when you need one.
- Hooks: `useState`, `useReducer`, `useEffect`, `useMemo`, `useCallback`, `useRef`, `useTheme`, `useInput`.
- There are no HTML tags, `className` or `style`. `conduit plugin docs types` lists all components and their props.
- Give the items of a list a `key`.
- A panel shows up to 5000 components, 32 levels deep, 2 MB. Plain text in the cells of a `Table` does not count, a
  `Badge` in a cell does. For more rows use `hasMore` and `onLoadMore`.
- Conduit stops a panel that does not answer for 5 seconds and offers to start it again.

## A table that can be edited

Give a column an `editor` and the user edits its cells in place. Save this as `people.tsx` and name it in `entry`:

```tsx file=people.tsx
import { Table, definePanel, host, useState } from "@conduit/plugin";

interface Person {
  id: string;
  name: string | null;
  role: string;
  salary: string;
}

function People() {
  const [people, setPeople] = useState<Person[]>([
    { id: "1", name: "Ann", role: "admin", salary: "5200.00" },
    { id: "2", name: null, role: "user", salary: "4100.50" },
  ]);
  const [edited, setEdited] = useState<string[]>([]);

  return (
    <Table
      columns={[
        { id: "name", header: "Name", editor: { type: "text", nullable: true } },
        { id: "role", header: "Role", editor: { type: "select", options: [{ value: "admin", label: "Administrator" }, { value: "user", label: "User" }] } },
        { id: "salary", header: "Salary", align: "end", editor: { type: "number" } },
      ]}
      rows={people.map((person) => ({
        id: person.id,
        cells: { name: person.name ?? "", role: person.role, salary: person.salary },
        values: { name: person.name },
        tone: edited.includes(person.id) ? "changed" : undefined,
      }))}
      onEdit={async ({ row, column, value }) => {
        setPeople((before) => before.map((person) => (person.id === row ? { ...person, [column]: value } : person)));
        setEdited((before) => [...before, row]);
        await host.toast(`${column} is now ${value ?? "NULL"}`);
      }}
    />
  );
}

export default definePanel(People);
```

- `type` is `text`, `multiline`, `number`, `boolean`, `select`, `date`, `time`, `datetime` or `json`.
- A double click, or Enter or F2 on a cell, opens the editor. Enter saves, Escape cancels, Tab saves and goes to the next
  cell, a click elsewhere saves. `multiline` and `json` open a window. In `multiline` Shift + Enter starts a new
  line, in `json` Enter does, and Ctrl or Cmd + Enter saves. A `text` with line breaks opens the window too.
- `onEdit` comes only when the value changed. The table keeps nothing: send new `rows`, or the old value is shown again.
- `old` in `onEdit` is what the user saw when they began to type. New `rows` do not close an open editor, so the cell can
  have another value by then, and the row can even be gone from them. Compare `old` with what your source has now, or you
  write over a change of somebody else. The editor warns about it too.
- `rows[].values` is the raw text for the editor, when the cell shows something else. `null` is NULL, and the cell says
  so. With `nullable` the user can set NULL, by a button or by Ctrl or Cmd + Alt + N.
- A `number` stays the text that was typed, so big integers and `0.10` stay exact. What is not a number is refused.
- A `boolean` gives `"true"` or `"false"`. `t`, `f`, `1` and `0` are understood.
- Dates and times are typed as text and not checked, so your database sees exactly what the user wrote. Keep the full
  text, with microseconds and time zone, in `values`.
- `json` that is not valid is not saved.
- In a row, `tone` marks it `added`, `changed` or `removed`, `changed` highlights columns and `locked` names columns
  that cannot be edited. For a value that is still loading, name the column in `loading`: the editor waits. `onEditStart`
  tells you which cell was opened, so you can load it then. Put a column in `loading` before it is opened when its `values`
  are not whole, or the user can save the shortened text.
- An editable cell does not call `onOpen`. Give the table a column without an editor when rows have to open.

## A code editor

`CodeEditor` knows `sql`, `postgresql`, `mysql`, `sqlite`, `json`, `javascript` and more.

- `onRun` gets `{ text, from, to }` on Ctrl or Cmd + Enter. `from` and `to` are the selection, and equal for the cursor.
  `onSubmit` is not called then. `onSelection` tells where the selection is while it moves.
- `completions` are your own suggestions, up to 5000: `{ label, kind, detail }`.
- For SQL, `schema` is `{ "users": ["id", "name"], "audit.log": ["at"] }`. Columns are suggested also after an alias.

## A diagram

`Diagram` draws tables and their keys. It places the boxes itself, and the user zooms, moves around and drags boxes.

```text
<Diagram
  tables={[
    { id: "users", title: "users", fields: [{ name: "id", type: "int", key: "primary" }] },
    { id: "orders", title: "orders", group: "shop", fields: [{ name: "user_id", type: "int", key: "foreign" }] },
  ]}
  links={[{ from: { table: "orders", field: "user_id" }, to: { table: "users", field: "id" } }]}
  selected={selected}
  onSelect={setSelected}
  onOpen={(id) => host.toast(id)}
  height={500}
/>
```

It shows up to 200 tables and 60 fields of each. A link to a table that is not there is left out.

## Commands

| Command | What it does | Permission |
|---|---|---|
| `host.files.read(path, { encoding })` | a file of the project, up to 32 MB, as `utf8` or `base64` | `files.read` |
| `host.backend.call(method, params, { signal })` | a method of your process | in `backend.methods` |
| `host.storage.get(key)`, `.set(key, value)` | JSON that stays between sessions; `null` deletes. 256 KB a value, 5 MB in total | |
| `host.clipboard.write(text)` | copies text | `clipboard.write` |
| `host.chat.compose(text)` | puts text in the message box | `chat.compose` |
| `host.openExternal(url)` | opens a web address, after the user agrees | |
| `host.toast(text)` or `host.toast({ text, tone })` | a short notice | |
| `host.confirm({ title, text, confirmLabel, danger })` | asks yes or no, and keeps the lines of `text` | |

Never put passwords in `host.storage`. Use connections, see `conduit plugin docs process`.

A failed command throws a `HostError` with a stable `code`:

| Code | Why |
|---|---|
| `permission_denied` | the manifest does not have the permission |
| `method_not_declared` | the method is not in `backend.methods` |
| `no_project` | no project is open |
| `file_not_found`, `file_not_text`, `file_protected`, `too_large` | the file |
| `invalid_request`, `invalid_params` | wrong parameters |
| `rate_limited` | too many calls |
| `plugin_unavailable`, `plugin_crashed` | the process does not run |
| `plugin_error` | your process answered with an error; `message` is its text |
| `timeout`, `cancelled` | the call took too long, or your `signal` stopped it. Work that had already started may still be done, so check after you stop a change |
| `session_ended` | the plugin was turned off or changed |

## A panel with its own page

`kind: "html"` loads your page, with your CSS, canvas and WebGL.

```json file=html/plugin.json
{
  "schema_version": 2,
  "id": "acme.clock",
  "name": "Clock",
  "version": "1.0.0",
  "execution": "sandboxed-ui",
  "contributes": {
    "panels": [{ "id": "main", "title": "Clock", "icon": "clock", "location": "center", "kind": "html", "entry": "index.html" }]
  }
}
```

```html file=html/index.html
<!doctype html>
<meta charset="utf-8" />
<link rel="stylesheet" href="style.css" />
<p id="time"></p>
<script type="module" src="main.ts"></script>
```

```css file=html/style.css
body {
  margin: 16px;
  color: var(--foreground);
  background: var(--background);
}
```

```ts file=html/main.ts
import { connect } from "@conduit/plugin/html";

const conduit = await connect();
const time = document.getElementById("time")!;

setInterval(() => (time.textContent = new Date().toLocaleTimeString(conduit.locale)), 1000);
conduit.onTheme((theme) => conduit.log(`The theme is ${theme.colorScheme}`));
```

- `connect()` returns the commands from above directly: `conduit.toast(…)`, `conduit.files.read(…)`.
- The colors of the theme are on the page as CSS variables, see below.
- Scripts have to be files, not text in the page. Import with the full file name: `./draw.ts`, not `./draw`.
- A page loads only files of the plugin folder, and `blob:` and `data:` addresses. Nothing comes from the internet, also
  not fonts and images.
- Scripts come only from files, not from `blob:` or `data:`. A worker can start from a `blob:`, and use `importScripts`
  or `import()` for files of the plugin.
- A script file cannot give `globalThis` or, outside a module, `Object` another meaning. Conduit refuses to run it.
- WebRTC does not work.
- WebAssembly does not work.
- An endless loop here freezes the whole window of Conduit. Do long work in small steps.

### What a page can still leak

The browser looks up the name of a host before it asks whether a page may connect to it, for example for
`<link rel="preconnect">`. Nothing in a browser stops that. So a hostile page can send out small pieces of what it reads,
written in the names of hosts. A panel with `components` cannot do this. Someone who allows a plugin with its own page and
`files.read` has to trust its author, so use `components` when you can.

### Colors and fonts

| For | Variables |
|---|---|
| surfaces and their text | `--background`, `--foreground`, `--card`, `--popover`, `--primary`, `--secondary`, `--muted`, `--accent`, each with `-foreground` |
| states | `--destructive`, `--success`, `--warning` |
| lines and shape | `--border`, `--input`, `--ring`, `--radius`, `--panel` |
| charts | `--chart-1` to `--chart-5`, `--diagram-line` |
| text | `--font-sans`, `--font-mono`, `--conduit-chat-font-size`, `--conduit-code-font-size` |

Conduit has only a dark theme now. Use the variables and `theme.colorScheme`, and a light one will work too.
