import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';

/** A plugin with panels and a viewer. The ids of the panels are the scenes of the frame in `.storybook/static`. */
export const panelsPlugin: PluginRuntimeSnapshotDTO = {
  id: 'acme.database',
  name: 'Database',
  version: '1.1.0',
  description: 'Browse and query PostgreSQL',
  source: 'user_dir',
  builtin: false,
  enabled: true,
  trusted: true,
  state: 'ready',
  approval: { kind: 'approved', reason: 'unchanged', content_hash: 'sha256:aaa', origin: { kind: 'manual' } },
  access: { level: 'sandboxed-ui' },
  restart_count: 0,
  max_restarts: 3,
  manifest: {
    schema_version: 2,
    id: 'acme.database',
    name: 'Database',
    version: '1.1.0',
    execution: 'sandboxed-ui',
    contributes: {
      panels: [
        { id: 'database', title: 'Tables', icon: 'database', location: 'center', kind: 'components', entry: 'panel.tsx' },
        { id: 'cube', title: '3D', icon: 'box', location: 'center', kind: 'html', entry: 'cube.html' },
        { id: 'actions', title: 'Actions', icon: 'zap', location: 'right', kind: 'components', entry: 'actions.tsx' },
      ],
      renderers: [
        { id: 'model', title: '3D view', kind: 'model3d', extensions: ['.stl', '.glb'], binary: true, entry: 'cube.html' },
      ],
    },
  },
};

interface FakePanelOptions {
  plugins?: PluginRuntimeSnapshotDTO[];
  /** The answer of `files.read`, in base64 as for a binary viewer. An error stands for a refusal of the daemon. */
  file?: string | Error;
  openError?: Error;
}

/** A daemon for the stories and the tests. Its panels are the scenes of the example frame in `.storybook/static`. */
export function createFakePanelTransport({ plugins = [], file = '', openError }: FakePanelOptions = {}) {
  const requests: Array<{ method: string; path: string; body?: unknown }> = [];
  let nextId = 1;
  const request = async (method: string, path: string, body?: unknown): Promise<unknown> => {
    requests.push({ method, path, body });
    if (path === '/api/v1/plugins') return { plugins: [...plugins] };
    if (path.endsWith('/panel-sessions')) {
      if (openError) throw openError;
      const { panel_id: panelId = 'cube' } = body as { panel_id?: string };
      const id = `s${nextId++}`;
      return {
        session_id: id,
        url: `/api/v1/plugin-panels/demo/frame.html?scene=${panelId}&session=${id}`,
        expires_at: '2030-01-01T00:00:00Z',
        kind: panelId === 'cube' ? 'html' : 'components',
        methods: [],
        permissions: [],
      };
    }
    if (path.endsWith('/check') || method === 'DELETE') return undefined;
    if (path.endsWith('/call')) {
      const { command } = body as { command: string };
      if (command !== 'files.read') return { result: null };
      if (file instanceof Error) throw file;
      return { result: { content: file, size: atob(file).length } };
    }
    throw new DaemonAPIError(404, 'not_found', `${method} ${path}`);
  };
  const transport = {
    baseURL: '',
    request,
    fetchBlob: async () => new Blob([atob(typeof file === 'string' ? file : '')]),
  } as unknown as DaemonTransport;
  return { transport, requests };
}
