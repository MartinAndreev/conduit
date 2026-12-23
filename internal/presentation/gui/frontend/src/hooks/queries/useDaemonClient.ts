import { useCallback, useEffect, useMemo, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { DaemonClient } from '@/lib/daemon';
import { DaemonEventStream } from '@/lib/ws';
import type { DaemonBootstrapConfig, WSConnectionState } from '@/lib/types';
import { daemonKeys } from './keys';

declare global {
  interface Window {
    go?: {
      main?: {
        App?: {
          DaemonBootstrap?: () => Promise<DaemonBootstrapConfig>;
          Start?: () => Promise<unknown>;
        };
      };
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
  const query = useQuery({
    queryKey: daemonKeys.bootstrap(),
    queryFn: resolveBootstrap,
    staleTime: Infinity,
  });

  const client = useMemo(
    () => (query.data ? new DaemonClient(query.data) : null),
    [query.data],
  );

  return {
    bootstrap: query.data ?? null,
    client,
    bootError: query.error instanceof Error ? query.error.message : null,
  };
}

export function useDaemonEventSync(
  client: DaemonClient | null,
  onStateChange: (state: WSConnectionState) => void,
  onCursorChange: (cursor: number) => void,
) {
  const queryClient = useQueryClient();
  const streamRef = useRef<DaemonEventStream | null>(null);

  const reconnect = useCallback(() => {
    if (!client) return;
    streamRef.current?.stop();
    const stream = new DaemonEventStream(
      {
        baseURL: client.baseURL,
        issueTicket: () => client.commands.issueWSTicket(),
      },
      {
        onStateChange,
        onResyncRequired: () => {
          void queryClient.invalidateQueries({ queryKey: daemonKeys.all });
        },
        onEvent: (env) => {
          if (env.cursor > 0) onCursorChange(env.cursor);
          if (env.kind.startsWith('chat.')) {
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'bot-home'] });
          } else if (env.kind.startsWith('approval.') || env.kind.startsWith('notification.')) {
            void queryClient.invalidateQueries({ queryKey: daemonKeys.approvals() });
            void queryClient.invalidateQueries({ queryKey: daemonKeys.notifications() });
          } else if (env.kind.startsWith('workbench.')) {
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
          } else if (
            env.kind.startsWith('projects.') ||
            env.kind.startsWith('thread.') ||
            env.kind.startsWith('worktree.') ||
            env.kind.startsWith('bots.')
          ) {
            void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });
            void queryClient.invalidateQueries({ queryKey: daemonKeys.bots() });
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'threads'] });
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'worktrees'] });
            void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'prs'] });
          }
        },
      },
    );
    streamRef.current = stream;
    stream.start();
  }, [client, onCursorChange, onStateChange, queryClient]);

  useEffect(() => {
    reconnect();
    return () => {
      streamRef.current?.stop();
    };
  }, [reconnect]);

  return { reconnect };
}
