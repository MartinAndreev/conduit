import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { EditorView } from '@codemirror/view';
import { CodeMirrorEditor, FileDiffViewer, setPluginLanguages, setPluginServers } from '@/features/editor';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { databasePlugin } from '../model/samples';
import { editorLanguages, editorServersState } from '../model/editorSupport';
import { usePluginEditorSupport } from './usePluginEditorSupport';

const mini: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  id: 'acme.mini',
  enabled: true,
  trusted: true,
  approval: { ...databasePlugin.approval, kind: 'approved', reason: 'unchanged', content_hash: 'sha256:1' },
  manifest: {
    ...databasePlugin.manifest,
    contributes: {
      languages: [
        {
          id: 'mini',
          name: 'Mini',
          extensions: ['.mini'],
          grammar: 'mini.json',
          scope_name: 'source.mini',
          comments: { line: '#' },
        },
      ],
      language_servers: [{ language_id: 'mini', command: 'mini-server' }],
    },
  },
};
const changed = { ...mini, approval: { ...mini.approval, content_hash: 'sha256:2' } };

afterEach(() =>
  act(() => {
    setPluginLanguages([]);
    setPluginServers('');
  }),
);

describe('what the editor gets from plugins', () => {
  it('is only from plugins that are enabled and allowed', () => {
    const load = async () => '';
    const off = [{ ...mini, enabled: false }, { ...mini, trusted: false }];
    expect(editorLanguages(off, load)).toEqual([]);
    expect(editorServersState(off)).toBe('');
    expect(editorLanguages([mini], load)).toMatchObject([{ name: 'Mini', extensions: ['.mini'], filenames: [] }]);
  });

  it('gets another key when the files change', () => {
    const key = (plugin: PluginRuntimeSnapshotDTO) => editorLanguages([plugin], async () => '')[0].key;
    expect(key({ ...mini, name: 'Renamed' })).toBe(key(mini));
    expect(key(changed)).not.toBe(key(mini));
    expect(editorServersState([changed])).not.toBe(editorServersState([mini]));
  });
});

function setup(children: React.ReactNode, grammar: () => Promise<{ grammar: string }>) {
  let plugins = [mini];
  const request = vi.fn(async (_method: string, path: string): Promise<unknown> => {
    if (path === '/api/v1/plugins') return { plugins };
    if (path.endsWith('/grammar')) return grammar();
    if (path.endsWith('/lsp/sync')) {
      return plugins[0].enabled
        ? { status: 'not_installed', available: false, profile_id: 'acme.mini/mini', server_name: 'Mini (mini-server)', install_hint: 'brew install mini', diagnostics: [] }
        : { status: 'no_profile', available: false, diagnostics: [] };
    }
    return {};
  });
  const transport = { request } as unknown as DaemonTransport;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  function App() {
    usePluginEditorSupport(transport);
    return children;
  }
  render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <App />
      </TooltipProvider>
    </QueryClientProvider>,
  );
  const change = async (next: PluginRuntimeSnapshotDTO[]) => {
    plugins = next;
    // This is what the app does for a `plugin.updated` event.
    await act(() => client.invalidateQueries({ queryKey: daemonKeys.plugins() }));
  };
  return { request, transport, change };
}

const editor = (
  <CodeMirrorEditor filePath="a.mini" language="text" value="let a" wordWrap diagnostics={[]} onChange={() => {}} onSave={() => {}} />
);

describe('an open editor', () => {
  it('follows a plugin that is updated and disabled', async () => {
    const { request, change } = setup(editor, async () => ({ grammar: '{"scopeName":"source.mini","patterns":[]}' }));
    const grammarReads = () => request.mock.calls.filter(([, path]) => path.endsWith('/grammar')).map(([, path]) => path);
    const view = EditorView.findFromDOM(screen.getByLabelText('CodeMirror editor'))!;
    const comments = () => view.state.languageDataAt('commentTokens', 0);
    await waitFor(() => expect(comments()).toEqual([{ line: '#', block: undefined }]));
    expect(grammarReads()).toEqual(['/api/v1/plugins/acme.mini/languages/mini/grammar']);

    await change([{ ...changed }]);
    await waitFor(() => expect(grammarReads()).toHaveLength(2));

    await change([{ ...changed, enabled: false }]);
    await waitFor(() => expect(comments()).toEqual([]));
  });

  it('says that a grammar is too large', async () => {
    setup(editor, async () => {
      throw new DaemonAPIError(413, 'grammar_too_large', 'too large');
    });
    expect(await screen.findByText(/larger than 2 MB/)).toBeInTheDocument();
  });

  it('says how to install the server of a plugin until the plugin is disabled', async () => {
    const file = {
      name: 'a.mini', path: 'a.mini', language: 'text', preview: 'text' as const, content: 'let a',
      size_bytes: 5, line_count: 1, mod_time: '2026-12-25T19:00:00Z',
    };
    const request = vi.fn();
    const transport = { request } as unknown as DaemonTransport;
    const app = setup(
      <FileDiffViewer mode="file" file={file} diff={null} projectId="p" transport={transport} activeFilePath="a.mini" />,
      async () => ({ grammar: '{"scopeName":"source.mini","patterns":[]}' }),
    );
    request.mockImplementation(app.request);
    expect(await screen.findByText('brew install mini')).toBeInTheDocument();
    await app.change([{ ...mini, enabled: false }]);
    await waitFor(() => expect(screen.queryByText('brew install mini')).toBeNull());
  });
});
