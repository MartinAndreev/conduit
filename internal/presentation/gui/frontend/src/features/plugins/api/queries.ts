import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialsListResponseDTO,
  PluginRuntimeSnapshotDTO,
  PluginsListResponseDTO,
} from '@/shared/api/types';

export function createPluginsQueries(transport: DaemonTransport) {
  return {
    listPlugins: () => transport.request<PluginsListResponseDTO>('GET', '/api/v1/plugins'),
    getPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('GET', `/api/v1/plugins/${encodeURIComponent(pluginId)}`),
    listCredentials: () => transport.request<CredentialsListResponseDTO>('GET', '/api/v1/credentials'),
  };
}
