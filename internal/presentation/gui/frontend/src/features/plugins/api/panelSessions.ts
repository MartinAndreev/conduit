import type { DaemonTransport } from '@/shared/api/http';
import type { PluginMethodDTO, PluginPermission } from '@/shared/api/types';

export interface PanelSessionRequest {
  panel_id?: string;
  renderer_id?: string;
  project_id?: string;
  worktree_id?: string;
  /** Only with `renderer_id`: the project file that the human opened. The session may read it without a permission. */
  path?: string;
}

export interface PanelSessionDTO {
  session_id: string;
  url: string;
  expires_at: string;
  kind: 'components' | 'html';
  methods: PluginMethodDTO[];
  permissions: PluginPermission[];
}

export interface PanelFileDTO {
  content: string;
  size: number;
}

export interface PanelSessionApi {
  call: <T = unknown>(command: string, params: Record<string, unknown>) => Promise<T>;
  /** Fails when the session does not have the permission for the command. */
  check: (command: string) => Promise<void>;
  end: () => Promise<void>;
}

const FRAME_PATH = '/api/v1/plugin-panels/';

export async function openPanelSession(
  transport: DaemonTransport,
  pluginId: string,
  request: PanelSessionRequest,
): Promise<{ session: PanelSessionDTO; frameURL: string; api: PanelSessionApi }> {
  const sessions = `/api/v1/plugins/${encodeURIComponent(pluginId)}/panel-sessions`;
  const session = await transport.request<PanelSessionDTO>('POST', sessions, request);
  const own = `${sessions}/${encodeURIComponent(session.session_id)}`;
  // A frame with another address would not have the rules that the daemon sets for the pages of plugins.
  if (!session.url.startsWith(FRAME_PATH)) throw new Error('The daemon gave a wrong address for the panel.');
  return {
    session,
    frameURL: `${transport.baseURL}${session.url}`,
    api: {
      call: async <T>(command: string, params: Record<string, unknown>) => {
        const answer = await transport.request<{ result: T }>('POST', `${own}/call`, { command, params });
        return answer.result;
      },
      check: (command) => transport.request<void>('POST', `${own}/check`, { command }),
      end: () => transport.request<void>('DELETE', own),
    },
  };
}
