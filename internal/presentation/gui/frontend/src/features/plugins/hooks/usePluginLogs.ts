import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import { createPluginsQueries } from '../api/queries';

/** Output does not send an event, so it is read again while somebody looks at it. */
export function usePluginLogs(transport: DaemonTransport | null, pluginId: string) {
  return useQuery({
    queryKey: [...daemonKeys.plugins(), pluginId, 'logs'],
    queryFn: () => createPluginsQueries(transport!).getPluginLogs(pluginId),
    enabled: Boolean(transport),
    refetchInterval: 2000,
  }).data;
}
