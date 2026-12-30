# A process, agent tools and connections

A plugin with `backend` runs a program of its own with all rights of the user. Use it only when a panel is not enough:
a database, a device, another program.

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.notes",
  "name": "Notes",
  "version": "1.0.0",
  "execution": "trusted-process",
  "backend": {
    "transport": "stdio_jsonrpc",
    "command": "node",
    "args": ["server.mjs"],
    "methods": [
      { "name": "notes.list", "access": "read" },
      { "name": "notes.add", "access": "write", "timeout_ms": 20000 }
    ],
    "connections": {
      "allow_write_toggle": true,
      "fields": [
        { "id": "address", "label": "Address", "type": "text", "required": true },
        { "id": "token", "label": "Token", "type": "secret" }
      ]
    }
  },
  "contributes": {
    "tools": [
      {
        "name": "add_note",
        "description": "Adds a note to a connection",
        "access": "write",
        "method": "notes.add",
        "input_schema": {
          "type": "object",
          "properties": { "connection": { "type": "string" }, "text": { "type": "string" } },
          "required": ["connection", "text"]
        }
      }
    ]
  }
}
```

```js file=server.mjs
import { createInterface } from "node:readline";

const connections = new Map();
const notes = [];

const methods = {
  "health.ping": () => ({ ok: true }),
  "connections.open": (connection) => {
    connections.set(connection.id, connection);
    return {};
  },
  "connections.close": ({ id }) => {
    connections.delete(id);
    return {};
  },
  "notes.list": () => notes,
  "notes.add": ({ connection: id, text }) => {
    const connection = connections.get(id);
    if (!connection) throw new Error("There is no such connection");
    if (connection.access !== "write") throw new Error(`${connection.name} is only for reading`);
    notes.push(text);
    return { count: notes.length };
  },
};

for await (const line of createInterface({ input: process.stdin })) {
  const { id, method, params } = JSON.parse(line);
  if (id === undefined) continue;
  Promise.resolve()
    .then(() => {
      if (!Object.hasOwn(methods, method)) throw new Error(`unknown method ${method}`);
      return methods[method](params ?? {});
    })
    .then((result) => ({ result }))
    .catch((error) => ({ error: { code: -32000, message: String(error.message) } }))
    .then((answer) => process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", id, ...answer })}\n`));
}
```

## The protocol

- One JSON-RPC 2.0 message per line: requests on stdin, answers on stdout. An answer may be up to 4 MB.
- Write nothing else on stdout. Logs go to stderr: they are in Settings and in `conduit plugin logs <id>`.
- Answer `health.ping`.
- `$/cancel` with `{ "id": … }` comes without an id when the caller no longer waits. Stop that work.
- End when stdin closes.
- A call takes at most 8 seconds, or the `timeout_ms` of the method, which is up to 600000.
- Declare every method that a panel or a tool uses. `access` is `read` only when nothing can change. A method or a tool
  that was `write` and becomes `read` in a new version needs a new approval.

| Field of `backend` | |
|---|---|
| `command`, `args` | a program by name, like `node`, or a file in the plugin folder, like `./bin/tool`. The process starts in the plugin folder |
| `env_passthrough` | names of variables that the process may see. Names with SECRET, TOKEN, PASSWORD or KEY are refused |
| `credential_provider`, `credential_env_var` | one saved credential of Conduit, given in that variable |
| `start` | `always`, or `on_demand` for a process that runs only while it has work. See `conduit plugin docs events` |
| `health_timeout_ms`, `max_restarts` | limits |

The process sees only `PATH`, `HOME` and a few more variables, `CONDUIT_PLUGIN_ID`, and `CONDUIT_PLUGIN_DATA` with
a folder for the files of the plugin, which goes away with it. The program in `command` has to be
on the computer of the user. Say so in the README.

## Agent tools

`contributes.tools` gives a method to agents as `plugin__<id>__<tool>`. A tool with `access: "write"` always asks the
user first and shows the exact arguments, so keep them readable: one `sql` or `text`, not encoded data. Write in
`description` when to use the tool and what it returns. Return little: rows with a limit, not a whole table.

## Connections

`connections` lets the user save named connections in Settings. Secrets stay in the keychain of the system.

| Property of a field | |
|---|---|
| `id`, `label` | required |
| `type` | `text`, `number`, `boolean`, `select` or `secret` |
| `required` | the user has to fill it in |
| `default` | the value at the start, not for a secret |
| `options` | for a `select`: texts, or `{ "value": "pg", "label": "PostgreSQL" }` |
| `hint` | a short text below the field |
| `show_when` | `{ "field": "kind", "value": "pg" }` shows the field only for this choice of an earlier `select`, and `{ "field": "kind", "values": ["postgres", "mysql"] }` for several. Give one of the two, with options of that `select`. Otherwise the process does not get the field |

- Conduit sends `connections.open` with `{ id, name, fields, access }` before the first call, and again after a change. A process that
  always runs gets it right after it started. `connections.close` comes with `{ id }`.
- `access` is `read` unless the user allowed changes, which needs `allow_write_toggle`. **The process has to enforce it.**
  Use a read-only session of the database, not a check of the text of the query.
- Never return or log the fields. Conduit hides known secrets in answers and logs, but do not count on it.
- Panels and agents know a connection only by `id` and `name`. Give them a method of your own that lists these two, for
  example `notes.connections`. Names that start with `connections.` belong to Conduit.
- A panel is not told about changes in Settings. Ask your method again from time to time, for example every 5 seconds.

## A ready MCP server

```json file=mcp/plugin.json
{
  "schema_version": 2,
  "id": "acme.mcp",
  "name": "Files over MCP",
  "version": "1.0.0",
  "execution": "declarative",
  "backend": { "transport": "mcp_stdio", "command": "my-mcp-server", "args": ["--stdio"] },
  "contributes": {}
}
```

`declarative` is only for a server that is a program of its own. `node server.mjs`, `python -m …`, `npx -y …` and `docker run …`
need `trusted-process`.

Agents get the tools that the server lists. `contributes.tools` stays empty. A tool runs without a question to the user only
when its annotations say all of this:

| Annotation | |
|---|---|
| `readOnlyHint` | `true` |
| `openWorldHint` | `false`. In MCP it is `true` when it is missing: the tool reaches the outside world, so it can carry data out |
| `destructiveHint` | not `true` |

All others count as writing and ask every time. So does a tool with `"access": "write"` in `backend.methods`.

While the server runs, its tools can only get stricter:

- A tool that counted as writing stays so, whatever `tools/list_changed` brings.
- A tool that counted as reading counts as writing after its description or its schema changes.
- A crash, an update or a saved file does not reset this. It starts anew when a person starts the plugin again or allows
  a new version, and when Conduit restarts.

A panel calls a tool of the server as a method that is in `backend.methods`. With `"access": "read"` the call is refused
when the tool counts as writing, so declare such a method as `write`.
