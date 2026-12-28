import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialDescriptorDTO,
  OAuthSessionViewDTO,
  PluginRuntimeSnapshotDTO,
  PluginsListResponseDTO,
} from '@/shared/api/types';

export interface StartOAuthOptions {
  resource_url?: string;
  client_id?: string;
  scope?: string;
  open_browser?: boolean;
}

export function createPluginsCommands(transport: DaemonTransport) {
  return {
    reloadPlugins: (workspaceRoot?: string) =>
      transport.request<PluginsListResponseDTO>(
        'POST',
        '/api/v1/plugins/reload',
        workspaceRoot ? { workspace_root: workspaceRoot } : {},
      ),
    setPluginEnabled: (pluginId: string, enabled: boolean) =>
      transport.request<PluginRuntimeSnapshotDTO>(
        'POST',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/${enabled ? 'enable' : 'disable'}`,
      ),
    trustPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/trust`),
    startPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/start`),
    stopPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/stop`),
    restartPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/restart`),
    healthCheckPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/health`),
    saveCredential: (provider: string, account: string, secret: string) =>
      transport.request<CredentialDescriptorDTO>(
        'PUT',
        `/api/v1/credentials/${encodeURIComponent(provider)}`,
        { account, secret },
      ),
    deleteCredential: (provider: string) =>
      transport.request<CredentialDescriptorDTO>('DELETE', `/api/v1/credentials/${encodeURIComponent(provider)}`),
    startOAuth: (provider: string, opts?: StartOAuthOptions) =>
      transport.request<OAuthSessionViewDTO>(
        'POST',
        `/api/v1/credentials/${encodeURIComponent(provider)}/oauth/start`,
        opts ?? {},
      ),
    cancelOAuth: (flowId: string) =>
      transport.request<OAuthSessionViewDTO>(
        'POST',
        `/api/v1/credentials/oauth/${encodeURIComponent(flowId)}/cancel`,
      ),
  };
}
