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
