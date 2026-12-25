import { pushErrorToast, pushToast } from '@/shared/ui/toast';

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

/**
 * Opens a local file path with the OS default application via Wails desktop bridge.
 */
export async function openLocalPath(rawPath: string): Promise<boolean> {
  if (typeof window === 'undefined') return false;
  const nativeOpen = window.go?.main?.App?.OpenLocalPath;
  if (!nativeOpen) {
    pushToast({
      title: 'Desktop app required',
      description: 'Opening local files with external apps is available in Conduit Desktop.',
      variant: 'info',
    });
    return false;
  }
  try {
    await nativeOpen(rawPath);
    return true;
  } catch (err) {
    pushErrorToast(err, 'Could not open file with default app');
    return false;
  }
}

/**
 * Reveals a local file in macOS Finder / Windows Explorer / Linux file manager.
 */
export async function revealInFileManager(rawPath: string): Promise<boolean> {
  if (typeof window === 'undefined') return false;
  const nativeReveal = window.go?.main?.App?.RevealInFileManager;
  if (!nativeReveal) {
    pushToast({
      title: 'Desktop app required',
      description: 'Revealing files in Finder is available in Conduit Desktop.',
      variant: 'info',
    });
    return false;
  }
  try {
    await nativeReveal(rawPath);
    return true;
  } catch (err) {
    pushErrorToast(err, 'Could not reveal file in Finder');
    return false;
  }
}
