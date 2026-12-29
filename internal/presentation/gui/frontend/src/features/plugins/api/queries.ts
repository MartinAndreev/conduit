import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialsListResponseDTO,
  OAuthSessionViewDTO,
  PluginLogsDTO,
  PluginConnectionDTO,
  PluginRuntimeSnapshotDTO,
  PluginsListResponseDTO,
} from '@/shared/api/types';

export function createPluginsQueries(transport: DaemonTransport) {
  return {
    listPlugins: () => transport.request<PluginsListResponseDTO>('GET', '/api/v1/plugins'),
    getPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('GET', `/api/v1/plugins/${encodeURIComponent(pluginId)}`),
    getGrammar: (pluginId: string, languageId: string) =>
      transport.request<{ grammar: string }>(
        'GET',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/languages/${encodeURIComponent(languageId)}/grammar`,
      ),
    getPluginLogs: (pluginId: string) =>
      transport.request<PluginLogsDTO>('GET', `/api/v1/plugins/${encodeURIComponent(pluginId)}/logs`),
    listConnections: (pluginId: string) =>
      transport.request<{ connections: PluginConnectionDTO[] }>(
        'GET',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/connections`,
      ),
    listCredentials: () => transport.request<CredentialsListResponseDTO>('GET', '/api/v1/credentials'),
    getOAuthStatus: (flowId: string) =>
      transport.request<OAuthSessionViewDTO>('GET', `/api/v1/credentials/oauth/${encodeURIComponent(flowId)}`),
  };
}
