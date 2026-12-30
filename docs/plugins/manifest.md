# plugin.json

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.tasks",
  "name": "Tasks",
  "version": "1.0.0",
  "description": "A list of tasks for the project",
  "author": "Acme",
  "homepage": "https://example.com/tasks",
  "min_conduit_version": "0.9.0",
  "execution": "sandboxed-ui",
  "permissions": ["files.read"],
  "contributes": {
    "panels": [
      { "id": "main", "title": "Tasks", "icon": "list", "location": "right", "kind": "components", "entry": "panel.tsx" }
    ]
  }
}
```

| Field | Rules |
|---|---|
| `schema_version` | always `2` |
| `id` | small Latin letters, digits, `.`, `_` and `-`, 2 to 64 characters. Never change it: data and approval belong to it |
| `name` | up to 80 characters |
| `version` | like `1.2.0` or `1.2.0-beta.1` |
| `min_conduit_version` | optional. An older Conduit does not load the plugin |
| `execution` | the level, see below |
| `permissions` | what the panels and the process may do, see below |
| `events` | what the process hears, see `conduit plugin docs events` |
| `backend` | the process of the plugin, see `conduit plugin docs process` |
| `contributes` | `panels`, `renderers`, `languages`, `language_servers`, `tools` |

`conduit plugin check` warns about unknown fields. Paths are relative to the plugin folder, use `/` and stay inside it.

## Level

Declare the lowest level that is enough. `conduit plugin check` says when it is too low.

| `execution` | For | Conduit asks first |
|---|---|---|
| `data` | languages and colors, no code | no |
| `declarative` | starts a program that the user already has, by name, for example `gopls` or `zls` | yes |
| `sandboxed-ui` | panels and viewers in isolation | yes |
| `trusted-process` | runs its own process. This is **not** a sandbox: it can do everything the user can | yes |

A program that runs other code needs `trusted-process`, also for a language server or an MCP server: interpreters
(`node`, `python`, `java`, `dotnet`, …), shells and `env`, `go` and `cargo`, and package runners (`npx`, `uvx`, `docker`, …).
For a package runner Conduit tells the user that code is downloaded at each start.

## Permissions

| Permission | The panels may |
|---|---|
| `files.read` | read files of the open project |
| `clipboard.write` | copy text |
| `chat.compose` | put text in the message box. It is never sent |

The permissions of the process, like `notifications.create` and `agents.run`, are in `conduit plugin docs events`.

Files that usually hold passwords and keys (`.env`, `*.pem`, `.ssh/…`) and `.git` can never be read by a panel.

## Panels

| Field | Rules |
|---|---|
| `id` | unique among the panels and viewers of the plugin |
| `title` | the name of the tab |
| `icon` | one of `conduit plugin docs icons` |
| `location` | `center` (a tab next to the chat, in an open thread) or `right` |
| `kind` | `components` or `html` |
| `entry` | `.tsx`, `.ts`, `.jsx`, `.js` or `.mjs` for `components`, `.html` for `html` |
