import { useCallback, useEffect, useMemo, useReducer, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  BrowserConsoleEntryDTO,
  BrowserElementInspectionDTO,
  BrowserFrameDTO,
  BrowserHitTestDTO,
  BrowserInputEventDTO,
  BrowserLogsSnapshotDTO,
  BrowserNetworkEntryDTO,
  BrowserScreenshotDTO,
  BrowserTabDTO,
} from '@/shared/api/types';
import { createBrowserQueries } from '../api/queries';
import { createBrowserCommands } from '../api/commands';
import type { NormalizedCropRect } from '../lib/annotationPacket';

export type BrowserDrawerTab = 'console' | 'network';
export type BrowserViewportPreset = 'responsive' | 'desktop' | 'tablet' | 'mobile';

export const DRAWER_HEIGHT = { initial: 224, min: 130, max: 520 };

export const VIEWPORT_PRESETS: Record<
  BrowserViewportPreset,
  { label: string; width?: number; height?: number }
> = {
  responsive: { label: 'Responsive' },
  desktop: { label: 'Desktop (1440×900)', width: 1440, height: 900 },
  tablet: { label: 'Tablet (768×1024)', width: 768, height: 1024 },
  mobile: { label: 'Mobile (390×844)', width: 390, height: 844 },
};

export interface BrowserContextMenuState {
  hit: BrowserHitTestDTO | null;
}

export interface BrowserAnnotationDraft {
  mode: 'element' | 'screenshot';
  url: string;
  viewportWidth: number;
  viewportHeight: number;
  screenshotBase64: string;
  inspection?: BrowserElementInspectionDTO | null;
  initialCropRect?: NormalizedCropRect | null;
}

export interface BrowserWorkspaceUIState {
  activeTabId: string | null;
  urlDraft: string;
  urlFocused: boolean;
  drawerOpen: boolean;
  drawerTab: BrowserDrawerTab;
  drawerHeight: number;
  selectedNetworkSeq: number | null;
  annotateMode: boolean;
  annotationDraft: BrowserAnnotationDraft | null;
  streamState: 'idle' | 'connecting' | 'live' | 'error';
  lastFrameSrc: string | null;
  frameWidth: number;
  frameHeight: number;
  lastScreenshot: BrowserScreenshotDTO | null;
  contextMenu: BrowserContextMenuState | null;
  viewportPreset: BrowserViewportPreset;
  moreMenuOpen: boolean;
  statusBanner: string | null;
  errorMessage: string | null;
}

export type BrowserWorkspaceUIAction =
  | { type: 'select_tab'; id: string | null; url?: string }
  | { type: 'set_url_draft'; url: string }
  | { type: 'sync_url_from_tab'; url: string }
  | { type: 'set_url_focused'; focused: boolean }
  | { type: 'toggle_drawer'; open?: boolean }
  | { type: 'set_drawer_tab'; tab: BrowserDrawerTab }
  | { type: 'set_drawer_height'; height: number }
  | { type: 'select_network_seq'; seq: number | null }
  | { type: 'set_annotate_mode'; enabled: boolean }
  | { type: 'open_annotation_draft'; draft: BrowserAnnotationDraft }
  | { type: 'close_annotation_draft' }
  | { type: 'set_stream_state'; state: BrowserWorkspaceUIState['streamState']; error?: string | null }
  | { type: 'receive_frame'; src: string; width: number; height: number }
  | { type: 'set_screenshot'; shot: BrowserScreenshotDTO | null }
  | { type: 'open_context_menu' }
  | { type: 'update_context_hit'; hit: BrowserHitTestDTO }
  | { type: 'close_context_menu' }
  | { type: 'toggle_more_menu'; open?: boolean }
  | { type: 'set_viewport_preset'; preset: BrowserViewportPreset }
  | { type: 'set_status_banner'; message: string | null }
  | { type: 'set_error'; message: string | null };

export const initialBrowserWorkspaceUIState: BrowserWorkspaceUIState = {
  activeTabId: null,
  urlDraft: '',
  urlFocused: false,
  drawerOpen: false,
  drawerTab: 'console',
  drawerHeight: DRAWER_HEIGHT.initial,
  selectedNetworkSeq: null,
  annotateMode: false,
  annotationDraft: null,
  streamState: 'idle',
  lastFrameSrc: null,
  frameWidth: 1280,
  frameHeight: 800,
  lastScreenshot: null,
  contextMenu: null,
  viewportPreset: 'responsive',
  moreMenuOpen: false,
  statusBanner: null,
  errorMessage: null,
};

