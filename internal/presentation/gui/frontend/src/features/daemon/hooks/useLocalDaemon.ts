import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { daemonKeys } from '@/shared/api/keys';
import type { LocalDaemonDTO } from '@/shared/api/types';
import {
  hasLocalDaemonBridge,
  onLocalDaemonChange,
  readLocalDaemon,
  restartLocalDaemon,
  startLocalDaemon,
} from '../api/bridge';
import { daemonScreen } from '../model/localDaemon';

// Changes come as events. This is for one from before the page listened.
const RECHECK_MS = 1000;

/**
 * What stands between the user and Conduit. Once open it stays open, because the workbench can have
 * unsaved text: a daemon that comes back later only loads everything again.
 */
export function useLocalDaemon() {
  const queryClient = useQueryClient();
  const [bridged] = useState(hasLocalDaemonBridge);
  const [anyway, setAnyway] = useState(false);
  const opened = useRef(false);
  const { data: status } = useQuery({
    queryKey: daemonKeys.localDaemon(),
    queryFn: readLocalDaemon,
    enabled: bridged,
    refetchInterval: (query) => (query.state.data?.state === 'ready' ? false : RECHECK_MS),
  });

  useEffect(() => {
    if (!bridged) return;
    return onLocalDaemonChange((next) => {
      // An answer that is still on its way is older than this.
      void queryClient.cancelQueries({ queryKey: daemonKeys.localDaemon() }, { silent: true });
      const before = queryClient.getQueryData<LocalDaemonDTO>(daemonKeys.localDaemon());
      queryClient.setQueryData(daemonKeys.localDaemon(), next);
      if (opened.current && next.state === 'ready' && before?.state !== 'ready') {
        // The new daemon has another address and another key. The rest loads after them.
        void queryClient.invalidateQueries({ queryKey: daemonKeys.bootstrap() });
      }
    });
  }, [bridged, queryClient]);

  const command = {
    meta: { suppressErrorToast: true },
    onSettled: () => void queryClient.invalidateQueries({ queryKey: daemonKeys.localDaemon() }),
  };
  const start = useMutation({ ...command, mutationFn: startLocalDaemon });
  const restart = useMutation({ ...command, mutationFn: restartLocalDaemon });

  const screen = !bridged || anyway || opened.current ? null : daemonScreen(status);
  if (!screen) opened.current = true;

  return { status, screen, start: start.mutate, restart: restart.mutate, openAnyway: () => setAnyway(true) };
}

/** The version of the window itself. Undefined in a browser, whose page comes from the daemon. */
export function useWindowVersion(): string | undefined {
  const [bridged] = useState(hasLocalDaemonBridge);
  return useQuery({ queryKey: daemonKeys.localDaemon(), queryFn: readLocalDaemon, enabled: bridged }).data?.app_version;
}
