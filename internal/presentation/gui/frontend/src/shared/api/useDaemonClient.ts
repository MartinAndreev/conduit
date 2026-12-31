import { useCallback, useEffect, useMemo, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { DaemonTransport } from '@/shared/api/http';
import { DaemonEventStream } from '@/shared/api/ws';
import type {
  DaemonBootstrapConfig,
  DaemonEnvelope,
  LocalDaemonDTO,
  UpdateProgressDTO,
  UpdateStatusDTO,
  WSConnectionState,
} from '@/shared/api/types';
import { isPluginMessage } from '@/shared/lib/pluginMessages';
import { daemonKeys } from './keys';

declare global {
  interface Window {
    go?: {
      main?: {
        App?: {
          DaemonBootstrap?: () => Promise<DaemonBootstrapConfig>;
          LocalDaemon?: () => Promise<LocalDaemonDTO>;
          StartLocalDaemon?: () => Promise<void>;
          RestartLocalDaemon?: () => Promise<void>;
          WSState?: () => Promise<string>;
          ReconnectWS?: () => Promise<void>;
          Start?: () => Promise<unknown>;
          AttachTerminal?: (terminalID: string) => Promise<void>;
          DetachTerminal?: (terminalID: string) => Promise<void>;
          WriteTerminal?: (terminalID: string, data: string) => Promise<void>;
          ResizeTerminal?: (terminalID: string, cols: number, rows: number) => Promise<void>;
          AttachBrowserTab?: (tabID: string) => Promise<void>;
          DetachBrowserTab?: (tabID: string) => Promise<void>;
          SendBrowserInput?: (tabID: string, event: Record<string, unknown>) => Promise<void>;
          ResizeBrowserTab?: (tabID: string, width: number, height: number) => Promise<void>;
          NativeBrowserAvailable?: () => Promise<boolean>;
          NativeBrowserOpenTab?: (tabID: string, url: string) => Promise<void>;
          NativeBrowserSetBounds?: (
            tabID: string,
            x: number,
            y: number,
            width: number,
            height: number,
            visible: boolean,
          ) => Promise<void>;
          NativeBrowserHideAll?: () => Promise<void>;
          NativeBrowserNavigate?: (tabID: string, url: string) => Promise<void>;
          NativeBrowserBack?: (tabID: string) => Promise<void>;
          NativeBrowserForward?: (tabID: string) => Promise<void>;
          NativeBrowserReload?: (tabID: string) => Promise<void>;
          NativeBrowserCloseTab?: (tabID: string) => Promise<void>;
          NativeBrowserClearData?: (tabID: string) => Promise<void>;
          NativeBrowserSetAnnotateMode?: (tabID: string, enabled: boolean) => Promise<void>;
          NativeBrowserScreenshot?: (tabID: string) => Promise<string>;
          OpenExternalURL?: (url: string) => Promise<void>;
          OpenLocalPath?: (path: string) => Promise<void>;
          RevealInFileManager?: (path: string) => Promise<void>;
          PickImageDataURL?: () => Promise<string>;
          PickDirectory?: () => Promise<string>;
          AllowDesktopNotifications?: () => Promise<void>;
          SendDesktopNotification?: (
            title: string,
            subtitle: string,
            body: string,
            playSound: boolean,
          ) => Promise<void>;
          ToggleMaximise?: () => Promise<void>;
          SetUnsavedFiles?: (unsaved: boolean) => Promise<void>;
          SetLanguage?: (language: string) => Promise<void>;
        };
      };
    };
    runtime?: {
      EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
      BrowserOpenURL?: (url: string) => void;
      ClipboardSetText?: (text: string) => Promise<boolean>;
    };
  }
}

async function resolveBootstrap(): Promise<DaemonBootstrapConfig> {
  if (window.go?.main?.App?.DaemonBootstrap) {
    return window.go.main.App.DaemonBootstrap();
  }
  const resp = await fetch('/api/v1/bootstrap');
  if (resp.ok) {
    return (await resp.json()) as DaemonBootstrapConfig;
  }
  return {
    http_url: '',
    auth_token: '',
    locale: 'en',
    mode: 'proxy',
  };
}

export function useDaemonBootstrap() {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: daemonKeys.bootstrap(),
    queryFn: resolveBootstrap,
    staleTime: Infinity,
  });

  const transport = useMemo(() => {
    if (!query.data) return null;
    if (query.data.mode === 'remote' && !query.data.remote_authenticated) {
      return null;
    }
    return new DaemonTransport(query.data);
  }, [query.data]);

  // A daemon that started again has another key, and what the old one said is not true any more.
  const key = query.data?.auth_token;
  const lastKey = useRef(key);
  useEffect(() => {
    const changed = Boolean(lastKey.current && key && lastKey.current !== key);
    lastKey.current = key;
    if (!changed) return;
    // Later, because the queries get the new transport only after this render.
    const timer = window.setTimeout(() => {
      void queryClient.invalidateQueries({
        queryKey: daemonKeys.all,
        predicate: ({ queryKey }) => queryKey[1] !== daemonKeys.bootstrap()[1],
      });
    }, 0);
    return () => window.clearTimeout(timer);
  }, [key, queryClient]);

  return {
    bootstrap: query.data ?? null,
    transport,
    bootError: query.error instanceof Error ? query.error.message : null,
    refetchBootstrap: query.refetch,
  };
}

