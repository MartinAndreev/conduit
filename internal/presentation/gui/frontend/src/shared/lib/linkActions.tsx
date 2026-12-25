import { createContext, useContext, type ReactNode } from 'react';
import { SETTINGS_PREFS_STORAGE_KEY } from './appearance';

export type DefaultFileLinkAction = 'editor' | 'default_app' | 'reveal';
export type DefaultWebLinkAction = 'system_browser' | 'conduit_browser';

export interface LinkClickPrefs {
  defaultFileLinkAction: DefaultFileLinkAction;
  defaultWebLinkAction: DefaultWebLinkAction;
}

export const DEFAULT_LINK_CLICK_PREFS: LinkClickPrefs = {
  defaultFileLinkAction: 'editor',
  defaultWebLinkAction: 'system_browser',
};

export function loadLinkClickPrefs(): LinkClickPrefs {
  if (typeof window === 'undefined') return DEFAULT_LINK_CLICK_PREFS;
  try {
    const raw = window.localStorage.getItem(SETTINGS_PREFS_STORAGE_KEY);
    if (!raw) return DEFAULT_LINK_CLICK_PREFS;
    const parsed = JSON.parse(raw) as Partial<LinkClickPrefs>;
    return {
      defaultFileLinkAction:
        parsed.defaultFileLinkAction === 'default_app' || parsed.defaultFileLinkAction === 'reveal'
          ? parsed.defaultFileLinkAction
          : 'editor',
      defaultWebLinkAction:
        parsed.defaultWebLinkAction === 'conduit_browser' ? 'conduit_browser' : 'system_browser',
    };
  } catch {
    return DEFAULT_LINK_CLICK_PREFS;
  }
}

export interface ParsedFileLink {
  rawHref: string;
  filePath: string;
  line?: number;
  endLine?: number;
  col?: number;
}

/**
 * Parses `file://...` URLs (supporting `#L10`, `#L10-L20`, `:10`, `:10:5`, and
 * URL-encoded characters like `%20`) into a clean filesystem path + optional range.
 */
export function parseFileLink(rawHref: string): ParsedFileLink | null {
  const trimmed = rawHref.trim();
  if (!/^file:\/\//i.test(trimmed)) return null;

  let pathPart = trimmed.replace(/^file:\/\//i, '');
  let fragment = '';
  const hashIdx = pathPart.indexOf('#');
  if (hashIdx >= 0) {
    fragment = pathPart.slice(hashIdx + 1);
    pathPart = pathPart.slice(0, hashIdx);
  }
  const queryIdx = pathPart.indexOf('?');
  if (queryIdx >= 0) {
    pathPart = pathPart.slice(0, queryIdx);
  }

  try {
    pathPart = decodeURIComponent(pathPart);
  } catch {
    // Keep undecoded path on malformed percent sequences.
  }

  // Strip Windows leading slash `/C:/...` -> `C:/...`
  if (/^\/[A-Za-z]:\//.test(pathPart)) {
    pathPart = pathPart.slice(1);
  }

  let line: number | undefined;
  let endLine: number | undefined;
  let col: number | undefined;

  if (fragment) {
    const rangeMatch = /^L?(\d+)(?:-L?(\d+))?(?:C(\d+))?$/i.exec(fragment);
    if (rangeMatch) {
      line = Number(rangeMatch[1]);
      if (rangeMatch[2]) endLine = Number(rangeMatch[2]);
      if (rangeMatch[3]) col = Number(rangeMatch[3]);
    }
  } else {
    const colonMatch = /:(\d+)(?::(\d+))?$/.exec(pathPart);
    if (colonMatch) {
      line = Number(colonMatch[1]);
      if (colonMatch[2]) col = Number(colonMatch[2]);
      pathPart = pathPart.slice(0, colonMatch.index);
    }
  }

  if (!pathPart) return null;
  return { rawHref: trimmed, filePath: pathPart, line, endLine, col };
}

/**
 * Resolves an absolute path inside the active project/worktree root to its
 * worktree-relative path so Conduit's Code Editor can open it directly.
 */
export function resolveRelativeWorkspacePath(filePath: string, rootPaths: string[]): string | null {
  const normFile = filePath.replace(/\\/g, '/').replace(/\/+$/, '');
  if (!normFile.startsWith('/') && !/^[A-Za-z]:\//.test(normFile)) {
    return normFile.replace(/^\.\//, '');
  }
  for (const rawRoot of rootPaths) {
    const normRoot = rawRoot.trim().replace(/\\/g, '/').replace(/\/+$/, '');
    if (!normRoot) continue;
    if (normFile === normRoot) return '';
    if (normFile.startsWith(normRoot + '/')) {
      return normFile.slice(normRoot.length + 1);
    }
  }
  return null;
}

export interface LinkActionsContextValue {
  workspaceRoots: string[];
  onOpenFileInEditor?: (relPath: string, line?: number, col?: number) => void;
  onOpenInConduitBrowser?: (url: string, options?: { newTab?: boolean }) => void | Promise<void>;
  onOpenLinkSettings?: () => void;
}

const LinkActionsContext = createContext<LinkActionsContextValue>({
  workspaceRoots: [],
});

export function LinkActionsProvider({
  value,
  children,
}: {
  value: LinkActionsContextValue;
  children: ReactNode;
}) {
  return <LinkActionsContext.Provider value={value}>{children}</LinkActionsContext.Provider>;
}

export function useLinkActions(): LinkActionsContextValue {
  return useContext(LinkActionsContext);
}
