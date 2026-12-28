# Write a plugin for Conduit

A plugin is a folder with a `plugin.json`. There is no build step and nothing to install: Conduit reads `.ts` and
`.tsx` files as they are.

A plugin can add:

- a **panel** in the center or on the right, drawn with the components of Conduit or with its own HTML page;
- a **viewer** for a type of file, for example 3D models, in the editor and in the chat;
- a **language** for the editor: colors, and a language server;
- a **process** of its own, or a ready MCP server, with tools that agents can use.

## Start

```sh
conduit plugin new my-plugin --template panel --id acme.my-plugin
conduit plugin check my-plugin
conduit plugin dev my-plugin
```

| Template | What you get |
|---|---|
| `panel` | a panel with Conduit components that saves its data |
| `html` | a panel with its own page: canvas, WebGL, your own CSS |
| `process` | a panel with its own process in Node.js |
| `language` | colors for a new type of file |

`check` reads the folder, builds the panels and lists mistakes with file and line. It never runs the plugin.

`dev` links the folder to the running Conduit. Conduit loads it again each time a file is saved, and the command shows
the logs. `--once` links it and ends. To stop, run `conduit plugin remove <id>`; the folder stays.

## Allow it

Conduit asks before it uses a plugin with a panel or a process: **Settings → Plugins → Review**. Only a person can
allow a plugin, in the app. While you work on a linked folder, Conduit asks again only when `plugin.json` wants more
than before.

## Topics

`conduit plugin docs <topic>` prints the text for the installed version of Conduit:

| Topic | About |
|---|---|
| `manifest` | every field of `plugin.json` |
| `panels` | panels, components, hooks, commands and errors |
| `viewers` | viewers for files |
| `process` | your own process, MCP servers, agent tools, connections |
| `languages` | editor languages and language servers |
| `publish` | Git, versions and updates |
| `types` | TypeScript types of all components and commands |
| `icons` | names of the icons |
