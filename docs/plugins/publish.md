# Publish and update

A plugin is a Git repository with `plugin.json` in its root.

```sh
conduit plugin check .
git tag v1.0.0
git push --tags
```

Others install it from **Settings → Plugins → Install** or with
`conduit plugin install https://github.com/acme/my-plugin`.

- Conduit takes the newest version tag, like `v1.2.0`. Without tags it takes the default branch.
- The tag and `version` in `plugin.json` should match.
- Conduit remembers the exact commit. Nothing changes until the user updates.
- Conduit downloads only the files. It runs no install scripts and no submodules. Commit everything the plugin needs,
  also libraries. Leave out `node_modules`.
- An update that wants nothing new installs at once. One that wants more, like a permission, a program or a higher level,
  waits until the user allows it. The old version works until then.
- Say in the README what the user has to have, for example Node.js 22.

Your own data is safe across updates: `host.storage` and connections belong to the `id`.
