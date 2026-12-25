import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import {
  Check,
  Copy,
  ExternalLink,
  FileCode2,
  FolderOpen,
  Globe,
  PlusSquare,
  Settings,
} from 'lucide-react';
import {
  loadLinkClickPrefs,
  parseFileLink,
  resolveRelativeWorkspacePath,
  useLinkActions,
} from '@/shared/lib/linkActions';
import { openExternalURL, openLocalPath, revealInFileManager } from '@/shared/lib/openExternal';
import { pushToast } from '@/shared/ui/toast';
import { cn } from '@/shared/lib/utils';

export interface SmartLinkProps {
  href: string;
  children: ReactNode;
  className?: string;
  /** Optional direct file handler (e.g. from Notes preview). */
  onOpenFileFallback?: (path: string, line?: number) => void;
}

function isMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return true;
  return /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent);
}

export function SmartLink({ href, children, className, onOpenFileFallback }: SmartLinkProps) {
  const actions = useLinkActions();
  const anchorRef = useRef<HTMLAnchorElement | null>(null);
  const openTimerRef = useRef<number | null>(null);
  const closeTimerRef = useRef<number | null>(null);
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const [coords, setCoords] = useState<{ top: number; left: number; placeAbove: boolean }>({
    top: 0,
    left: 0,
    placeAbove: true,
  });

  const parsedFile = parseFileLink(href);
  const isWeb = !parsedFile && /^https?:\/\//i.test(href.trim());
  const supportsPopover = Boolean(parsedFile || isWeb);
  const isMac = isMacPlatform();
  const modKey = isMac ? '⌘' : 'Ctrl';

  const clearTimers = useCallback(() => {
    if (openTimerRef.current !== null) {
      window.clearTimeout(openTimerRef.current);
      openTimerRef.current = null;
    }
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  }, []);

  useEffect(() => () => clearTimers(), [clearTimers]);

  const computePosition = useCallback(() => {
    const el = anchorRef.current;
    if (!el || typeof window === 'undefined') return;
    const rect = el.getBoundingClientRect();
    const popoverWidth = 310;
    const popoverHeight = 176;
    const placeAbove = rect.top > popoverHeight + 16;
    const top = placeAbove ? rect.top - 8 : rect.bottom + 8;
    const left = Math.min(
      Math.max(12, rect.left),
      Math.max(12, window.innerWidth - popoverWidth - 12),
    );
    setCoords({ top, left, placeAbove });
  }, []);

  const scheduleOpen = () => {
    if (!supportsPopover) return;
    clearTimers();
    openTimerRef.current = window.setTimeout(() => {
      computePosition();
      setOpen(true);
    }, 140);
  };

  const scheduleClose = () => {
    clearTimers();
    closeTimerRef.current = window.setTimeout(() => {
      setOpen(false);
    }, 180);
  };

  const keepOpen = () => {
    clearTimers();
    setOpen(true);
  };

  const runOpenInEditor = useCallback(() => {
    if (!parsedFile) return;
    const rel = resolveRelativeWorkspacePath(parsedFile.filePath, actions.workspaceRoots);
    if (rel !== null) {
      if (actions.onOpenFileInEditor) {
        actions.onOpenFileInEditor(rel, parsedFile.line, parsedFile.col);
        setOpen(false);
        return;
      }
      if (onOpenFileFallback) {
        onOpenFileFallback(rel, parsedFile.line);
        setOpen(false);
        return;
      }
    }
    // Outside active project root — fall back to OS default app so the user still gets the file.
    void openLocalPath(parsedFile.filePath);
    setOpen(false);
  }, [actions, onOpenFileFallback, parsedFile]);

  const runOpenDefaultApp = useCallback(() => {
    if (!parsedFile) return;
    void openLocalPath(parsedFile.filePath);
    setOpen(false);
  }, [parsedFile]);

  const runReveal = useCallback(() => {
    if (!parsedFile) return;
    void revealInFileManager(parsedFile.filePath);
    setOpen(false);
  }, [parsedFile]);

  const runSystemBrowser = useCallback(() => {
    openExternalURL(href);
    setOpen(false);
  }, [href]);

  const runConduitBrowser = useCallback(
    (newTab: boolean) => {
      if (actions.onOpenInConduitBrowser) {
        void actions.onOpenInConduitBrowser(href, { newTab });
      } else {
        openExternalURL(href);
      }
      setOpen(false);
    },
    [actions, href],
  );

  const handleCopy = async () => {
    const value = parsedFile ? parsedFile.filePath : href.trim();
    try {
      await navigator.clipboard?.writeText(value);
      setCopied(true);
      pushToast({
        title: parsedFile ? 'Path copied' : 'URL copied',
        description: value,
        variant: 'info',
        durationMs: 2200,
      });
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      pushToast({ title: 'Copy failed', variant: 'error' });
    }
  };

  const handleClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (!supportsPopover) {
      // Allow mailto: or other non-popover safe URLs to behave normally.
      return;
    }
    e.preventDefault();
    const prefs = loadLinkClickPrefs();
    const hasMeta = e.metaKey || e.ctrlKey;
    const isShiftMod = hasMeta && e.shiftKey;

    if (parsedFile) {
      if (isShiftMod) {
        runOpenDefaultApp();
        return;
      }
      if (hasMeta) {
        runOpenInEditor();
        return;
      }
      if (prefs.defaultFileLinkAction === 'default_app') {
        runOpenDefaultApp();
      } else if (prefs.defaultFileLinkAction === 'reveal') {
        runReveal();
      } else {
        runOpenInEditor();
      }
      return;
    }

    if (isWeb) {
      if (isShiftMod) {
        runConduitBrowser(false);
        return;
      }
      if (hasMeta) {
        runSystemBrowser();
        return;
      }
      if (prefs.defaultWebLinkAction === 'conduit_browser') {
        runConduitBrowser(false);
      } else {
        runSystemBrowser();
      }
    }
  };

  const prefs = open ? loadLinkClickPrefs() : null;
  const lineSuffix = parsedFile?.line
    ? parsedFile.endLine && parsedFile.endLine !== parsedFile.line
      ? `#L${parsedFile.line}-L${parsedFile.endLine}`
      : `#L${parsedFile.line}`
    : '';
  const headerText = parsedFile ? `${parsedFile.filePath}${lineSuffix}` : href.trim();

  return (
    <>
      <a
        ref={anchorRef}
        href={href}
        onClick={handleClick}
        onMouseEnter={scheduleOpen}
        onMouseLeave={scheduleClose}
        className={cn(
          'text-violet-300 underline decoration-violet-400/50 underline-offset-2 hover:text-violet-200 break-words cursor-pointer',
          className,
        )}
      >
        {children}
      </a>

      {open &&
        supportsPopover &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="dialog"
            aria-label={parsedFile ? 'File link actions' : 'Web link actions'}
            onMouseEnter={keepOpen}
            onMouseLeave={scheduleClose}
            style={{
              top: coords.top,
              left: coords.left,
              transform: coords.placeAbove ? 'translateY(-100%)' : undefined,
            }}
            className="fixed z-[95] w-[310px] overflow-hidden rounded-xl border border-border/90 bg-[#141722]/98 text-foreground shadow-2xl backdrop-blur-md"
          >
            {/* Header: Full Path / URL + Copy + Settings */}
            <div className="flex items-center gap-1.5 border-b border-border/70 bg-panel/70 px-2.5 py-2">
              <span
                className="min-w-0 flex-1 truncate font-mono text-[10.5px] text-muted-foreground"
                title={headerText}
              >
                {headerText}
              </span>
              <button
                type="button"
                onClick={() => void handleCopy()}
                aria-label={parsedFile ? 'Copy path' : 'Copy URL'}
                title={parsedFile ? 'Copy path' : 'Copy URL'}
                className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
              >
                {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
              </button>
              {actions.onOpenLinkSettings && (
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    actions.onOpenLinkSettings?.();
                  }}
                  aria-label="Link click settings"
                  title="Configure default link action"
                  className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
                >
                  <Settings className="h-3.5 w-3.5" />
                </button>
              )}
            </div>

            {/* Action Rows */}
            <div className="p-1 space-y-0.5 text-xs">
              {parsedFile ? (
                <>
                  <button
                    type="button"
                    onClick={runOpenInEditor}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <FileCode2 className="h-3.5 w-3.5 text-sky-400" />
                      <span>Open file</span>
                      {prefs?.defaultFileLinkAction === 'editor' && (
                        <span className="rounded bg-primary/15 px-1 text-[9.5px] text-violet-300">default</span>
                      )}
                    </span>
                    <kbd className="font-mono text-[10px] text-muted-foreground">{modKey} Click</kbd>
                  </button>

                  <button
                    type="button"
                    onClick={runOpenDefaultApp}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <ExternalLink className="h-3.5 w-3.5 text-amber-300" />
                      <span>Open with default app</span>
                      {prefs?.defaultFileLinkAction === 'default_app' && (
                        <span className="rounded bg-primary/15 px-1 text-[9.5px] text-violet-300">default</span>
                      )}
                    </span>
                    <kbd className="font-mono text-[10px] text-muted-foreground">⇧ {modKey} Click</kbd>
                  </button>

                  <button
                    type="button"
                    onClick={runReveal}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <FolderOpen className="h-3.5 w-3.5 text-emerald-400" />
                      <span>{isMac ? 'Reveal in Finder' : 'Reveal in File Manager'}</span>
                      {prefs?.defaultFileLinkAction === 'reveal' && (
                        <span className="rounded bg-primary/15 px-1 text-[9.5px] text-violet-300">default</span>
                      )}
                    </span>
                  </button>
                </>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={runSystemBrowser}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <ExternalLink className="h-3.5 w-3.5 text-sky-400" />
                      <span>System Browser</span>
                      {prefs?.defaultWebLinkAction === 'system_browser' && (
                        <span className="rounded bg-primary/15 px-1 text-[9.5px] text-violet-300">default</span>
                      )}
                    </span>
                    <kbd className="font-mono text-[10px] text-muted-foreground">{modKey} Click</kbd>
                  </button>

                  <button
                    type="button"
                    onClick={() => runConduitBrowser(false)}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <Globe className="h-3.5 w-3.5 text-violet-400" />
                      <span>Conduit Browser</span>
                      {prefs?.defaultWebLinkAction === 'conduit_browser' && (
                        <span className="rounded bg-primary/15 px-1 text-[9.5px] text-violet-300">default</span>
                      )}
                    </span>
                    <kbd className="font-mono text-[10px] text-muted-foreground">⇧ {modKey} Click</kbd>
                  </button>

                  <button
                    type="button"
                    onClick={() => runConduitBrowser(true)}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-accent cursor-pointer"
                  >
                    <span className="flex items-center gap-2">
                      <PlusSquare className="h-3.5 w-3.5 text-emerald-400" />
                      <span>Open in new tab</span>
                    </span>
                  </button>
                </>
              )}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}
