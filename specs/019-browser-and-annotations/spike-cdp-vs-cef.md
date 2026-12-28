# Architecture Spike: Embedded Browser Rendering — Native WKWebView + Chromium CDP vs CEF

- **Issue:** CON-13 (`specs/019-browser-and-annotations/spec.md`, superseding `specs/011-embedded-browser/spec.md`)
- **Date:** 2026-12-23
- **Decision:** **Hybrid Architecture** — **Native macOS `WKWebView` child subviews** (`cmd/conduit-gui/native_webview_darwin.{h,m,go}`) for 120fps zero-lag interactive human browsing + **Pure-Go Chromium CDP** (`internal/browserinfra`) for cross-platform fallback (Linux/Windows/Web) and headless/shared **agent MCP control (`conduit_browser_*`)**.

## Spike Findings (Measured Live on macOS)

| Criterion | Native `WKWebView` Subview (macOS GUI) | Chromium CDP Screencast (Fallback & MCP) | Native Embedded CEF (`spec 011`) |
| --- | --- | --- | --- |
| **X-Frame-Options / CSP `frame-ancestors`** | Zero restrictions (real top-level `WKWebView`, not an `<iframe>`) | Zero restrictions (real Chromium engine) | Zero restrictions |
| **Scrolling, Latency & Text Clarity** | **120fps native ProMotion**, zero blur, native trackpad inertia & right-click Inspect Element | 2x Retina JPEG/PNG screencast works everywhere, but noticeable frame latency during fast scrolling & window resize | 60fps native compositor |
| **Build & Packaging Footprint** | Uses macOS built-in `WebKit.framework` (0 MB added binary size) | Pure Go over `coder/websocket` + installed Chrome/Playwright | Requires OS-specific C++ CEF fork (+250 MB/OS) |
| **Multi-Tab & Profile Isolation** | Multiple `WKWebView` instances toggled with 0ms `setHidden:` + `target="_blank"` tab creation | Multiple CDP targets inside isolated `--user-data-dir` | Custom CEF host window management |
| **Agent MCP Control (`conduit_browser_*`)** | Console/network telemetry captured via `WKUserScript` + redacted in Go; screenshots via `takeSnapshotWithConfiguration:` | Full programmatic navigation, DOM click/type, redacted console/network logs, PNG/JPEG screenshots, bounded `internal/process` cleanup | Requires custom IPC bridge |

## Outcome

Testing live on macOS confirmed that while CDP screencast works reliably for `X-Frame-Options: DENY` sites and agent MCP automation, **scrolling and resize latency** over JPEG/PNG frames cannot match a native compositor. Combining **native macOS `WKWebView` child subviews** in `conduit-gui` with our **pure-Go Chromium CDP engine** in `conduit daemon` gives users a true 120fps native browser experience (with zero `X-Frame-Options` limits and native right-click / Safari Web Inspector) while preserving cross-platform fallback and full `conduit_browser_*` MCP control with bounded Chromium process cleanup.
