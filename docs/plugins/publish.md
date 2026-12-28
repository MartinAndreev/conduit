# Publish and update

A plugin is a Git repository with `plugin.json` in its root.

```sh
conduit plugin check .
git tag v1.0.0
git push --tags
```

Others install it from **Settings → Plugins → Install** or with
`conduit plugin install https://github.com/acme/my-plugin`. The command asks first; `--yes` answers for a script.

- Conduit takes the newest version tag, like `v1.2.0`. Without tags it takes the default branch.
- The tag and `version` in `plugin.json` should match.
- Conduit remembers the exact commit. Nothing changes until the user updates.
- Conduit downloads only the files. It runs no install scripts and no submodules. Commit everything the plugin needs,
  also libraries. Leave out `node_modules`.
- An update that wants nothing new installs at once. One that wants more, like a permission, a program or a higher level,
  waits until the user allows it. The old version works until then.
- These wait too: a tool or a method that was `write` and is now `read`, and a tag that moved to another commit. Never move
  a tag; make a new version.
- `--version` takes a tag, a branch or a full commit id. A commit that no tag or branch points to may be from someone else,
  so it always waits for the user. Only a plugin with the level `data` never waits.
- Say in the README what the user has to have, for example Node.js 22.

Your own data is safe across updates: `host.storage` and connections belong to the `id`.
