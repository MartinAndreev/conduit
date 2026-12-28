<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.png" />
    <img src="assets/banner-light.png" alt="Conduit. Your coding agents, on one team." width="860" />
  </picture>
</p>

<p align="center">
  <a href="https://martinandreev.github.io/conduit/">Website</a> ·
  <a href="https://martinandreev.github.io/conduit/docs/">Docs</a> ·
  <a href="https://martinandreev.github.io/conduit/roadmap/">Roadmap</a> ·
  <a href="https://github.com/MartinAndreev/conduit/releases">Releases</a>
</p>

Conduit is a desktop app and a terminal UI for working with several coding agents at once. You give each
agent a role, put them in one chat, and they work on your repository in parallel, each in its own Git
worktree. You read the diffs, answer what needs your approval, and press merge.

It runs on your computer and starts the agent programs you already have, with the accounts they are signed
in to.

![A Conduit thread: four bots split a feature, review it and ask for approval. Demo data.](website/src/assets/app/chat.png)

## What it does

- **Bots with roles.** An assistant, architect, coder, reviewer and tester are included. Each has its own
  harness, model, skills and memory. Edit them or add your own.
- **One chat for the team.** Mention a bot to give it work. Bots also ask each other questions and hand work
  over, even when they run on different harnesses.
- **A worktree for each bot.** Changes stay apart until you merge them back into the thread's branch.
- **The whole job in one window.** Editor, diffs, shared terminals, a browser the bots can use, notes and
  project memory.
- **Your board.** Issues, pull requests, CI logs and review comments sit next to the threads that work on them.
- **Work that starts without you.** Run a bot on a schedule or when something happens, such as failed CI.
- **From your phone.** Pair the web app over Tailscale, local Wi-Fi or a Cloudflare Tunnel.
- **Plugins.** Add panels, file viewers, languages and tools for the agents. Install them from Git, or
  [write your own](docs/plugins/start.md) without a build step.

Bots can never merge a pull request. That button is only for people.

## What it works with

| Kind | Supported |
| --- | --- |
| **Harnesses** | Codex, Claude Code, OpenCode, Antigravity, fx |
| **Issue trackers** | Linear, Jira, ClickUp, GitHub Spec Kit |
| **Code hosts** | GitHub, GitLab |
| **Systems** | macOS, Windows, Linux |

Each harness limits its agent in a different way, and fx has no sandbox yet.
[See what each one limits](https://martinandreev.github.io/conduit/docs/#limits).

## Get started

Download the file for your system from the
[latest release](https://github.com/MartinAndreev/conduit/releases/latest). You also need Git and at least one
harness, installed and signed in. If macOS blocks the app, run `xattr -cr /Applications/Conduit.app` once.

### Run from source

You need Go 1.26 or newer. The desktop app also needs:

- **All systems:** Node 22 and pnpm, to build the interface
- **macOS:** Xcode command line tools
- **Linux:** a C compiler, pkg-config, and the GTK 3 and WebKitGTK development packages
- **Windows:** the Microsoft Edge WebView2 runtime

```sh
git clone https://github.com/MartinAndreev/conduit.git
cd conduit
./scripts/start-gui.sh    # desktop app
./scripts/start-tui.sh    # terminal UI
```

On Windows, use `.\scripts\start-gui.ps1` and `.\scripts\start-tui.ps1`.

The desktop script builds the interface on the first start and after its source changes. The terminal UI does
not need it. To open the web app on your phone from a terminal UI build, run `./scripts/build-frontend.sh` first.

Then open a project folder, create a thread and mention a bot, for example `@coder`. The
[docs](https://martinandreev.github.io/conduit/docs/) cover the rest.

## Development

Conduit is a Go daemon with three clients: the desktop app (Wails and React), the web app for phones and the
terminal UI.

| Path | What is there |
| --- | --- |
| `cmd/` | The `conduit` command and the desktop app |
| `internal/` | Domain, application and infrastructure code |
| `internal/presentation/gui/frontend/` | React interface |
| `internal/tui/` | Terminal UI |
| `website/` | The project website |
| `specs/` | Specifications and contracts |

You need Node and pnpm to change the React interface, and for the commit check.

```sh
./scripts/go.sh vet ./...
./scripts/go.sh test ./...

cd internal/presentation/gui/frontend
pnpm install
pnpm test
```

`scripts/go.sh` runs Go with a macOS toolchain that links correctly. On other systems it is the same as `go`.

Commit messages follow Conventional Commits with the types `feat`, `fix`, `refactor`, `test`, `docs` and
`chore`. Turn on the check once:

```sh
pnpm install --frozen-lockfile
git config core.hooksPath .husky
```

Read next: [AGENTS.md](AGENTS.md) for the rules that people and agents follow here,
[branch names](.agents/instructions/collaboration.md#branch-naming),
[launch scripts](scripts/README.md) and [releasing](docs/RELEASE.md).

## License

Conduit is source-available under the [Functional Source License 1.1, MIT Future License](LICENSE.md)
(`FSL-1.1-MIT`). You may use, change and share it, including at work, but not offer it to others in a
commercial product or service that competes with Conduit. Each version becomes available under the MIT
license two years after its release.

Versions up to and including v0.7.0 were released under the MIT license and stay under it.
