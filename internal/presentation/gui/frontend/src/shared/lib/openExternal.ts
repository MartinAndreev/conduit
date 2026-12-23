/**
 * Opens an external http(s) URL in the user's system browser.
 * In Wails desktop WebViews, `<a target="_blank">` is ignored by WKWebView,
 * so we delegate to the bound Go `OpenExternalURL` / Wails runtime first.
 */
export function openExternalURL(rawURL: string): void {
  let parsed: URL;
  try {
    parsed = new URL(rawURL);
  } catch {
    return;
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return;
  }
  const href = parsed.toString();

  if (typeof window !== 'undefined') {
    if (window.go?.main?.App?.OpenExternalURL) {
      void window.go.main.App.OpenExternalURL(href);
      return;
    }
    if (window.runtime?.BrowserOpenURL) {
      window.runtime.BrowserOpenURL(href);
      return;
    }
    window.open(href, '_blank', 'noopener,noreferrer');
  }
}
