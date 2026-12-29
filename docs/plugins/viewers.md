# Viewers for files

A viewer is an HTML page that shows a type of file. It opens from the file tree, from attachments, and in the chat when
an agent shows a file.

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.csv",
  "name": "CSV viewer",
  "version": "1.0.0",
  "execution": "sandboxed-ui",
  "contributes": {
    "renderers": [{ "id": "csv", "title": "Table", "kind": "table", "extensions": [".csv"], "entry": "viewer.html" }]
  }
}
```

```html file=viewer.html
<!doctype html>
<meta charset="utf-8" />
<table id="table"></table>
<script type="module" src="viewer.ts"></script>
```

```ts file=viewer.ts
import { connect, type RendererInput } from "@conduit/plugin/html";

const conduit = await connect();
const table = document.getElementById("table") as HTMLTableElement;

function show(input: RendererInput | null) {
  table.replaceChildren();
  if (typeof input?.content !== "string") return;
  for (const line of input.content.split("\n").slice(0, 1000)) {
    const row = table.insertRow();
    for (const cell of line.split(",")) row.insertCell().textContent = cell;
  }
  conduit.resize(table.offsetHeight + 16);
}

show(conduit.input);
conduit.onInput(show);
```

| Field | Rules |
|---|---|
| `extensions` | the files that it opens, with the dot |
| `kind` | a word for the type of content, like `model3d`. Agents can name it to choose between viewers |
| `binary` | `true`: `input.content` is an `ArrayBuffer`. Otherwise it is text |
| `entry` | an `.html` file |

- The viewer gets the opened file, up to 32 MB. It needs no permission for it.
- In an editor tab `onInput` runs again when the file changes on the disk. It can also bring the same file again.
- In a chat the file stays as it was when the card opened. `resize(height)` sets the height there, up to 720.
- Let the wheel scroll the chat until the user clicks the viewer.
- A viewer that is not on the screen may be closed at any time and starts again from the beginning. Keep nothing in it.
- Put text from the file in `textContent`, not in `innerHTML`.
- All rules for panels with their own page apply, see `conduit plugin docs panels`. Its code cannot load or send anything
  directly, but a hostile viewer could still leak small pieces of the file through the names of hosts that it looks up.

## In a chat

Agents learn from Conduit which files they can show. They write this on its own line, with the path from the root of the
project. You can type it in a message too:

```
::conduit-file{path="data/prices.csv" title="Prices" kind="table"}
```

`title` and `kind` are optional.