export function browserWorkspaceReducer(
  state: BrowserWorkspaceUIState,
  action: BrowserWorkspaceUIAction,
): BrowserWorkspaceUIState {
  switch (action.type) {
    case 'select_tab':
      if (state.activeTabId === action.id) return state;
      return {
        ...state,
        activeTabId: action.id,
        urlDraft: action.url ?? '',
        lastFrameSrc: null,
        streamState: action.id ? 'connecting' : 'idle',
        errorMessage: null,
      };
    case 'set_url_draft':
      return { ...state, urlDraft: action.url };
    case 'sync_url_from_tab':
      if (state.urlFocused) return state;
      return { ...state, urlDraft: action.url };
    case 'set_url_focused':
      return { ...state, urlFocused: action.focused };
    case 'toggle_drawer':
      return {
        ...state,
        drawerOpen: action.open !== undefined ? action.open : !state.drawerOpen,
      };
    case 'set_drawer_tab':
      return { ...state, drawerTab: action.tab, drawerOpen: true };
    case 'set_drawer_height':
      return { ...state, drawerHeight: Math.max(DRAWER_HEIGHT.min, Math.min(DRAWER_HEIGHT.max, Math.round(action.height))) };
    case 'select_network_seq':
      return { ...state, selectedNetworkSeq: action.seq };
    case 'set_annotate_mode':
      return { ...state, annotateMode: action.enabled };
    case 'open_annotation_draft':
      return { ...state, annotateMode: false, annotationDraft: action.draft, moreMenuOpen: false };
    case 'close_annotation_draft':
      return { ...state, annotationDraft: null };
    case 'set_stream_state':
      return {
        ...state,
        streamState: action.state,
        errorMessage: action.error !== undefined ? action.error : state.errorMessage,
      };
    case 'receive_frame':
      return {
        ...state,
        streamState: 'live',
        lastFrameSrc: action.src,
        frameWidth: action.width > 0 ? action.width : state.frameWidth,
        frameHeight: action.height > 0 ? action.height : state.frameHeight,
        errorMessage: null,
      };
    case 'set_screenshot':
      return { ...state, lastScreenshot: action.shot };
    case 'open_context_menu':
      return { ...state, contextMenu: { hit: null } };
    case 'update_context_hit':
      if (!state.contextMenu) return state;
      return { ...state, contextMenu: { hit: action.hit } };
    case 'close_context_menu':
      if (!state.contextMenu) return state;
      return { ...state, contextMenu: null };
    case 'toggle_more_menu':
      return {
        ...state,
        moreMenuOpen: action.open !== undefined ? action.open : !state.moreMenuOpen,
      };
    case 'set_viewport_preset':
      return { ...state, viewportPreset: action.preset, moreMenuOpen: false };
    case 'set_status_banner':
      return { ...state, statusBanner: action.message };
    case 'set_error':
      return { ...state, errorMessage: action.message };
    default:
      return state;
  }
}

interface BrowserStreamHandle {
  sendInput: (ev: BrowserInputEventDTO) => void;
  resize: (width: number, height: number) => void;
  close: () => void;
}

function attachBrowserStream(
  transport: DaemonTransport,
  tabId: string,
  callbacks: {
    onFrame: (frame: BrowserFrameDTO) => void;
    onState: (state: BrowserWorkspaceUIState['streamState'], error?: string | null) => void;
  },
): BrowserStreamHandle {
  const cmds = createBrowserCommands(transport);
  const wailsApp = typeof window !== 'undefined' ? window.go?.main?.App : undefined;
  const wailsEvents = typeof window !== 'undefined' ? window.runtime?.EventsOn : undefined;

  if (wailsEvents && wailsApp?.AttachBrowserTab) {
    callbacks.onState('connecting', null);
    let closed = false;
    const unsub = wailsEvents('browser:frame', (payload: unknown) => {
      if (closed || !payload || typeof payload !== 'object') return;
      const frame = payload as BrowserFrameDTO;
      if (frame.tab_id !== tabId) return;
      callbacks.onFrame(frame);
    });
    wailsApp.AttachBrowserTab(tabId).catch((err) => {
      if (!closed) {
        callbacks.onState('error', err instanceof Error ? err.message : 'Failed to attach browser stream');
      }
    });
    return {
      sendInput: (ev) => {
        if (closed) return;
        if (wailsApp.SendBrowserInput) {
          wailsApp
            .SendBrowserInput(tabId, ev as unknown as Record<string, unknown>)
            .catch(() => cmds.dispatchInput(tabId, ev));
        } else {
          void cmds.dispatchInput(tabId, ev);
        }
      },
      resize: (width, height) => {
        if (closed) return;
        if (wailsApp.ResizeBrowserTab) {
          wailsApp.ResizeBrowserTab(tabId, width, height).catch(() => cmds.resize(tabId, width, height));
        } else {
          void cmds.resize(tabId, width, height);
        }
      },
      close: () => {
        if (closed) return;
        closed = true;
        unsub?.();
        wailsApp.DetachBrowserTab?.(tabId);
      },
    };
  }

  let ws: WebSocket | null = null;
  let closed = false;
  callbacks.onState('connecting', null);

  transport
    .issueWSTicket()
    .then(({ ticket }) => {
      if (closed) return;
      const base = (transport.wsBaseURL || transport.baseURL || window.location.origin)
        .replace(/^https:/, 'wss:')
        .replace(/^http:/, 'ws:')
        .replace(/\/+$/, '');
      const sock = new WebSocket(
        `${base}/api/v1/browser/tabs/${encodeURIComponent(tabId)}/ws?ticket=${encodeURIComponent(ticket)}`,
      );
      ws = sock;
      sock.onopen = () => {
        if (!closed) callbacks.onState('live', null);
      };
      sock.onmessage = (evt) => {
        if (closed || typeof evt.data !== 'string') return;
        try {
          const frame = JSON.parse(evt.data) as BrowserFrameDTO;
          callbacks.onFrame(frame);
        } catch {
          // ignore malformed frame
        }
      };
      sock.onerror = () => {
        if (!closed) callbacks.onState('error', 'Browser screencast WebSocket error');
      };
      sock.onclose = () => {
        if (!closed) callbacks.onState('idle', null);
      };
    })
    .catch((err) => {
      if (!closed) {
        callbacks.onState('error', err instanceof Error ? err.message : 'Failed to issue WS ticket');
      }
    });

  return {
    sendInput: (ev) => {
      if (closed) return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', event: ev }));
      } else {
        void cmds.dispatchInput(tabId, ev);
      }
    },
    resize: (width, height) => {
      if (closed) return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', width, height }));
      } else {
        void cmds.resize(tabId, width, height);
      }
    },
    close: () => {
      closed = true;
      if (ws) {
        ws.close();
        ws = null;
      }
    },
  };
}

