import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { createPluginsQueries } from '../api/queries';

const NO_PLUGINS: PluginRuntimeSnapshotDTO[] = [];

/** All plugins. Events of the daemon refresh the list, so a change in a plugin shows without a restart. */
export function usePluginList(transport: DaemonTransport | null | undefined): PluginRuntimeSnapshotDTO[] {
  const query = useQuery({
    queryKey: daemonKeys.plugins(),
    queryFn: () => createPluginsQueries(transport!).listPlugins(),
    enabled: Boolean(transport),
    staleTime: 10_000,
  });
  return query.data?.plugins ?? NO_PLUGINS;
}
