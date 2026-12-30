import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialDescriptorDTO,
  OAuthSessionViewDTO,
  PluginAccessMode,
  PluginConnectionDTO,
  PluginConnectionInputDTO,
  PluginRuntimeSnapshotDTO,
  PluginsListResponseDTO,
  PluginStagedInstallDTO,
  PluginUpdateCheckDTO,
  PluginUpdateResultDTO,
} from '@/shared/api/types';

export interface StartOAuthOptions {
  resource_url?: string;
  client_id?: string;
  scope?: string;
  open_browser?: boolean;
}

const HUMAN = { 'X-Conduit-Actor': 'human' };

const connectionsPath = (pluginId: string, connectionId?: string) =>
  `/api/v1/plugins/${encodeURIComponent(pluginId)}/connections` +
  (connectionId ? `/${encodeURIComponent(connectionId)}` : '');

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
    /** `contentHash` is the one that came with the summary the user saw. */
    trustPlugin: (pluginId: string, contentHash: string) =>
      transport.request<PluginRuntimeSnapshotDTO>(
        'POST',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/trust`,
        { content_hash: contentHash },
        HUMAN,
      ),
    revokePlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/revoke`),
    startPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/start`),
    stopPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/stop`),
    restartPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/restart`),
    /** Lets a plugin start agents by itself, or stops it. */
    setAgentStarts: (pluginId: string, allowed: boolean) =>
      transport.request<PluginRuntimeSnapshotDTO>(
        'POST',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/agents`,
        { allowed },
        HUMAN,
      ),
    healthCheckPlugin: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/health`),
    /** Fetches a plugin to look at. Nothing is installed yet. */
    previewInstall: (address: string, version: string) =>
      transport.request<PluginStagedInstallDTO>('POST', '/api/v1/plugins/install/preview', { address, version }),
    /** Installs and allows the files that the user saw. */
    installPlugin: ({ install_id, preview }: PluginStagedInstallDTO) =>
      transport.request<PluginRuntimeSnapshotDTO>(
        'POST',
        '/api/v1/plugins/install',
        { install_id, content_hash: preview.content_hash, approve: true },
        HUMAN,
      ),
    cancelInstall: (installId: string) =>
      transport.request<void>('POST', '/api/v1/plugins/install/cancel', { install_id: installId }),
    checkPluginUpdates: () =>
      transport.request<{ updates: PluginUpdateCheckDTO[] | null }>('POST', '/api/v1/plugins/updates/check', {}),
    updatePlugin: (pluginId: string) =>
      transport.request<PluginUpdateResultDTO>('POST', `/api/v1/plugins/${encodeURIComponent(pluginId)}/update`, {}),
    approvePluginUpdate: (pluginId: string, contentHash: string) =>
      transport.request<PluginRuntimeSnapshotDTO>(
        'POST',
        `/api/v1/plugins/${encodeURIComponent(pluginId)}/update/approve`,
        { content_hash: contentHash },
        HUMAN,
      ),
    dropPluginUpdate: (pluginId: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('DELETE', `/api/v1/plugins/${encodeURIComponent(pluginId)}/update`),
    linkPluginFolder: (path: string) =>
      transport.request<PluginRuntimeSnapshotDTO>('POST', '/api/v1/plugins/development', { path }),
    removePlugin: (pluginId: string, deleteData: boolean) =>
      transport.request<void>('DELETE', `/api/v1/plugins/${encodeURIComponent(pluginId)}?delete_data=${deleteData}`, undefined, HUMAN),
    createConnection: (pluginId: string, input: PluginConnectionInputDTO) =>
      transport.request<PluginConnectionDTO>('POST', connectionsPath(pluginId), input, HUMAN),
    updateConnection: (pluginId: string, connectionId: string, input: PluginConnectionInputDTO) =>
      transport.request<PluginConnectionDTO>('PUT', connectionsPath(pluginId, connectionId), input, HUMAN),
    deleteConnection: (pluginId: string, connectionId: string) =>
      transport.request<void>('DELETE', connectionsPath(pluginId, connectionId), undefined, HUMAN),
    /** `write` is accepted only after the user saw the warning about what can be lost. */
    setConnectionAccess: (pluginId: string, connectionId: string, access: PluginAccessMode) =>
      transport.request<PluginConnectionDTO>(
        'PUT',
        `${connectionsPath(pluginId, connectionId)}/access`,
        { access, confirmed: access === 'write' },
        HUMAN,
      ),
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