function normalizeClientURL(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed || trimmed.toLowerCase() === 'about:blank') return 'about:blank';
  if (trimmed.includes('://')) return trimmed;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith('localhost') ||
    lower.startsWith('127.0.0.1') ||
    lower.startsWith('[::1]') ||
    lower.startsWith('0.0.0.0')
  ) {
    return `http://${trimmed}`;
  }
  return `https://${trimmed}`;
}

export interface BrowserNavigationRequest {
  url: string;
  newTab: boolean;
  nonce: number;
}

export interface UseBrowserWorkspaceOptions {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  mockTabs?: BrowserTabDTO[];
  mockLogs?: BrowserLogsSnapshotDTO;
  /** High-frequency direct DOM frame callback (avoids React re-renders at 30fps in CDP mode). */
  onFramePixelData?: (dataURL: string, width: number, height: number) => void;
  pendingNavigationRequest?: BrowserNavigationRequest | null;
  onNavigationRequestHandled?: () => void;
}

const DRAWER_HEIGHT_STORAGE_KEY = 'conduit.browser.drawerHeight';

function readPersistedDrawerHeight(): number {
  try {
    const raw = typeof window !== 'undefined' ? window.localStorage?.getItem(DRAWER_HEIGHT_STORAGE_KEY) : null;
    const parsed = raw ? Number(raw) : NaN;
    if (Number.isFinite(parsed)) {
      return Math.max(DRAWER_HEIGHT.min, Math.min(DRAWER_HEIGHT.max, Math.round(parsed)));
    }
  } catch {
    // Ignore storage quota / privacy restrictions.
  }
  return DRAWER_HEIGHT.initial;
}

