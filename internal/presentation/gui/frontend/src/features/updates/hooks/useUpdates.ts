import { useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { UpdateStatusDTO } from '@/shared/api/types';
import { createUpdatesCommands } from '../api/commands';
import { createUpdatesQueries } from '../api/queries';

const RECONNECT_EVERY_MS = 3000;
const LIVE_COUNTS_EVERY_MS = 4000;

/**
 * The state of updates. Without a transport, like on a phone, nothing is asked.
 * `watchAgents` keeps the number of running agents fresh, because no event brings it.
 */
export function useUpdates(transport: DaemonTransport | null | undefined, watchAgents = false) {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: daemonKeys.updates(),
    queryFn: () => createUpdatesQueries(transport!).status(),
    enabled: Boolean(transport),
    refetchInterval: watchAgents ? LIVE_COUNTS_EVERY_MS : false,
  });
  const status = transport ? query.data : undefined;
  const restarting = status?.progress.phase === 'restarting';

  // A page in a browser stays open during the restart, and so does a window with unsaved files. They need the
  // access of the next daemon.
  useEffect(() => {
    if (!restarting) return;
    const timer = window.setInterval(() => {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.bootstrap() });
      void queryClient.invalidateQueries({ queryKey: daemonKeys.updates() });
    }, RECONNECT_EVERY_MS);
    return () => window.clearInterval(timer);
  }, [restarting, queryClient]);

  const options = {
    meta: { suppressErrorToast: true },
    onSuccess: (next: UpdateStatusDTO) => queryClient.setQueryData(daemonKeys.updates(), next),
    onError: () => void queryClient.invalidateQueries({ queryKey: daemonKeys.updates() }),
  };
  const commands = () => {
    if (!transport) throw new Error('Daemon unavailable');
    return createUpdatesCommands(transport);
  };
  const check = useMutation({ ...options, mutationFn: () => commands().check() });
  const setAutomatic = useMutation({
    ...options,
    mutationFn: (automatic: boolean) => commands().setAutomatic(automatic),
  });
  const seeNews = useMutation({ ...options, mutationFn: (version: string) => commands().seeNews(version) });
  const install = useMutation({ ...options, mutationFn: (version: string) => commands().install(version) });

  const restart = useMutation({ ...options, mutationFn: (version: string) => commands().restart(version) });

  return { status, loadFailed: query.isError, check, setAutomatic, seeNews, install, restart };
}

export type Updates = ReturnType<typeof useUpdates>;
