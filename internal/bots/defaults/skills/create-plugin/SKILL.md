---
id: create-plugin
name: Create a Conduit Plugin
description: Write, check and try a plugin for Conduit — a panel, a file viewer, an editor language, agent tools, or a ready MCP server.
slash_command: /create-plugin
roles:
  - architect
  - coder
tags:
  - plugins
  - engineering
---

# Create a Conduit Plugin

The `conduit` command has the documentation for the installed version. Trust it over what you remember.

1. **Choose the smallest kind that is enough.** Ask only when the request does not decide it.
   - Colors for a file type: `language`. A panel with lists, forms and tables: `panel`. Own drawing (canvas, 3D, charts)
     or a viewer for a file type: `html`. A database, a device or another program: `process`.
   - Something that has to happen without an open panel (react to a finished agent, a failed build or a chat outside): `process`,
     and read `conduit plugin docs events`.
   - An MCP server that already exists needs only a `plugin.json`: read `conduit plugin docs process`.
2. **Make it in its own folder and Git repository**, not inside the project the user works on, unless they ask for that:
   `conduit plugin new <folder> --template <kind> --id <author>.<name>`.
3. **Read before you write.** `conduit plugin docs` lists the topics; read `manifest` and the topic of your kind.
   `conduit plugin docs types` has every component and prop, `conduit plugin docs icons` every icon. Do not invent others.
4. **Write it.** No npm packages in panels: copy a library into the folder when one is really needed, with its license.
   Take the lowest `execution` level and only the permissions that are used.
5. **Check after every change:** `conduit plugin check <folder>`. Fix all mistakes and warnings.
6. **Try it:** `conduit plugin dev <folder> --once` links it to the running Conduit. Then `conduit plugin logs <id>` shows
   its state and errors. It reloads when a file is saved. If the command cannot reach Conduit, ask the user to use
   Settings → Plugins → Link a folder. Tell the user before they allow a linked plugin with a process: every later change
   of the files, also yours, then runs with their rights without asking.
7. **Hand over.** Only the user can allow a plugin, in Settings → Plugins → Review. Never try to do it for them. Say what
   the plugin may do, what has to be installed, what you checked, and what only they can see on the screen.
8. **Remove the link when you are done:** `conduit plugin remove <id>`. The folder stays. With saved connections only the
   user can do it, in Settings → Plugins. Ask first if they still use the plugin from the folder.

For a process: declare changing methods as `write`, enforce read-only access inside the process, keep passwords in
connections and never in files, answers or logs. Start agents (`agents.run`) only when the user asked for a plugin that does it.

Publishing is a separate step: `conduit plugin docs publish`. Create a public repository only when the user asks.
