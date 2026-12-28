# Conduit Desktop GUI (Wails + React + shadcn/ui + Storybook)

Approved shell: **Wails v2.15.0** embedding a **React 19 + TypeScript + Tailwind CSS v4 + shadcn/ui** SPA built with Vite into `internal/presentation/gui/views/dist/`.

`cmd/conduit-gui` composes the native desktop window behind the `desktop` build tag so default Go tests and CLI/TUI builds never import desktop SDKs. All business logic lives in the Go headless daemon (`cmd/conduit daemon`); the React SPA is a thin HTTP + reconnecting WebSocket client.

## Frontend Build, Tests & Storybook

```sh
cd internal/presentation/gui/frontend
pnpm install
pnpm test              # Vitest: WS cursor reconnect & responsive 4-zone shell tests
pnpm build             # Builds production SPA into ../views/dist (embedded by Go)
pnpm storybook         # Interactive UI kit & component audit on http://localhost:6006
pnpm build-storybook   # Static Storybook verification build
```

`views/dist/` is not in git. `scripts/build-frontend.sh` (`build-frontend.ps1` on Windows) builds it when the
source is newer, and the desktop launcher and `scripts/package-macos-app.sh` call it. Go compiles without it, but
the app then shows a page that explains how to build the interface.

## Native Wails Desktop Build

Build the interface first.

```sh
go build -tags desktop,production -o bin/conduit-gui ./cmd/conduit-gui
./bin/conduit-gui --lang en
./bin/conduit-gui --lang bg
```

For browser/PWA preview against a running local daemon:

```sh
./bin/conduit-gui --serve 127.0.0.1:4310 --daemon-url http://127.0.0.1:<port> --daemon-token <token>
```

## Focused Verification

```sh
go test -race ./internal/presentation/gui/... ./internal/presentation/i18n ./internal/workspace/... ./internal/workspaceinfra/... ./internal/daemon/httpapi/...
cd internal/presentation/gui/frontend && pnpm test && pnpm build && pnpm build-storybook
```
