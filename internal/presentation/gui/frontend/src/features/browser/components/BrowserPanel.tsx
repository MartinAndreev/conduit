import { useEffect, useRef } from 'react';
import {
  ArrowLeft,
  ArrowRight,
  Camera,
  Check,
  ClipboardPaste,
  Copy,
  Crosshair,
  Download,
  ExternalLink,
  Globe,
  Loader2,
  Lock,
  Monitor,
  MoreHorizontal,
  Network,
  Plus,
  RotateCw,
  ShieldCheck,
  Smartphone,
  Tablet,
  TerminalSquare,
  Trash2,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { HintTooltip } from '@/shared/ui/tooltip';
import { openExternalURL } from '@/shared/lib/openExternal';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  BotGroupDTO,
  BrowserContextChatPayload,
  BrowserLogsSnapshotDTO,
  BrowserTabDTO,
  EffectiveBotProfile,
} from '@/shared/api/types';
import {
  useBrowserWorkspace,
  VIEWPORT_PRESETS,
  type BrowserNavigationRequest,
  type BrowserViewportPreset,
} from '../hooks/useBrowserWorkspace';
import { AnnotationComposerModal } from './AnnotationComposerModal';

export interface BrowserPanelProps {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  bots?: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  onSendBrowserContext?: (payload: BrowserContextChatPayload) => void | Promise<void>;
  mockTabs?: BrowserTabDTO[];
  mockLogs?: BrowserLogsSnapshotDTO;
  pendingNavigationRequest?: BrowserNavigationRequest | null;
  onNavigationRequestHandled?: () => void;
}

const QUICK_URLS = [
  { label: 'localhost:5173', url: 'http://localhost:5173' },
  { label: 'localhost:3000', url: 'http://localhost:3000' },
  { label: 'github.com', url: 'https://github.com' },
  { label: 'linear.app', url: 'https://linear.app' },
];

function computeModifiers(e: { altKey: boolean; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }): number {
  let m = 0;
  if (e.altKey) m |= 1;
  if (e.ctrlKey) m |= 2;
  if (e.metaKey) m |= 4;
  if (e.shiftKey) m |= 8;
  return m;
}

function mapMouseButton(btn: number): 'left' | 'middle' | 'right' {
  if (btn === 1) return 'middle';
  if (btn === 2) return 'right';
  return 'left';
}