export function useDaemonEventSync(
  transport: DaemonTransport | null,
  onStateChange: (state: WSConnectionState) => void,
  onCursorChange: (cursor: number) => void,
  onLiveEvent?: (env: DaemonEnvelope) => void,
) {
  const queryClient = useQueryClient();
  const streamRef = useRef<DaemonEventStream | null>(null);
  const onLiveEventRef = useRef(onLiveEvent);
  onLiveEventRef.current = onLiveEvent;

  const handleEnvelope = useCallback(
    (env: DaemonEnvelope) => {
      if (env.cursor > 0) onCursorChange(env.cursor);
      onLiveEventRef.current?.(env);
      if (env.kind === 'stream.resync_required') {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.all });
        return;
      }
      if (env.kind === 'chat.bot_turn_activity' || env.kind === 'chat.bot_turn_started' || isPluginMessage(env.kind)) {
        return;
      }
      if (env.kind === 'chat.defaults.updated') {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.chatDefaults() });
      } else if (env.kind.startsWith('chat.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'chat-messages'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'conversation-model'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'conversation-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'bot-home'] });
      } else if (env.kind.startsWith('approval.') || env.kind.startsWith('notification.')) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.approvals() });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.notifications() });
      } else if (env.kind.startsWith('terminal.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'terminals'] });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.health() });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
      } else if (env.kind.startsWith('browser.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'browser-tabs'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'browser-logs'] });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
      } else if (env.kind.startsWith('plugin.')) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.lspProfiles() });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
      } else if (env.kind.startsWith('kanban.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      } else if (env.kind.startsWith('pm.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'pm'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      } else if (env.kind.startsWith('schedule.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'schedules'] });
      } else if (env.kind.startsWith('automation.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'automations'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'schedules'] });
      } else if (env.kind.startsWith('remote.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'remote'] });
      } else if (env.kind.startsWith('voice.')) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.voiceStatus() });
      } else if (env.kind.startsWith('pr.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'pr-monitor'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'prs'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      } else if (env.kind.startsWith('workbench.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-content'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'note-links'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-records'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-proposals'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-suggestions'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      } else if (env.kind.startsWith('storage.')) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.storageRetention() });
      } else if (env.kind.startsWith('memory.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-records'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-proposals'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-suggestions'] });
      } else if (env.kind.startsWith('watcher.')) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'watchers'] });
      } else if (env.kind.startsWith('project.settings.')) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      } else if (env.kind === 'updates.updated') {
        const progress = env.payload as unknown as UpdateProgressDTO | null;
        if (progress?.phase === 'downloading') {
          // Several come every second, and each one has all that changed.
          queryClient.setQueryData<UpdateStatusDTO>(daemonKeys.updates(), (old) => old && { ...old, progress });
        } else {
          void queryClient.invalidateQueries({ queryKey: daemonKeys.updates() });
        }
      } else if (env.kind === 'system.awake_updated') {
        if (env.payload) {
          queryClient.setQueryData(daemonKeys.systemAwake(), env.payload);
        } else {
          void queryClient.invalidateQueries({ queryKey: daemonKeys.systemAwake() });
        }
      } else if (
        env.kind === 'worktree.cleanup_progress' ||
        env.kind === 'worktree.cleanup_completed'
      ) {
        const job = env.payload as { id?: string } | null;
        if (job?.id) {
          queryClient.setQueryData(daemonKeys.cleanupJob(job.id), job);
        }
        if (env.kind === 'worktree.cleanup_completed') {
          void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
          void queryClient.invalidateQueries({ queryKey: daemonKeys.cleanupCandidates() });
          void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'worktrees'] });
          void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });
        }
      } else if (
        env.kind.startsWith('projects.') ||
        env.kind.startsWith('thread.') ||
        env.kind.startsWith('worktree.') ||
        env.kind.startsWith('bots.')
      ) {
        void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });
        void queryClient.invalidateQueries({ queryKey: daemonKeys.bots() });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'threads'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'worktrees'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'prs'] });
      }
    },
    [onCursorChange, queryClient],
  );

  const hasWailsBridge =
    typeof window !== 'undefined' &&
    Boolean(window.runtime?.EventsOn) &&
    Boolean(window.go?.main?.App?.WSState);

  const reconnect = useCallback(() => {
    if (hasWailsBridge && window.go?.main?.App?.ReconnectWS) {
      void window.go.main.App.ReconnectWS();
      return;
    }
    if (!transport) return;
    streamRef.current?.stop();
    const stream = new DaemonEventStream(
      {
        baseURL: transport.wsBaseURL || transport.baseURL,
        issueTicket: () => transport.issueWSTicket(),
      },
      {
        onStateChange,
        onResyncRequired: () => {
          void queryClient.invalidateQueries({ queryKey: daemonKeys.all });
        },
        onEvent: handleEnvelope,
      },
    );
    streamRef.current = stream;
    stream.start();
  }, [transport, handleEnvelope, hasWailsBridge, onStateChange, queryClient]);

  useEffect(() => {
    if (hasWailsBridge && window.runtime?.EventsOn) {
      // Subscribe to native Go Wails WS bridge events (bypasses WKWebView WS quirks).
      const unsubState = window.runtime.EventsOn('daemon:ws_state', (raw: unknown) => {
        if (raw === 'connected' || raw === 'connecting' || raw === 'reconnecting' || raw === 'disconnected') {
          onStateChange(raw);
        }
      });
      const unsubEvent = window.runtime.EventsOn('daemon:event', (raw: unknown) => {
        if (raw && typeof raw === 'object' && 'kind' in raw) {
          handleEnvelope(raw as DaemonEnvelope);
        }
      });
      // Read current state immediately so we never miss an early "connected" event.
      void window.go?.main?.App?.WSState?.().then((st) => {
        if (st === 'connected' || st === 'connecting' || st === 'reconnecting' || st === 'disconnected') {
          onStateChange(st);
        }
      });
      return () => {
        unsubState?.();
        unsubEvent?.();
      };
    }

    reconnect();
    return () => {
      streamRef.current?.stop();
    };
  }, [handleEnvelope, hasWailsBridge, onStateChange, reconnect]);

  return { reconnect };
}