export function useBrowserWorkspace({
  transport,
  projectId,
  threadId,
  mockTabs,
  mockLogs,
  onFramePixelData,
  pendingNavigationRequest,
  onNavigationRequestHandled,
}: UseBrowserWorkspaceOptions) {
  const [state, dispatch] = useReducer(browserWorkspaceReducer, {
    ...initialBrowserWorkspaceUIState,
    drawerHeight: readPersistedDrawerHeight(),
  });
  const activeTabIdRef = useRef<string | null>(null);
  activeTabIdRef.current = state.activeTabId;
  const nativeViewportRef = useRef<{ width: number; height: number }>({ width: 1280, height: 800 });

  useEffect(() => {
    try {
      window.localStorage?.setItem(DRAWER_HEIGHT_STORAGE_KEY, String(state.drawerHeight));
    } catch {
      // Ignore storage restrictions.
    }
  }, [state.drawerHeight]);
  const queryClient = useQueryClient();
  const streamRef = useRef<BrowserStreamHandle | null>(null);
  const onFramePixelDataRef = useRef(onFramePixelData);
  onFramePixelDataRef.current = onFramePixelData;
  const liveMetaRef = useRef<{ live: boolean; w: number; h: number }>({ live: false, w: 0, h: 0 });

  const wailsApp = typeof window !== 'undefined' ? window.go?.main?.App : undefined;
  const wailsEvents = typeof window !== 'undefined' ? window.runtime?.EventsOn : undefined;

  // Detect macOS native WKWebView availability (120fps native compositor).
  const nativeAvailQuery = useQuery({
    queryKey: ['native-browser-available'],
    queryFn: async () => {
      if (!wailsApp?.NativeBrowserAvailable) return false;
      try {
        return await wailsApp.NativeBrowserAvailable();
      } catch {
        return false;
      }
    },
    staleTime: Infinity,
  });
  const nativeMode = Boolean(nativeAvailQuery.data && wailsApp?.NativeBrowserOpenTab);

  const api = useMemo(
    () =>
      transport
        ? { queries: createBrowserQueries(transport), commands: createBrowserCommands(transport) }
        : null,
    [transport],
  );

  const scopeProject = projectId || 'default';
  const nativeTabsKey = daemonKeys.nativeBrowserTabs(scopeProject);
  const cdpTabsKey = daemonKeys.browserTabs(projectId ?? '');

  // Native WKWebView tabs live in TanStack Query cache so switching Workbench tabs keeps them alive.
  const nativeTabsQuery = useQuery<BrowserTabDTO[]>({
    queryKey: nativeTabsKey,
    enabled: nativeMode,
    queryFn: () => queryClient.getQueryData<BrowserTabDTO[]>(nativeTabsKey) ?? [],
    initialData: () => queryClient.getQueryData<BrowserTabDTO[]>(nativeTabsKey) ?? [],
    staleTime: Infinity,
  });

  const cdpTabsQuery = useQuery({
    queryKey: cdpTabsKey,
    enabled: Boolean(!nativeMode && api && projectId),
    queryFn: async () => (await api!.queries.listTabs(projectId!)).tabs ?? [],
    staleTime: 10_000,
  });

  const tabs = nativeMode
    ? (nativeTabsQuery.data ?? [])
    : api && projectId
      ? (cdpTabsQuery.data ?? [])
      : (mockTabs ?? []);
  const activeTab = tabs.find((t) => t.id === state.activeTabId) ?? tabs[0] ?? null;

  // Subscribe to native macOS WKWebView navigation, new-tab, and redacted log events.
  useEffect(() => {
    if (!nativeMode || !wailsEvents) return;

    const unsubState = wailsEvents('native-browser:state', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return;
      const ev = raw as {
        tab_id: string;
        title: string;
        url: string;
        loading: boolean;
        can_go_back: boolean;
        can_go_forward: boolean;
      };
      queryClient.setQueryData<BrowserTabDTO[]>(nativeTabsKey, (prev) =>
        (prev ?? []).map((t) =>
          t.id === ev.tab_id
            ? {
                ...t,
                title: ev.title || t.title,
                url: ev.url || t.url,
                loading: Boolean(ev.loading),
                can_go_back: Boolean(ev.can_go_back),
                can_go_forward: Boolean(ev.can_go_forward),
                updated_at: new Date().toISOString(),
              }
            : t,
        ),
      );
    });

    const unsubNewTab = wailsEvents('native-browser:new-tab', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return;
      const url = (raw as { url?: string }).url;
      if (url) {
        const id = `ntab-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
        const now = new Date().toISOString();
        const newTab: BrowserTabDTO = {
          id,
          project_id: scopeProject,
          thread_id: threadId,
          profile_key: scopeProject,
          title: url,
          url,
          status: 'ready',
          loading: true,
          can_go_back: false,
          can_go_forward: false,
          viewport_width: 1280,
          viewport_height: 800,
          shared_with_bots: false,
          created_at: now,
          updated_at: now,
        };
        queryClient.setQueryData<BrowserTabDTO[]>(nativeTabsKey, (prev) => [...(prev ?? []), newTab]);
        dispatch({ type: 'select_tab', id, url });
        void wailsApp?.NativeBrowserOpenTab?.(id, url);
      }
    });

    const unsubLog = wailsEvents('native-browser:log', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return;
      const ev = raw as {
        tab_id: string;
        kind: 'console' | 'network';
        level?: string;
        text?: string;
        method?: string;
        url?: string;
        resource_type?: string;
        status?: number;
        status_text?: string;
        mime_type?: string;
        duration_ms?: number;
        headers?: Record<string, string>;
        failed?: boolean;
        error?: string;
        redaction_count?: number;
        timestamp?: string;
      };
      if (!ev.tab_id) return;
      const logKey = daemonKeys.browserLogs(ev.tab_id);
      queryClient.setQueryData<BrowserLogsSnapshotDTO>(logKey, (prev) => {
        const base: BrowserLogsSnapshotDTO = prev ?? {
          tab_id: ev.tab_id,
          url: '',
          console: [],
          network: [],
          total_redactions: 0,
        };
        const redactions = ev.redaction_count ?? 0;
        if (ev.kind === 'console') {
          const nextEntry: BrowserConsoleEntryDTO = {
            seq: (base.console[base.console.length - 1]?.seq ?? 0) + 1,
            level: ev.level || 'log',
            text: ev.text || '',
            source: 'console',
            redaction_count: redactions,
            timestamp: ev.timestamp || new Date().toISOString(),
          };
          return {
            ...base,
            console: [...base.console.slice(-249), nextEntry],
            total_redactions: base.total_redactions + redactions,
          };
        }
        const nextNet: BrowserNetworkEntryDTO = {
          seq: (base.network[base.network.length - 1]?.seq ?? 0) + 1,
          request_id: `nreq_${Date.now()}_${Math.random().toString(36).slice(2, 5)}`,
          method: ev.method || 'GET',
          url: ev.url || '',
          resource_type: ev.resource_type,
          status: ev.status,
          status_text: ev.status_text,
          mime_type: ev.mime_type,
          duration_ms: ev.duration_ms,
          headers: ev.headers,
          failed: ev.failed,
          error_text: ev.error,
          redaction_count: redactions,
          timestamp: ev.timestamp || new Date().toISOString(),
        };
        return {
          ...base,
          network: [...base.network.slice(-249), nextNet],
          total_redactions: base.total_redactions + redactions,
        };
      });
    });

    const unsubPicked = wailsEvents('native-browser:element-picked', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return;
      const ev = raw as BrowserElementInspectionDTO & {
        kind?: 'element_picked' | 'region_picked';
        tab_id?: string;
        screenshot_base64?: string;
        crop_rect?: NormalizedCropRect;
      };
      // Ignore picks emitted from a background tab so logs/context stay matched to the active tab.
      if (ev.tab_id && activeTabIdRef.current && ev.tab_id !== activeTabIdRef.current) {
        return;
      }
      if (ev.kind === 'region_picked' && ev.crop_rect) {
        dispatch({
          type: 'open_annotation_draft',
          draft: {
            mode: 'screenshot',
            url: ev.url || '',
            viewportWidth: ev.viewport_width || 1280,
            viewportHeight: ev.viewport_height || 800,
            screenshotBase64: ev.screenshot_base64 || '',
            inspection: null,
            initialCropRect: ev.crop_rect,
          },
        });
        return;
      }
      dispatch({
        type: 'open_annotation_draft',
        draft: {
          mode: 'element',
          url: ev.url || '',
          viewportWidth: ev.viewport_width || 1280,
          viewportHeight: ev.viewport_height || 800,
          screenshotBase64: ev.screenshot_base64 || '',
          inspection: ev,
        },
      });
    });

    const unsubCancelAnnotate = wailsEvents('native-browser:annotate-cancelled', (raw: unknown) => {
      if (raw && typeof raw === 'object' && 'tab_id' in raw) {
        const tid = (raw as { tab_id?: string }).tab_id;
        if (tid && activeTabIdRef.current && tid !== activeTabIdRef.current) return;
      }
      dispatch({ type: 'set_annotate_mode', enabled: false });
    });

    return () => {
      unsubState?.();
      unsubNewTab?.();
      unsubLog?.();
      unsubPicked?.();
      unsubCancelAnnotate?.();
    };
  }, [nativeMode, nativeTabsKey, queryClient, scopeProject, threadId, wailsApp, wailsEvents]);

  useEffect(() => {
    if (activeTab && activeTab.id !== state.activeTabId) {
      dispatch({ type: 'select_tab', id: activeTab.id, url: activeTab.url });
      if (nativeMode) {
        dispatch({ type: 'set_stream_state', state: 'live', error: null });
      }
    } else if (!activeTab && state.activeTabId !== null) {
      dispatch({ type: 'select_tab', id: null, url: '' });
    }
  }, [activeTab, nativeMode, state.activeTabId]);

  useEffect(() => {
    if (activeTab?.url) {
      dispatch({ type: 'sync_url_from_tab', url: activeTab.url });
    }
  }, [activeTab?.url]);

  // Attach live CDP screencast WebSocket only when NOT in native WKWebView mode.
  useEffect(() => {
    liveMetaRef.current = { live: false, w: 0, h: 0 };
    if (nativeMode) {
      streamRef.current?.close();
      streamRef.current = null;
      if (activeTab) {
        dispatch({ type: 'set_stream_state', state: 'live', error: null });
      }
      return;
    }
    if (!transport || !activeTab) {
      streamRef.current?.close();
      streamRef.current = null;
      return;
    }
    const handle = attachBrowserStream(transport, activeTab.id, {
      onFrame: (frame) => {
        if (frame.type === 'frame' && frame.data) {
          const mime = frame.mime_type || 'image/jpeg';
          const src = `data:${mime};base64,${frame.data}`;
          const w = frame.width ?? activeTab.viewport_width;
          const h = frame.height ?? activeTab.viewport_height;
          if (onFramePixelDataRef.current) {
            onFramePixelDataRef.current(src, w, h);
            if (!liveMetaRef.current.live || liveMetaRef.current.w !== w || liveMetaRef.current.h !== h) {
              liveMetaRef.current = { live: true, w, h };
              dispatch({ type: 'receive_frame', src, width: w, height: h });
            }
          } else {
            dispatch({ type: 'receive_frame', src, width: w, height: h });
          }
        }
      },
      onState: (st, err) => dispatch({ type: 'set_stream_state', state: st, error: err }),
    });
    streamRef.current = handle;
    return () => {
      handle.close();
      if (streamRef.current === handle) {
        streamRef.current = null;
      }
    };
  }, [nativeMode, transport, activeTab?.id]);

  // Redacted console & network logs (from local cache in native mode, or daemon API in CDP mode).
  const logsQuery = useQuery<BrowserLogsSnapshotDTO>({
    queryKey: daemonKeys.browserLogs(activeTab?.id ?? ''),
    enabled: Boolean(activeTab?.id && state.drawerOpen && (nativeMode || api)),
    queryFn: () => {
      if (nativeMode) {
        return (
          queryClient.getQueryData<BrowserLogsSnapshotDTO>(daemonKeys.browserLogs(activeTab!.id)) ?? {
            tab_id: activeTab!.id,
            url: activeTab!.url,
            console: [],
            network: [],
            total_redactions: 0,
          }
        );
      }
      return api!.queries.getLogs(activeTab!.id, 150);
    },
    refetchInterval: !nativeMode && state.drawerOpen ? 2000 : false,
  });

  const logs: BrowserLogsSnapshotDTO | null =
    (nativeMode || api) && activeTab ? (logsQuery.data ?? null) : (mockLogs ?? null);

  const createTabMutation = useMutation({
    mutationFn: async (opts?: { url?: string; width?: number; height?: number }) => {
      const normalized = normalizeClientURL(opts?.url || 'about:blank');
      if (nativeMode && wailsApp?.NativeBrowserOpenTab) {
        const id = `ntab-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
        await wailsApp.NativeBrowserOpenTab(id, normalized);
        const now = new Date().toISOString();
        const tab: BrowserTabDTO = {
          id,
          project_id: scopeProject,
          thread_id: threadId,
          profile_key: scopeProject,
          title: normalized === 'about:blank' ? 'New Tab' : normalized,
          url: normalized,
          status: 'ready',
          loading: normalized !== 'about:blank',
          can_go_back: false,
          can_go_forward: false,
          viewport_width: opts?.width ? Math.floor(opts.width) : 1280,
          viewport_height: opts?.height ? Math.floor(opts.height) : 800,
          shared_with_bots: false,
          created_at: now,
          updated_at: now,
        };
        return tab;
      }
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return (
        await api.commands.createTab(projectId, {
          thread_id: threadId,
          url: normalized,
          width: opts?.width && opts.width >= 320 ? Math.floor(opts.width) : 1280,
          height: opts?.height && opts.height >= 240 ? Math.floor(opts.height) : 800,
          shared_with_bots: true,
        })
      ).tab;
    },
    onSuccess: (tab) => {
      const targetKey = nativeMode ? nativeTabsKey : cdpTabsKey;
      queryClient.setQueryData<BrowserTabDTO[]>(targetKey, (prev) => {
        const list = prev ?? [];
        return list.some((t) => t.id === tab.id) ? list : [...list, tab];
      });
      dispatch({ type: 'select_tab', id: tab.id, url: tab.url });
      if (nativeMode) {
        dispatch({ type: 'set_stream_state', state: 'live', error: null });
      }
      dispatch({ type: 'set_error', message: null });
    },
    onError: (err) => {
      dispatch({
        type: 'set_error',
        message: err instanceof Error ? err.message : 'Failed to open browser tab',
      });
    },
  });

  const navigateMutation = useMutation({
    mutationFn: async ({ tabId, url }: { tabId: string; url: string }) => {
      const normalized = normalizeClientURL(url);
      if (nativeMode && wailsApp?.NativeBrowserNavigate) {
        await wailsApp.NativeBrowserNavigate(tabId, normalized);
        return {
          ...(tabs.find((t) => t.id === tabId) ?? activeTab!),
          url: normalized,
          loading: true,
        };
      }
      if (!api) throw new Error('Daemon unavailable');
      return (await api.commands.navigate(tabId, normalized)).tab;
    },
    onSuccess: (tab) => {
      const targetKey = nativeMode ? nativeTabsKey : cdpTabsKey;
      queryClient.setQueryData<BrowserTabDTO[]>(targetKey, (prev) =>
        (prev ?? []).map((t) => (t.id === tab.id ? tab : t)),
      );
      dispatch({ type: 'set_url_draft', url: tab.url });
      dispatch({ type: 'set_error', message: null });
    },
    onError: (err) => {
      dispatch({
        type: 'set_error',
        message: err instanceof Error ? err.message : 'Navigation failed',
      });
    },
  });

  const navActionMutation = useMutation({
    mutationFn: async ({ tabId, action }: { tabId: string; action: 'back' | 'forward' | 'reload' }) => {
      if (nativeMode) {
        if (action === 'back') await wailsApp?.NativeBrowserBack?.(tabId);
        else if (action === 'forward') await wailsApp?.NativeBrowserForward?.(tabId);
        else await wailsApp?.NativeBrowserReload?.(tabId);
        return tabs.find((t) => t.id === tabId) ?? null;
      }
      if (!api) throw new Error('Daemon unavailable');
      if (action === 'back') return (await api.commands.back(tabId)).tab;
      if (action === 'forward') return (await api.commands.forward(tabId)).tab;
      return (await api.commands.reload(tabId)).tab;
    },
    onSuccess: (tab) => {
      if (!tab || nativeMode) return;
      queryClient.setQueryData<BrowserTabDTO[]>(cdpTabsKey, (prev) =>
        (prev ?? []).map((t) => (t.id === tab.id ? tab : t)),
      );
    },
  });

  const closeTabMutation = useMutation({
    mutationFn: async (tabId: string) => {
      if (nativeMode) {
        await wailsApp?.NativeBrowserCloseTab?.(tabId);
        return;
      }
      if (!api) return;
      await api.commands.closeTab(tabId);
    },
    onSuccess: (_res, tabId) => {
      const targetKey = nativeMode ? nativeTabsKey : cdpTabsKey;
      queryClient.setQueryData<BrowserTabDTO[]>(targetKey, (prev) =>
        (prev ?? []).filter((t) => t.id !== tabId),
      );
    },
  });

  const screenshotMutation = useMutation({
    mutationFn: async (tab: BrowserTabDTO): Promise<BrowserScreenshotDTO> => {
      if (nativeMode && wailsApp?.NativeBrowserScreenshot) {
        const b64 = await wailsApp.NativeBrowserScreenshot(tab.id);
        return {
          tab_id: tab.id,
          url: tab.url,
          title: tab.title,
          mime_type: 'image/png',
          data_base64: b64,
          viewport_width: nativeViewportRef.current.width || state.frameWidth,
          viewport_height: nativeViewportRef.current.height || state.frameHeight,
          captured_at: new Date().toISOString(),
        };
      }
      if (!api) throw new Error('Daemon unavailable');
      const [shot, freshLogs] = await Promise.all([
        api.queries.getScreenshot(tab.id, false),
        api.queries.getLogs(tab.id, 150).catch(() => null),
      ]);
      if (freshLogs) {
        queryClient.setQueryData(daemonKeys.browserLogs(tab.id), freshLogs);
      }
      return shot;
    },
    onSuccess: (shot) => {
      dispatch({
        type: 'open_annotation_draft',
        draft: {
          mode: 'screenshot',
          url: shot.url,
          viewportWidth: shot.viewport_width,
          viewportHeight: shot.viewport_height,
          screenshotBase64: shot.data_base64,
          inspection: null,
        },
      });
    },
  });

  const clearDataMutation = useMutation({
    mutationFn: async (tabId: string) => {
      if (nativeMode && wailsApp?.NativeBrowserClearData) {
        await wailsApp.NativeBrowserClearData(tabId);
        return;
      }
      if (!api) throw new Error('Daemon unavailable');
      await api.commands.clearData(tabId);
      await api.commands.reload(tabId);
    },
    onSuccess: () => {
      dispatch({ type: 'toggle_more_menu', open: false });
      dispatch({ type: 'set_status_banner', message: 'Cookies & browser cache cleared' });
    },
    onError: (err) => {
      dispatch({
        type: 'set_error',
        message: err instanceof Error ? err.message : 'Failed to clear browsing data',
      });
    },
  });

  const handleOpenTab = useCallback(
    (url?: string, width?: number, height?: number) => {
      createTabMutation.mutate({ url, width, height });
    },
    [createTabMutation],
  );

  const handleNavigate = useCallback(
    (rawUrl?: string, width?: number, height?: number) => {
      const target = (rawUrl ?? state.urlDraft).trim();
      if (!target) return;
      if (!activeTab) {
        createTabMutation.mutate({ url: target, width, height });
        return;
      }
      navigateMutation.mutate({ tabId: activeTab.id, url: target });
    },
    [activeTab, createTabMutation, navigateMutation, state.urlDraft],
  );

  const handleCloseTab = useCallback(
    (tabId: string) => {
      closeTabMutation.mutate(tabId);
    },
    [closeTabMutation],
  );

  const sendInput = useCallback((ev: BrowserInputEventDTO) => {
    streamRef.current?.sendInput(ev);
  }, []);

  const resizeViewport = useCallback((width: number, height: number) => {
    streamRef.current?.resize(Math.round(width), Math.round(height));
  }, []);

  const setNativeBounds = useCallback(
    (tabId: string, x: number, y: number, width: number, height: number, visible: boolean) => {
      if (width > 0 && height > 0) {
        nativeViewportRef.current = { width: Math.round(width), height: Math.round(height) };
      }
      if (!nativeMode || !wailsApp?.NativeBrowserSetBounds) return;
      void wailsApp.NativeBrowserSetBounds(tabId, x, y, width, height, visible);
    },
    [nativeMode, wailsApp],
  );

  const hideAllNative = useCallback(() => {
    if (!nativeMode || !wailsApp?.NativeBrowserHideAll) return;
    void wailsApp.NativeBrowserHideAll();
  }, [nativeMode, wailsApp]);

  const handleHitTest = useCallback(
    async (x: number, y: number) => {
      if (nativeMode || !api || !activeTab) return null;
      try {
        return await api.queries.hitTest(activeTab.id, x, y);
      } catch {
        return null;
      }
    },
    [activeTab, api, nativeMode],
  );

  // Own native WKWebView annotate picker lifecycle per tab so switching tabs or
  // unmounting BrowserPanel never leaves blocking picker listeners behind.
  useEffect(() => {
    if (!nativeMode || !wailsApp?.NativeBrowserSetAnnotateMode) return;
    const tid = activeTab?.id;
    if (!tid) return;
    if (state.annotateMode) {
      void wailsApp.NativeBrowserSetAnnotateMode(tid, true);
    }
    return () => {
      if (state.annotateMode) {
        void wailsApp.NativeBrowserSetAnnotateMode?.(tid, false);
      }
    };
  }, [activeTab?.id, nativeMode, state.annotateMode, wailsApp]);

  const handleToggleAnnotateMode = useCallback(() => {
    if (!activeTab) return;
    const next = !state.annotateMode;
    dispatch({ type: 'set_annotate_mode', enabled: next });
    if (!next && nativeMode && wailsApp?.NativeBrowserSetAnnotateMode) {
      void wailsApp.NativeBrowserSetAnnotateMode(activeTab.id, false);
    }
  }, [activeTab, nativeMode, state.annotateMode, wailsApp]);

  const handleCancelAnnotateMode = useCallback(() => {
    if (!state.annotateMode) return;
    dispatch({ type: 'set_annotate_mode', enabled: false });
    if (nativeMode && activeTab && wailsApp?.NativeBrowserSetAnnotateMode) {
      void wailsApp.NativeBrowserSetAnnotateMode(activeTab.id, false);
    }
  }, [activeTab, nativeMode, state.annotateMode, wailsApp]);

  const handleInspectAndAnnotateAt = useCallback(
    async (x: number, y: number) => {
      if (!api || !activeTab) return;
      try {
        const [inspection, shot, freshLogs] = await Promise.all([
          api.queries.inspectElement(activeTab.id, x, y),
          api.queries.getScreenshot(activeTab.id, false),
          api.queries.getLogs(activeTab.id, 150).catch(() => null),
        ]);
        if (freshLogs) {
          queryClient.setQueryData(daemonKeys.browserLogs(activeTab.id), freshLogs);
        }
        dispatch({
          type: 'open_annotation_draft',
          draft: {
            mode: 'element',
            url: inspection.url || activeTab.url,
            viewportWidth: inspection.viewport_width || shot.viewport_width,
            viewportHeight: inspection.viewport_height || shot.viewport_height,
            screenshotBase64: shot.data_base64,
            inspection,
          },
        });
      } catch (err) {
        dispatch({ type: 'set_annotate_mode', enabled: false });
        dispatch({
          type: 'set_error',
          message: err instanceof Error ? err.message : 'Failed to inspect DOM element',
        });
      }
    },
    [activeTab, api],
  );

  const handleAnnotateRegion = useCallback(
    async (cropRect: NormalizedCropRect) => {
      if (!api || !activeTab) return;
      try {
        const [shot, freshLogs] = await Promise.all([
          api.queries.getScreenshot(activeTab.id, false),
          api.queries.getLogs(activeTab.id, 150).catch(() => null),
        ]);
        if (freshLogs) {
          queryClient.setQueryData(daemonKeys.browserLogs(activeTab.id), freshLogs);
        }
        dispatch({
          type: 'open_annotation_draft',
          draft: {
            mode: 'screenshot',
            url: shot.url || activeTab.url,
            viewportWidth: shot.viewport_width || state.frameWidth,
            viewportHeight: shot.viewport_height || state.frameHeight,
            screenshotBase64: shot.data_base64,
            inspection: null,
            initialCropRect: cropRect,
          },
        });
      } catch (err) {
        dispatch({ type: 'set_annotate_mode', enabled: false });
        dispatch({
          type: 'set_error',
          message: err instanceof Error ? err.message : 'Failed to capture region screenshot',
        });
      }
    },
    [activeTab, api, queryClient, state.frameHeight, state.frameWidth],
  );

  const handleClearLogs = useCallback(() => {
    if (!activeTab) return;
    queryClient.setQueryData<BrowserLogsSnapshotDTO>(daemonKeys.browserLogs(activeTab.id), {
      tab_id: activeTab.id,
      url: activeTab.url,
      console: [],
      network: [],
      total_redactions: 0,
    });
    dispatch({ type: 'select_network_seq', seq: null });
  }, [activeTab, queryClient]);

  const handledNavNonceRef = useRef<number | null>(null);
  const canInteract = nativeMode || Boolean(transport);

  useEffect(() => {
    if (!pendingNavigationRequest) return;
    if (handledNavNonceRef.current === pendingNavigationRequest.nonce) return;
    if (!nativeAvailQuery.isFetched) return;
    if (!nativeMode && cdpTabsQuery.isLoading) return;
    if (!canInteract) return;

    handledNavNonceRef.current = pendingNavigationRequest.nonce;
    if (pendingNavigationRequest.newTab || !activeTab) {
      handleOpenTab(pendingNavigationRequest.url);
    } else {
      handleNavigate(pendingNavigationRequest.url);
    }
    onNavigationRequestHandled?.();
  }, [
    activeTab,
    canInteract,
    cdpTabsQuery.isLoading,
    handleNavigate,
    handleOpenTab,
    nativeAvailQuery.isFetched,
    nativeMode,
    onNavigationRequestHandled,
    pendingNavigationRequest,
  ]);

  return {
    nativeMode,
    canInteract,
    state,
    dispatch,
    tabs,
    activeTab,
    logs,
    isLoadingTabs: nativeMode ? false : cdpTabsQuery.isLoading,
    isCreatingTab: createTabMutation.isPending,
    isNavigating: navigateMutation.isPending,
    isCapturingScreenshot: screenshotMutation.isPending,
    isClearingData: clearDataMutation.isPending,
    handleOpenTab,
    handleNavigate,
    handleCloseTab,
    handleBack: () => activeTab && navActionMutation.mutate({ tabId: activeTab.id, action: 'back' }),
    handleForward: () => activeTab && navActionMutation.mutate({ tabId: activeTab.id, action: 'forward' }),
    handleReload: () => activeTab && navActionMutation.mutate({ tabId: activeTab.id, action: 'reload' }),
    handleCaptureScreenshot: () => activeTab && screenshotMutation.mutate(activeTab),
    handleClearData: () => activeTab && clearDataMutation.mutate(activeTab.id),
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
  };
}
