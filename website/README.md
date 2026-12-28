# Conduit website

Static Astro site, published to GitHub Pages from `main` by `.github/workflows/deploy-website.yml`.

```sh
pnpm install
pnpm dev
pnpm test       # type check, build, then checks on the built pages
```

## Where the content lives

| File | Content |
| --- | --- |
| `src/data/support.ts` | Harnesses, services, platforms |
| `src/data/roadmap.ts` | Roadmap, mirrors the Linear project |
| `src/data/resources.ts` | Measured size, start time and memory |
| `src/content/releases/` | Release notes |

## Screenshots and clips

`pnpm capture` takes every image from the real app. It starts the React frontend and the Go TUI against
`capture/mock-daemon.mjs`, which serves the demo projects and bots in `capture/fixtures.mjs`. It never reads
your own `~/.conduit`. Capture some of them with, for example, `pnpm capture board tui`.

You need Google Chrome, ffmpeg, Python 3, Go and the installed frontend dependencies
(`pnpm install` in `internal/presentation/gui/frontend`).

Keep the demo honest: show only actions that Conduit really has.
