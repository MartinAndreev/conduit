# __PLUGIN_NAME__

This folder is a plugin for Conduit. There is no build step and there are no packages.

- `conduit plugin docs` explains everything. Read the topic before you change that part: `manifest`, `panels`, `viewers`,
  `process`, `events`, `languages`, `publish`. `conduit plugin docs types` and `icons` list the names that exist.
- After every change run `conduit plugin check .`. It finds mistakes and does not run the plugin.
- `conduit plugin dev . --once` links the folder to the running Conduit and shows its state.
  `conduit plugin logs __PLUGIN_ID__` shows errors.
- Do not ask for more permissions or a higher `execution` level than the plugin needs.
- Only the user allows a plugin, in Settings → Plugins. Do not try to do it for them.
- Never write passwords or keys in the files, in logs or in `host.storage`.