export function BrowserPanel({
  transport,
  projectId,
  threadId,
  bots = [],
  groups = [],
  onSendBrowserContext,
  mockTabs,
  mockLogs,
  pendingNavigationRequest,
  onNavigationRequestHandled,
}: BrowserPanelProps) {
  const viewportContainerRef = useRef<HTMLDivElement | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const latestSrcRef = useRef<string | null>(null);
  const lastMoveSentRef = useRef<number>(0);
  const lastResizedRef = useRef<{ w: number; h: number }>({ w: 0, h: 0 });
  const frameSizeRef = useRef<{ w: number; h: number }>({ w: 1280, h: 800 });
  const pendingWheelRef = useRef<{
    x: number;
    y: number;
    dx: number;
    dy: number;
    modifiers: number;
    rafId: number | null;
  }>({ x: 0, y: 0, dx: 0, dy: 0, modifiers: 0, rafId: null });

  const {
    nativeMode,
    canInteract,
    state,
    dispatch,
    tabs,
    activeTab,
    logs,
    isCreatingTab,
    isNavigating,
    isCapturingScreenshot,
    isClearingData,
    handleOpenTab,
    handleNavigate,
    handleCloseTab,
    handleBack,
    handleForward,
    handleReload,
    handleCaptureScreenshot,
    handleClearData,
    handleToggleAnnotateMode,
    handleCancelAnnotateMode,
    handleInspectAndAnnotateAt,
    handleAnnotateRegion,
    handleClearLogs,
    handleHitTest,
    sendInput,
    resizeViewport,
    setNativeBounds,
    hideAllNative,
  } = useBrowserWorkspace({
    transport,
    projectId,
    threadId,
    mockTabs,
    mockLogs,
    pendingNavigationRequest,
    onNavigationRequestHandled,
    onFramePixelData: (src, w, h) => {
      latestSrcRef.current = src;
      frameSizeRef.current = { w, h };
      if (imgRef.current) {
        imgRef.current.src = src;
      }
    },
  });

  const getContainerSize = () => {
    const el = viewportContainerRef.current;
    if (!el) return { width: 1280, height: 800 };
    return {
      width: Math.max(320, Math.floor(el.clientWidth)),
      height: Math.max(240, Math.floor(el.clientHeight)),
    };
  };

  const contextMenuRef = useRef<HTMLDivElement | null>(null);
  const moreMenuRef = useRef<HTMLDivElement | null>(null);

  // Auto-dismiss transient status toast
  useEffect(() => {
    if (!state.statusBanner) return;
    const t = setTimeout(() => dispatch({ type: 'set_status_banner', message: null }), 2600);
    return () => clearTimeout(t);
  }, [dispatch, state.statusBanner]);

  // Close right-click context menu & More menu on outside pointerdown or Escape.
  useEffect(() => {
    if (!state.contextMenu && !state.moreMenuOpen) return;
    const onPointerDown = (e: PointerEvent) => {
      if (state.contextMenu && contextMenuRef.current && !contextMenuRef.current.contains(e.target as Node)) {
        dispatch({ type: 'close_context_menu' });
      }
      if (state.moreMenuOpen && moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        dispatch({ type: 'toggle_more_menu', open: false });
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        dispatch({ type: 'close_context_menu' });
        dispatch({ type: 'toggle_more_menu', open: false });
      }
    };
    window.addEventListener('pointerdown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('pointerdown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [dispatch, state.contextMenu, state.moreMenuOpen]);

  // Native macOS WKWebView bounds sync (120fps native compositor, zero screencast lag!).
  // Automatically hides native subviews while overlays (More menu, Screenshot modal, Usage popover)
  // are open or when unmounting/switching away from the Browser tab.
  useEffect(() => {
    if (!nativeMode) return;
    const el = viewportContainerRef.current;

    const hasModalOverlay = () =>
      Boolean(
        state.moreMenuOpen ||
          state.lastScreenshot ||
          state.annotationDraft ||
          document.querySelector('[role="dialog"], [role="menu"]'),
      );

    const syncNativeRect = () => {
      if (!activeTab || !el) {
        hideAllNative();
        return;
      }
      if (hasModalOverlay()) {
        hideAllNative();
        return;
      }
      const rect = el.getBoundingClientRect();
      if (rect.width < 40 || rect.height < 40) {
        hideAllNative();
        return;
      }
      const presetSpec = VIEWPORT_PRESETS[state.viewportPreset];
      let targetW = rect.width;
      let targetH = rect.height;
      let targetX = rect.left;
      let targetY = rect.top;
      if (presetSpec.width && presetSpec.height) {
        targetW = Math.min(rect.width, presetSpec.width);
        targetH = Math.min(rect.height, presetSpec.height);
        targetX = rect.left + Math.max(0, (rect.width - targetW) / 2);
        targetY = rect.top + Math.max(0, (rect.height - targetH) / 2);
      }
      frameSizeRef.current = { w: Math.round(targetW), h: Math.round(targetH) };
      setNativeBounds(activeTab.id, targetX, targetY, targetW, targetH, true);
    };

    syncNativeRect();
    const raf = requestAnimationFrame(syncNativeRect);
    const obs = el && typeof ResizeObserver !== 'undefined' ? new ResizeObserver(syncNativeRect) : null;
    if (obs && el) obs.observe(el);
    const mutObs =
      typeof MutationObserver !== 'undefined'
        ? new MutationObserver(syncNativeRect)
        : null;
    mutObs?.observe(document.body, { childList: true, subtree: true });
    window.addEventListener('resize', syncNativeRect);

    return () => {
      cancelAnimationFrame(raf);
      obs?.disconnect();
      mutObs?.disconnect();
      window.removeEventListener('resize', syncNativeRect);
    };
  }, [
    activeTab,
    hideAllNative,
    nativeMode,
    setNativeBounds,
    state.annotationDraft,
    state.drawerHeight,
    state.drawerOpen,
    state.lastScreenshot,
    state.moreMenuOpen,
    state.viewportPreset,
  ]);

  // Always hide native WKWebViews when unmounting BrowserPanel (switching Workbench tabs).
  useEffect(() => {
    if (!nativeMode) return;
    return () => {
      hideAllNative();
    };
  }, [hideAllNative, nativeMode]);

  // Sync Chromium CDP viewport dimensions smoothly (non-native mode only).
  useEffect(() => {
    if (nativeMode) return;
    const el = viewportContainerRef.current;
    if (!el || !activeTab) return;
    const presetSpec = VIEWPORT_PRESETS[state.viewportPreset];
    if (presetSpec.width && presetSpec.height) {
      lastResizedRef.current = { w: presetSpec.width, h: presetSpec.height };
      resizeViewport(presetSpec.width, presetSpec.height);
      return;
    }

    let timer: ReturnType<typeof setTimeout> | null = null;
    const scheduleSync = (w: number, h: number) => {
      const cw = Math.floor(w);
      const ch = Math.floor(h);
      if (cw < 320 || ch < 240) return;
      if (lastResizedRef.current.w === cw && lastResizedRef.current.h === ch) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        lastResizedRef.current = { w: cw, h: ch };
        resizeViewport(cw, ch);
      }, 150);
    };

    if (typeof ResizeObserver === 'undefined') {
      scheduleSync(el.clientWidth, el.clientHeight);
      return () => {
        if (timer) clearTimeout(timer);
      };
    }
    const obs = new ResizeObserver((entries) => {
      const rect = entries[0]?.contentRect;
      if (!rect) return;
      scheduleSync(rect.width, rect.height);
    });
    obs.observe(el);
    return () => {
      obs.disconnect();
      if (timer) clearTimeout(timer);
    };
  }, [activeTab?.id, nativeMode, state.viewportPreset, resizeViewport]);

  const mapPointerToViewport = (clientX: number, clientY: number) => {
    const img = imgRef.current;
    if (!img) return null;
    const rect = img.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return null;
    const fw = frameSizeRef.current.w || state.frameWidth;
    const fh = frameSizeRef.current.h || state.frameHeight;
    const x = ((clientX - rect.left) / rect.width) * fw;
    const y = ((clientY - rect.top) / rect.height) * fh;
    return {
      x: Math.max(0, Math.min(fw, x)),
      y: Math.max(0, Math.min(fh, y)),
    };
  };

  const isHttps = activeTab?.url.startsWith('https://');
  const consoleCount = logs?.console.length ?? 0;
  const networkCount = logs?.network.length ?? 0;
  const selectedNetworkEntry =
    logs?.network.find((n) => n.seq === state.selectedNetworkSeq) ?? null;

  const startDrawerResize = (e: React.MouseEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startHeight = state.drawerHeight;
    const onMove = (ev: MouseEvent) => {
      const delta = startY - ev.clientY;
      dispatch({ type: 'set_drawer_height', height: startHeight + delta });
    };
    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  return (
    <div
      aria-label="Embedded CDP Browser"
      className="flex h-full min-h-0 flex-col bg-background text-foreground select-none"
    >
      {/* Multi-Tab Strip (+ / x) */}
      <div className="flex items-center gap-1 border-b border-border bg-rail/80 px-2 pt-1.5 overflow-x-auto">
        {tabs.map((tab) => {
          const active = tab.id === activeTab?.id;
          return (
            <div
              key={tab.id}
              role="tab"
              aria-selected={active}
              onClick={() => dispatch({ type: 'select_tab', id: tab.id, url: tab.url })}
              className={cn(
                'group flex h-7 max-w-[210px] min-w-[110px] items-center gap-1.5 rounded-t-md border-x border-t px-2 text-[11px] transition-colors cursor-pointer shrink-0',
                active
                  ? 'border-border bg-panel text-foreground font-medium'
                  : 'border-transparent bg-transparent text-muted-foreground hover:bg-accent/40 hover:text-foreground',
              )}
            >
              {tab.loading ? (
                <Loader2 className="h-3 w-3 shrink-0 animate-spin text-violet-400" />
              ) : (
                <Globe className="h-3 w-3 shrink-0 text-sky-400/80" />
              )}
              <span className="min-w-0 flex-1 truncate">{tab.title || tab.url || 'New Tab'}</span>
              <button
                type="button"
                aria-label={`Close tab ${tab.title || tab.url}`}
                onClick={(e) => {
                  e.stopPropagation();
                  handleCloseTab(tab.id);
                }}
                className="rounded p-0.5 opacity-60 hover:bg-accent hover:opacity-100 hover:text-destructive cursor-pointer"
              >
                <X className="h-2.5 w-2.5" />
              </button>
            </div>
          );
        })}

        <HintTooltip label="New browser tab">
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={isCreatingTab || !canInteract}
            aria-label="New browser tab"
            onClick={() => {
              const { width, height } = getContainerSize();
              handleOpenTab('about:blank', width, height);
            }}
            className="mb-1 h-6 w-6 shrink-0"
          >
            {isCreatingTab ? <Loader2 className="h-3 w-3 animate-spin" /> : <Plus className="h-3.5 w-3.5" />}
          </Button>
        </HintTooltip>

        <div className="ml-auto mb-1 flex items-center gap-1.5 pr-1 shrink-0">
          {nativeMode ? (
            <Badge variant="secondary" className="hidden md:inline-flex text-[9.5px] font-mono text-emerald-300">
              Native WKWebView
            </Badge>
          ) : activeTab?.shared_with_bots ? (
            <Badge variant="secondary" className="hidden md:inline-flex text-[9.5px] font-mono">
              MCP Shared
            </Badge>
          ) : null}
          <span
            className={cn(
              'h-2 w-2 rounded-full',
              state.streamState === 'live'
                ? 'bg-emerald-400'
                : state.streamState === 'connecting'
                  ? 'bg-amber-400 animate-pulse'
                  : state.streamState === 'error'
                    ? 'bg-rose-400'
                    : 'bg-muted-foreground/40',
            )}
          />
        </div>
      </div>

      {/* Navigation Toolbar: Back / Forward / Reload / URL Bar / Screenshot / DevTools */}
      <div className="flex items-center gap-1.5 border-b border-border bg-panel/70 px-2.5 py-1.5">
        <HintTooltip label="Back">
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={!activeTab?.can_go_back}
            aria-label="Browser back"
            onClick={handleBack}
          >
            <ArrowLeft className="h-3.5 w-3.5" />
          </Button>
        </HintTooltip>
        <HintTooltip label="Forward">
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={!activeTab?.can_go_forward}
            aria-label="Browser forward"
            onClick={handleForward}
          >
            <ArrowRight className="h-3.5 w-3.5" />
          </Button>
        </HintTooltip>
        <HintTooltip label="Reload">
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={!activeTab}
            aria-label="Browser reload"
            onClick={handleReload}
          >
            <RotateCw className={cn('h-3.5 w-3.5', (activeTab?.loading || isNavigating) && 'animate-spin')} />
          </Button>
        </HintTooltip>

        <form
          className="relative flex min-w-0 flex-1 items-center"
          onSubmit={(e) => {
            e.preventDefault();
            const { width, height } = getContainerSize();
            handleNavigate(undefined, width, height);
          }}
        >
          <span className="pointer-events-none absolute left-2.5 text-muted-foreground">
            {isHttps ? <Lock className="h-3 w-3 text-emerald-400" /> : <Globe className="h-3 w-3" />}
          </span>
          <Input
            value={state.urlDraft}
            onFocus={() => dispatch({ type: 'set_url_focused', focused: true })}
            onBlur={() => dispatch({ type: 'set_url_focused', focused: false })}
            onChange={(e) => dispatch({ type: 'set_url_draft', url: e.target.value })}
            placeholder="Enter localhost:5173 or any HTTPS URL (no X-Frame-Options limits)..."
            aria-label="Browser address bar"
            className="h-7 pl-7 pr-20 font-mono text-[11.5px] bg-background/90"
          />
          <div className="absolute right-1 flex items-center gap-0.5">
            {activeTab?.url && /^https?:\/\//i.test(activeTab.url) && (
              <HintTooltip label="Open in default browser">
                <button
                  type="button"
                  aria-label="Open in external browser"
                  onClick={() => openExternalURL(activeTab.url)}
                  className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                >
                  <ExternalLink className="h-3 w-3" />
                </button>
              </HintTooltip>
            )}
            <Button
              type="submit"
              size="sm"
              variant="secondary"
              disabled={!canInteract || !state.urlDraft.trim()}
              className="h-6 px-2 text-[10.5px]"
            >
              Go
            </Button>
          </div>
        </form>

        <HintTooltip label={state.annotateMode ? 'Cancel Element Picker (Esc)' : 'Annotate Mode: pick DOM element & tag @bot'}>
          <Button
            size="sm"
            variant={state.annotateMode ? 'default' : 'ghost'}
            disabled={!activeTab}
            aria-pressed={state.annotateMode}
            onClick={handleToggleAnnotateMode}
            className="h-7 px-2 text-[11px]"
          >
            <Crosshair className="h-3.5 w-3.5" />
            <span className="hidden lg:inline">Annotate</span>
          </Button>
        </HintTooltip>

        <HintTooltip label="Capture screenshot / crop region & send to chat">
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={!activeTab || isCapturingScreenshot}
            aria-label="Capture screenshot"
            onClick={handleCaptureScreenshot}
          >
            {isCapturingScreenshot ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Camera className="h-3.5 w-3.5" />
            )}
          </Button>
        </HintTooltip>

        <HintTooltip label="Toggle Console & Network logs (redacted)">
          <Button
            size="sm"
            variant={state.drawerOpen ? 'secondary' : 'ghost'}
            disabled={!activeTab}
            onClick={() => dispatch({ type: 'toggle_drawer' })}
            className="h-7 px-2 text-[11px]"
          >
            <TerminalSquare className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">DevTools</span>
          </Button>
        </HintTooltip>

        {/* Orca-style More Browser Actions Menu (...) */}
        <div ref={moreMenuRef} className="relative">
          <HintTooltip label="Browser options (viewport, cookies, screenshot)">
            <Button
              size="icon-sm"
              variant={state.moreMenuOpen ? 'secondary' : 'ghost'}
              disabled={!activeTab}
              aria-label="Browser options"
              aria-expanded={state.moreMenuOpen}
              onClick={() => dispatch({ type: 'toggle_more_menu' })}
            >
              <MoreHorizontal className="h-3.5 w-3.5" />
            </Button>
          </HintTooltip>

          {state.moreMenuOpen && activeTab && (
            <div
              role="menu"
              aria-label="Browser options menu"
              className="absolute right-0 top-8 z-40 w-60 rounded-lg border border-border bg-popover/98 p-1 text-[11.5px] shadow-2xl backdrop-blur"
            >
              <ContextMenuItem
                icon={Copy}
                label="Copy link"
                onClick={() => {
                  dispatch({ type: 'toggle_more_menu', open: false });
                  void navigator.clipboard?.writeText(activeTab.url);
                  dispatch({ type: 'set_status_banner', message: 'Link copied to clipboard' });
                }}
              />
              <ContextMenuItem
                icon={Camera}
                label="Save screenshot"
                onClick={() => {
                  dispatch({ type: 'toggle_more_menu', open: false });
                  handleCaptureScreenshot();
                }}
              />
              {/^https?:\/\//i.test(activeTab.url) && (
                <ContextMenuItem
                  icon={ExternalLink}
                  label="Open in default browser"
                  onClick={() => {
                    dispatch({ type: 'toggle_more_menu', open: false });
                    openExternalURL(activeTab.url);
                  }}
                />
              )}

              <div className="my-1 h-px bg-border/70" />
              <div className="px-2 py-1 text-[9.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                Viewport Preset
              </div>
              {(['responsive', 'desktop', 'tablet', 'mobile'] as BrowserViewportPreset[]).map((preset) => {
                const PresetIcon =
                  preset === 'mobile' ? Smartphone : preset === 'tablet' ? Tablet : Monitor;
                const active = state.viewportPreset === preset;
                return (
                  <button
                    key={preset}
                    type="button"
                    role="menuitemradio"
                    aria-checked={active}
                    onClick={() => dispatch({ type: 'set_viewport_preset', preset })}
                    className={cn(
                      'flex w-full items-center justify-between rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                      active
                        ? 'bg-accent text-foreground font-medium'
                        : 'text-foreground/85 hover:bg-accent/60 hover:text-foreground',
                    )}
                  >
                    <span className="flex items-center gap-2 truncate">
                      <PresetIcon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                      <span className="truncate">{VIEWPORT_PRESETS[preset].label}</span>
                    </span>
                    {active && <Check className="h-3 w-3 shrink-0 text-violet-400" />}
                  </button>
                );
              })}

              <div className="my-1 h-px bg-border/70" />
              <button
                type="button"
                role="menuitem"
                disabled={isClearingData}
                onClick={handleClearData}
                className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-rose-400 hover:bg-rose-500/12 transition-colors cursor-pointer disabled:opacity-50"
              >
                <Trash2 className="h-3.5 w-3.5 shrink-0" />
                <span>{isClearingData ? 'Clearing...' : 'Clear browsing data'}</span>
              </button>
            </div>
          )}
        </div>
      </div>

      {/* Annotate Mode active helper banner */}
      {state.annotateMode && activeTab && (
        <div className="flex items-center justify-between gap-2 border-b border-primary/40 bg-primary/15 px-3 py-1 text-[11px] text-violet-100">
          <span className="flex items-center gap-1.5">
            <Crosshair className="h-3.5 w-3.5 text-violet-300" />
            <span>
              <strong>Annotate Mode:</strong> Click an element to pin, or hold &amp; drag to select a region and tag <code className="font-mono text-violet-200">@bot</code>
            </span>
          </span>
          <Button size="sm" variant="ghost" className="h-5 px-2 text-[10.5px]" onClick={handleCancelAnnotateMode}>
            Cancel (Esc)
          </Button>
        </div>
      )}

      {/* Transient confirmation toast banner */}
      {state.statusBanner && (
        <div className="flex items-center justify-between border-b border-emerald-500/30 bg-emerald-500/10 px-3 py-1 text-[11px] text-emerald-200">
          <span>{state.statusBanner}</span>
          <button
            type="button"
            onClick={() => dispatch({ type: 'set_status_banner', message: null })}
            className="text-emerald-300 hover:text-white cursor-pointer"
          >
            <X className="h-3 w-3" />
          </button>
        </div>
      )}

      {/* Error banner if Chromium missing or navigation failed */}
      {state.errorMessage && (
        <div className="flex items-center justify-between gap-2 border-b border-destructive/40 bg-destructive/12 px-3 py-1.5 text-[11px] text-rose-200">
          <span className="truncate">{state.errorMessage}</span>
          <button
            type="button"
            onClick={() => dispatch({ type: 'set_error', message: null })}
            className="text-rose-300 hover:text-white cursor-pointer"
          >
            <X className="h-3 w-3" />
          </button>
        </div>
      )}

      {/* Main Interactive CDP Screencast Viewport */}
      <div
        ref={viewportContainerRef}
        tabIndex={0}
        onKeyDown={(e) => {
          if (!activeTab) return;
          if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'v') {
            e.preventDefault();
            navigator.clipboard?.readText().then((txt) => {
              if (txt) sendInput({ kind: 'text', text: txt });
            }).catch(() => {});
            return;
          }
          e.preventDefault();
          const modifiers = computeModifiers(e);
          if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
            sendInput({ kind: 'text', text: e.key, modifiers });
            return;
          }
          sendInput({
            kind: 'key_down',
            key: e.key,
            code: e.code,
            text: e.key === 'Enter' ? '\r' : undefined,
            modifiers,
          });
        }}
        onKeyUp={(e) => {
          if (!activeTab) return;
          if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) return;
          e.preventDefault();
          sendInput({
            kind: 'key_up',
            key: e.key,
            code: e.code,
            modifiers: computeModifiers(e),
          });
        }}
        className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-[#0c0f14] focus:outline-none"
      >
        {!activeTab ? (
          <div className="flex max-w-md flex-col items-center gap-3 p-8 text-center">
            <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-border bg-card text-violet-400">
              <Globe className="h-5 w-5" />
            </div>
            <div className="space-y-1">
              <div className="text-sm font-semibold text-foreground">Embedded Chromium CDP Browser</div>
              <p className="text-xs text-muted-foreground leading-relaxed">
                Open local dev servers or any external HTTPS site (no <code className="font-mono text-violet-300">X-Frame-Options</code> limits).
                Bots can inspect console/network logs and take screenshots via <code className="font-mono text-violet-300">conduit_browser_*</code>.
              </p>
            </div>
            <div className="flex flex-wrap justify-center gap-1.5 pt-1">
              {QUICK_URLS.map((item) => (
                <Button
                  key={item.url}
                  size="sm"
                  variant="outline"
                  disabled={!canInteract || isCreatingTab}
                  onClick={() => {
                    const { width, height } = getContainerSize();
                    handleOpenTab(item.url, width, height);
                  }}
                  className="h-7 font-mono text-[11px]"
                >
                  {item.label}
                </Button>
              ))}
            </div>
          </div>
        ) : nativeMode ? (
          <div className="flex h-full w-full items-center justify-center bg-[#0c0f14] text-xs text-muted-foreground/60">
            {state.moreMenuOpen || state.lastScreenshot || state.annotationDraft ? (
              <span>Native WKWebView paused while overlay is open</span>
            ) : (
              <span>Native macOS WKWebView active · {activeTab.url}</span>
            )}
          </div>
        ) : state.lastFrameSrc ? (
          <img
            ref={(node) => {
              imgRef.current = node;
              if (node && latestSrcRef.current && !node.src) {
                node.src = latestSrcRef.current;
              }
            }}
            alt={activeTab.title || activeTab.url}
            draggable={false}
            onMouseMove={(e) => {
              const now = Date.now();
              if (now - lastMoveSentRef.current < 50) return;
              lastMoveSentRef.current = now;
              const pt = mapPointerToViewport(e.clientX, e.clientY);
              if (pt) {
                sendInput({ kind: 'mouse_move', x: pt.x, y: pt.y, modifiers: computeModifiers(e) });
              }
            }}
            onMouseDown={(e) => {
              if (state.contextMenu) {
                dispatch({ type: 'close_context_menu' });
              }
              viewportContainerRef.current?.focus();
              if (e.button === 2) return;
              const pt = mapPointerToViewport(e.clientX, e.clientY);
              if (pt && state.annotateMode) {
                e.preventDefault();
                const startX = e.clientX;
                const startY = e.clientY;
                const imgEl = imgRef.current;
                const onUp = (upEvent: MouseEvent) => {
                  window.removeEventListener('mouseup', onUp);
                  const dist = Math.hypot(upEvent.clientX - startX, upEvent.clientY - startY);
                  if (dist >= 8 && imgEl) {
                    const rect = imgEl.getBoundingClientRect();
                    if (rect.width > 0 && rect.height > 0) {
                      const x0 = Math.max(0, Math.min(1, (Math.min(startX, upEvent.clientX) - rect.left) / rect.width));
                      const y0 = Math.max(0, Math.min(1, (Math.min(startY, upEvent.clientY) - rect.top) / rect.height));
                      const x1 = Math.max(0, Math.min(1, (Math.max(startX, upEvent.clientX) - rect.left) / rect.width));
                      const y1 = Math.max(0, Math.min(1, (Math.max(startY, upEvent.clientY) - rect.top) / rect.height));
                      if (x1 - x0 > 0.02 && y1 - y0 > 0.02) {
                        void handleAnnotateRegion({ x: x0, y: y0, width: x1 - x0, height: y1 - y0 });
                        return;
                      }
                    }
                  }
                  void handleInspectAndAnnotateAt(pt.x, pt.y);
                };
                window.addEventListener('mouseup', onUp);
                return;
              }
              if (pt) {
                sendInput({
                  kind: 'mouse_down',
                  x: pt.x,
                  y: pt.y,
                  button: mapMouseButton(e.button),
                  click_count: e.detail || 1,
                  modifiers: computeModifiers(e),
                });
              }
            }}
            onMouseUp={(e) => {
              if (e.button === 2 || state.annotateMode) return;
              const pt = mapPointerToViewport(e.clientX, e.clientY);
              if (pt) {
                sendInput({
                  kind: 'mouse_up',
                  x: pt.x,
                  y: pt.y,
                  button: mapMouseButton(e.button),
                  click_count: e.detail || 1,
                  modifiers: computeModifiers(e),
                });
              }
            }}
            onWheel={(e) => {
              const pt = mapPointerToViewport(e.clientX, e.clientY);
              if (!pt) return;
              const pw = pendingWheelRef.current;
              pw.x = pt.x;
              pw.y = pt.y;
              pw.dx += e.deltaX;
              pw.dy += e.deltaY;
              pw.modifiers = computeModifiers(e);
              if (pw.rafId === null) {
                pw.rafId = requestAnimationFrame(() => {
                  const dx = pw.dx;
                  const dy = pw.dy;
                  pw.dx = 0;
                  pw.dy = 0;
                  pw.rafId = null;
                  if (dx !== 0 || dy !== 0) {
                    sendInput({
                      kind: 'wheel',
                      x: pw.x,
                      y: pw.y,
                      delta_x: dx,
                      delta_y: dy,
                      modifiers: pw.modifiers,
                    });
                  }
                });
              }
            }}
            onContextMenu={(e) => {
              e.preventDefault();
              const container = viewportContainerRef.current;
              const pt = mapPointerToViewport(e.clientX, e.clientY);
              if (!container || !pt) return;
              const rect = container.getBoundingClientRect();
              const menuW = 216;
              const menuH = 260;
              const x = Math.max(8, Math.min(e.clientX - rect.left, rect.width - menuW - 8));
              const y = Math.max(8, Math.min(e.clientY - rect.top, rect.height - menuH - 8));
              dispatch({ type: 'open_context_menu', x, y });
              void handleHitTest(pt.x, pt.y).then((hit) => {
                if (hit) dispatch({ type: 'update_context_hit', hit });
              });
            }}
            className={cn(
              'block h-auto w-auto max-h-full max-w-full',
              state.annotateMode ? 'cursor-crosshair' : 'cursor-default',
            )}
          />
        ) : (
          <div className="flex flex-col items-center gap-2 text-xs text-muted-foreground">
            <Loader2 className="h-5 w-5 animate-spin text-violet-400" />
            <span>Connecting to Chromium CDP screencast...</span>
            <span className="font-mono text-[10.5px] text-muted-foreground/70">{activeTab.url}</span>
          </div>
        )}

        {/* Custom Browser Right-Click Context Menu */}
        {state.contextMenu && activeTab && (
          <div
            ref={contextMenuRef}
            role="menu"
            aria-label="Browser context menu"
            style={{ left: state.contextMenu.x, top: state.contextMenu.y }}
            className="absolute z-30 w-54 rounded-lg border border-border bg-popover/98 p-1 text-[11.5px] shadow-2xl backdrop-blur"
          >
            {state.contextMenu.hit?.link_url && (
              <>
                <ContextMenuItem
                  icon={ExternalLink}
                  label="Open link in new tab"
                  onClick={() => {
                    const url = state.contextMenu?.hit?.link_url;
                    dispatch({ type: 'close_context_menu' });
                    if (url) {
                      const { width, height } = getContainerSize();
                      handleOpenTab(url, width, height);
                    }
                  }}
                />
                <ContextMenuItem
                  icon={Copy}
                  label="Copy link address"
                  onClick={() => {
                    const url = state.contextMenu?.hit?.link_url;
                    dispatch({ type: 'close_context_menu' });
                    if (url) void navigator.clipboard?.writeText(url);
                  }}
                />
                <div className="my-1 h-px bg-border/70" />
              </>
            )}

            {state.contextMenu.hit?.selection_text && (
              <ContextMenuItem
                icon={Copy}
                label="Copy selection"
                onClick={() => {
                  const txt = state.contextMenu?.hit?.selection_text;
                  dispatch({ type: 'close_context_menu' });
                  if (txt) void navigator.clipboard?.writeText(txt);
                }}
              />
            )}

            {state.contextMenu.hit?.is_editable && (
              <ContextMenuItem
                icon={ClipboardPaste}
                label="Paste"
                onClick={() => {
                  dispatch({ type: 'close_context_menu' });
                  navigator.clipboard?.readText().then((txt) => {
                    if (txt) sendInput({ kind: 'text', text: txt });
                  }).catch(() => {});
                }}
              />
            )}

            {(state.contextMenu.hit?.selection_text || state.contextMenu.hit?.is_editable) && (
              <div className="my-1 h-px bg-border/70" />
            )}

            <ContextMenuItem
              icon={ArrowLeft}
              label="Back"
              disabled={!activeTab.can_go_back}
              onClick={() => {
                dispatch({ type: 'close_context_menu' });
                handleBack();
              }}
            />
            <ContextMenuItem
              icon={ArrowRight}
              label="Forward"
              disabled={!activeTab.can_go_forward}
              onClick={() => {
                dispatch({ type: 'close_context_menu' });
                handleForward();
              }}
            />
            <ContextMenuItem
              icon={RotateCw}
              label="Reload"
              onClick={() => {
                dispatch({ type: 'close_context_menu' });
                handleReload();
              }}
            />
            <div className="my-1 h-px bg-border/70" />
            <ContextMenuItem
              icon={Camera}
              label="Take PNG Screenshot"
              onClick={() => {
                dispatch({ type: 'close_context_menu' });
                handleCaptureScreenshot();
              }}
            />
            <ContextMenuItem
              icon={TerminalSquare}
              label={state.drawerOpen ? 'Hide DevTools Logs' : 'Inspect (Console & Network)'}
              onClick={() => {
                dispatch({ type: 'close_context_menu' });
                dispatch({ type: 'toggle_drawer' });
              }}
            />
            {state.contextMenu.hit?.selector && (
              <div className="mt-1 border-t border-border/70 px-2 pt-1 font-mono text-[9.5px] text-muted-foreground truncate">
                {state.contextMenu.hit.selector}
              </div>
            )}
          </div>
        )}

        {/* Screenshot Preview Toast Modal */}
        {state.lastScreenshot && (
          <div className="absolute bottom-3 right-3 z-20 w-72 rounded-lg border border-border bg-popover/95 p-2.5 shadow-2xl backdrop-blur space-y-2">
            <div className="flex items-center justify-between text-[11px] font-medium">
              <span className="flex items-center gap-1.5">
                <Camera className="h-3.5 w-3.5 text-violet-400" />
                Screenshot captured
              </span>
              <button
                type="button"
                aria-label="Close screenshot preview"
                onClick={() => dispatch({ type: 'set_screenshot', shot: null })}
                className="text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
            <img
              src={`data:${state.lastScreenshot.mime_type};base64,${state.lastScreenshot.data_base64}`}
              alt="Captured screenshot"
              className="max-h-36 w-full rounded border border-border object-contain bg-black"
            />
            <div className="flex items-center justify-between text-[10px] text-muted-foreground">
              <span className="font-mono">
                {state.lastScreenshot.viewport_width}×{state.lastScreenshot.viewport_height}
              </span>
              <a
                href={`data:${state.lastScreenshot.mime_type};base64,${state.lastScreenshot.data_base64}`}
                download={`conduit-browser-${Date.now()}.png`}
                className="inline-flex items-center gap-1 text-violet-300 hover:underline"
              >
                <Download className="h-3 w-3" />
                Save PNG
              </a>
            </div>
          </div>
        )}
      </div>

      {/* Resizable Collapsible DevTools Drawer: Redacted Console & Network Inspector */}
      {state.drawerOpen && activeTab && (
        <div
          style={{ height: `${state.drawerHeight}px` }}
          className="flex min-h-[130px] shrink-0 flex-col overflow-hidden border-t border-border bg-panel/95 select-text"
        >
          {/* Draggable vertical resize handle */}
          <div
            role="separator"
            aria-orientation="horizontal"
            aria-label="Resize DevTools drawer"
            onMouseDown={startDrawerResize}
            className="flex h-2 shrink-0 cursor-ns-resize items-center justify-center bg-rail/60 hover:bg-primary/25 transition-colors"
          >
            <div className="h-0.5 w-10 rounded-full bg-border" />
          </div>

          <div className="flex items-center justify-between border-b border-border/70 px-2.5 py-1 text-[11px]">
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_drawer_tab', tab: 'console' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 cursor-pointer',
                  state.drawerTab === 'console'
                    ? 'bg-accent text-foreground font-medium'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <TerminalSquare className="h-3 w-3" />
                <span>Console ({consoleCount})</span>
              </button>
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_drawer_tab', tab: 'network' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 cursor-pointer',
                  state.drawerTab === 'network'
                    ? 'bg-accent text-foreground font-medium'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Network className="h-3 w-3" />
                <span>Network ({networkCount})</span>
              </button>
            </div>
            <div className="flex items-center gap-2 text-[10px] text-muted-foreground">
              <button
                type="button"
                onClick={handleClearLogs}
                className="rounded px-1.5 py-0.5 hover:bg-accent hover:text-foreground cursor-pointer"
              >
                Clear
              </button>
              <span className="inline-flex items-center gap-1 text-emerald-300/90">
                <ShieldCheck className="h-3 w-3" />
                Redacted ({logs?.total_redactions ?? 0})
              </span>
              <button
                type="button"
                aria-label="Close DevTools drawer"
                onClick={() => dispatch({ type: 'toggle_drawer', open: false })}
                className="text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div className="min-h-0 flex-1 overflow-hidden font-mono text-[11px]">
            {state.drawerTab === 'console' ? (
              <div className="h-full overflow-y-auto px-2.5 py-1.5">
                {!logs || logs.console.length === 0 ? (
                  <div className="py-6 text-center text-muted-foreground">No console messages yet</div>
                ) : (
                  <div className="space-y-1">
                    {logs.console.map((entry) => (
                      <div
                        key={entry.seq}
                        className={cn(
                          'flex items-start gap-2 rounded px-1.5 py-0.5',
                          entry.level === 'error'
                            ? 'bg-rose-500/10 text-rose-200'
                            : entry.level === 'warning'
                              ? 'bg-amber-500/10 text-amber-200'
                              : 'text-foreground/85',
                        )}
                      >
                        <span className="w-14 shrink-0 uppercase text-[9.5px] opacity-75">{entry.level}</span>
                        <span className="min-w-0 flex-1 break-all">{entry.text}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div className="grid h-full min-h-0 grid-cols-1 md:grid-cols-2 divide-x divide-border overflow-hidden">
                <div className={cn('min-h-0 h-full overflow-y-auto px-2 py-1', !selectedNetworkEntry && 'md:col-span-2')}>
                  {!logs || logs.network.length === 0 ? (
                    <div className="py-6 text-center text-muted-foreground">No network requests captured yet</div>
                  ) : (
                    <div className="space-y-0.5">
                      {logs.network.map((req) => {
                        const selected = req.seq === state.selectedNetworkSeq;
                        return (
                          <button
                            key={req.seq}
                            type="button"
                            onClick={() =>
                              dispatch({ type: 'select_network_seq', seq: selected ? null : req.seq })
                            }
                            className={cn(
                              'flex w-full items-center gap-2 rounded px-1.5 py-1 text-left transition-colors cursor-pointer',
                              selected ? 'bg-accent text-foreground ring-1 ring-primary/40' : 'hover:bg-accent/40',
                            )}
                          >
                            <span
                              className={cn(
                                'w-9 shrink-0 font-semibold',
                                req.failed || (req.status && req.status >= 400)
                                  ? 'text-rose-400'
                                  : req.status && req.status >= 300
                                    ? 'text-amber-300'
                                    : 'text-emerald-400',
                              )}
                            >
                              {req.failed ? 'ERR' : req.status || '...'}
                            </span>
                            <span className="w-11 shrink-0 text-violet-300">{req.method}</span>
                            {req.resource_type && (
                              <span className="w-12 shrink-0 truncate text-[9.5px] text-muted-foreground">
                                {req.resource_type}
                              </span>
                            )}
                            <span className="min-w-0 flex-1 truncate text-foreground/85">{req.url}</span>
                            {req.duration_ms !== undefined && (
                              <span className="shrink-0 text-[9.5px] text-muted-foreground">
                                {req.duration_ms}ms
                              </span>
                            )}
                            {req.redaction_count ? (
                              <Badge variant="secondary" className="text-[9px]">
                                redacted
                              </Badge>
                            ) : null}
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>

                {selectedNetworkEntry && (
                  <div className="min-h-0 h-full overflow-y-auto bg-background/70 p-2.5 space-y-2 text-[10.5px]">
                    <div className="flex items-center justify-between gap-2 border-b border-border/60 pb-1.5">
                      <span className="font-semibold text-foreground">
                        {selectedNetworkEntry.method} ·{' '}
                        {selectedNetworkEntry.failed ? 'FAILED' : `HTTP ${selectedNetworkEntry.status ?? 'pending'}`}
                        {selectedNetworkEntry.duration_ms !== undefined ? ` · ${selectedNetworkEntry.duration_ms}ms` : ''}
                      </span>
                      <button
                        type="button"
                        aria-label="Close network details"
                        onClick={() => dispatch({ type: 'select_network_seq', seq: null })}
                        className="text-muted-foreground hover:text-foreground cursor-pointer"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </div>
                    <div className="break-all text-sky-300">{selectedNetworkEntry.url}</div>
                    {selectedNetworkEntry.error_text && (
                      <div className="rounded bg-rose-500/12 px-2 py-1 text-rose-200">
                        {selectedNetworkEntry.error_text}
                      </div>
                    )}
                    {selectedNetworkEntry.mime_type && (
                      <div className="text-muted-foreground">
                        MIME: <span className="text-foreground/85">{selectedNetworkEntry.mime_type}</span>
                      </div>
                    )}
                    {selectedNetworkEntry.headers && Object.keys(selectedNetworkEntry.headers).length > 0 ? (
                      <div className="space-y-1">
                        <div className="text-[9.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                          Headers (Redacted)
                        </div>
                        <div className="space-y-0.5 rounded border border-border/60 bg-card/60 p-1.5">
                          {Object.entries(selectedNetworkEntry.headers).map(([k, v]) => (
                            <div key={k} className="break-all">
                              <span className="text-violet-300">{k}:</span>{' '}
                              <span className={cn(v === '[REDACTED]' ? 'text-amber-300' : 'text-foreground/85')}>
                                {v}
                              </span>
                            </div>
                          ))}
                        </div>
                      </div>
                    ) : (
                      <div className="text-muted-foreground/75">No captured headers for this resource.</div>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {/* CON-14 Visual Annotation & Screenshot Composer Modal */}
      {state.annotationDraft && (
        <AnnotationComposerModal
          mode={state.annotationDraft.mode}
          url={state.annotationDraft.url}
          viewportWidth={state.annotationDraft.viewportWidth}
          viewportHeight={state.annotationDraft.viewportHeight}
          screenshotBase64={state.annotationDraft.screenshotBase64}
          inspection={state.annotationDraft.inspection}
          initialCropRect={state.annotationDraft.initialCropRect}
          consoleEntries={logs?.console}
          networkEntries={logs?.network}
          bots={bots}
          groups={groups}
          canSendToChat={Boolean(onSendBrowserContext)}
          onSendToChat={async (payload) => {
            if (!onSendBrowserContext) return;
            await onSendBrowserContext(payload);
            dispatch({
              type: 'set_status_banner',
              message: 'Annotation & screenshot sent to active thread chat',
            });
          }}
          onClose={() => dispatch({ type: 'close_annotation_draft' })}
        />
      )}
    </div>
  );
}

function ContextMenuItem({
  icon: Icon,
  label,
  disabled,
  onClick,
}: {
  icon: typeof ArrowLeft;
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors',
        disabled
          ? 'text-muted-foreground/45 cursor-not-allowed'
          : 'text-foreground/90 hover:bg-accent hover:text-foreground cursor-pointer',
      )}
    >
      <Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
      <span className="truncate">{label}</span>
    </button>
  );
}
