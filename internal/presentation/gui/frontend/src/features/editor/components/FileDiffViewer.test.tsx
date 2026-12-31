import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DaemonAPIError } from '@/shared/api/http';
import { setPluginLanguages } from '../plugins/registry';
import { getUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { FileDiffViewer } from './FileDiffViewer';
import { TooltipProvider } from '@/shared/ui/tooltip';

vi.mock('./CodeMirrorEditor', () => ({
  CodeMirrorEditor: ({
    value,
    onChange,
  }: {
    value: string;
    onChange: (next: string) => void;
  }) => (
    <textarea
      aria-label="Mock Code Editor"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  ),
}));

function renderViewer(props: Partial<React.ComponentProps<typeof FileDiffViewer>> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onCloseFileTab = vi.fn();
  const onSelectFile = vi.fn();
  const res = render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <FileDiffViewer
          mode="file"
          file={{
            name: 'app.php',
            path: 'app.php',
            language: 'php',
            preview: 'text',
            content: '<?php echo 1;',
            size_bytes: 13,
            line_count: 1,
            mod_time: '2026-12-25T19:00:00Z',
          }}
          diff={null}
          openFileTabs={['app.php']}
          activeFilePath="app.php"
          onSelectFile={onSelectFile}
          onCloseFileTab={onCloseFileTab}
          {...props}
        />
      </TooltipProvider>
    </QueryClientProvider>,
  );
  return { ...res, onCloseFileTab, onSelectFile };
}

describe('FileDiffViewer language label', () => {
  it('names the language of a plugin, and of the daemon when no plugin has the file', () => {
    act(() =>
      setPluginLanguages([
        { key: 'mini', name: 'Mini', extensions: ['.mini'], filenames: [], loadGrammar: async () => '{}' },
      ]),
    );
    const file = {
      name: 'a.mini',
      path: 'a.mini',
      language: 'text',
      preview: 'text' as const,
      content: '',
      size_bytes: 0,
      line_count: 3,
      mod_time: '',
    };
    renderViewer({ file, openFileTabs: ['a.mini'], activeFilePath: 'a.mini' });
    expect(screen.getByText('Mini · 3L')).toBeTruthy();
    act(() => setPluginLanguages([]));
    expect(screen.getByText('text · 3L')).toBeTruthy();
  });
});

describe('FileDiffViewer unsaved close confirmation', () => {
  it('shows in-app Save & Close / Discard / Cancel dialog when closing a dirty tab', async () => {
    const { onCloseFileTab } = renderViewer();

    fireEvent.change(screen.getByLabelText('Mock Code Editor'), {
      target: { value: '<?php echo 2;' },
    });

    fireEvent.click(screen.getByRole('button', { name: /Close app\.php/i }));

    expect(screen.getByRole('dialog', { name: /Save changes before closing/i })).toBeTruthy();
    expect(onCloseFileTab).not.toHaveBeenCalled();

    // Cancel keeps tab open
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog', { name: /Save changes before closing/i })).toBeNull();
    expect(onCloseFileTab).not.toHaveBeenCalled();

    // Re-open and click Discard
    fireEvent.click(screen.getByRole('button', { name: /Close app\.php/i }));
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }));

    await waitFor(() => {
      expect(onCloseFileTab).toHaveBeenCalledWith('app.php');
    });
  });

  it('clears header filename and dirty indicator when discarding the last open file', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const onCloseFileTab = vi.fn();
    const diffFixture = {
      path: 'old-diff.md',
      language: 'markdown',
      status: 'M',
      additions: 1,
      deletions: 0,
      truncated: false,
      unified: '',
      hunks: [],
    };
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <FileDiffViewer
            mode="file"
            file={{
              name: 'app.php',
              path: 'app.php',
              language: 'php',
              preview: 'text',
              content: '<?php echo 1;',
              size_bytes: 13,
              line_count: 1,
              mod_time: '2026-12-25T19:00:00Z',
            }}
            diff={diffFixture}
            openFileTabs={['app.php']}
            activeFilePath="app.php"
            onSelectFile={vi.fn()}
            onCloseFileTab={onCloseFileTab}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );

    fireEvent.change(screen.getByLabelText('Mock Code Editor'), {
      target: { value: '<?php echo 99;' },
    });
    expect(screen.getByTitle('Unsaved changes')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /Close app\.php/i }));
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }));

    rerender(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <FileDiffViewer
            mode="file"
            file={null}
            diff={diffFixture}
            openFileTabs={[]}
            activeFilePath={undefined}
            onSelectFile={vi.fn()}
            onCloseFileTab={onCloseFileTab}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );

    expect(screen.queryByTitle('Unsaved changes')).toBeNull();
    expect(screen.queryByText('old-diff.md')).toBeNull();
    expect(screen.getByText('Select a file or change from Inspector')).toBeTruthy();
  });

  it('saves buffer and closes when clicking Save & Close', async () => {
    const request = vi.fn().mockResolvedValue({ path: 'app.php', content: '<?php echo 3;' });
    const { onCloseFileTab } = renderViewer({
      projectId: 'proj-1',
      transport: { request } as unknown as React.ComponentProps<typeof FileDiffViewer>['transport'],
    });

    fireEvent.change(screen.getByLabelText('Mock Code Editor'), {
      target: { value: '<?php echo 3;' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Close app\.php/i }));
    fireEvent.click(screen.getByRole('button', { name: /Save & Close/i }));

    await waitFor(() => {
      expect(request).toHaveBeenCalledWith(
        'PUT',
        '/api/v1/projects/proj-1/file',
        expect.objectContaining({ path: 'app.php', content: '<?php echo 3;' }),
      );
      expect(onCloseFileTab).toHaveBeenCalledWith('app.php');
    });
  });
});

describe('FileDiffViewer drafts and updates', () => {
  it('tells the window about unsaved files until they are gone', async () => {
    const tellWindow = vi.fn(async () => {});
    window.go = { main: { App: { SetUnsavedFiles: tellWindow } } };
    try {
      const { unmount } = renderViewer();
      expect(getUnsavedFiles()).toEqual([]);
      fireEvent.change(screen.getByLabelText('Mock Code Editor'), { target: { value: '<?php echo 2;' } });
      await waitFor(() => expect(getUnsavedFiles()).toEqual(['app.php']));
      expect(tellWindow).toHaveBeenLastCalledWith(true);
      fireEvent.change(screen.getByLabelText('Mock Code Editor'), { target: { value: '<?php echo 1;' } });
      await waitFor(() => expect(tellWindow).toHaveBeenLastCalledWith(false));
      fireEvent.change(screen.getByLabelText('Mock Code Editor'), { target: { value: '<?php echo 3;' } });
      await waitFor(() => expect(tellWindow).toHaveBeenLastCalledWith(true));
      unmount();
      expect(tellWindow).toHaveBeenLastCalledWith(false);
      expect(getUnsavedFiles()).toEqual([]);
    } finally {
      delete window.go;
    }
  });
});

describe('FileDiffViewer missing language server', () => {
  it('shows the notice with the install command from the daemon', async () => {
    window.localStorage.clear();
    const request = vi.fn().mockResolvedValue({
      profile_id: 'intelephense',
      server_name: 'PHP (Intelephense)',
      status: 'not_installed',
      install_hint: 'npm install -g intelephense',
      available: false,
      diagnostics: [],
    });
    renderViewer({
      projectId: 'proj-1',
      transport: { request } as unknown as React.ComponentProps<typeof FileDiffViewer>['transport'],
    });
    expect(await screen.findByText('npm install -g intelephense')).toBeInTheDocument();
  });
});

describe('FileDiffViewer with viewers of plugins', () => {
  const viewersFor = () => [{ id: 'v', title: '3D view', render: ({ fallback }: { fallback?: React.ReactNode }) => <div>drawn {fallback}</div> }];

  it('opens the file in the viewer and can show it as text', () => {
    renderViewer({ viewersFor });
    expect(screen.getByText('drawn')).toBeInTheDocument();
    expect(screen.queryByLabelText('Mock Code Editor')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Text' }));
    expect(screen.getByLabelText('Mock Code Editor')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '3D view' }));
    fireEvent.click(screen.getByRole('button', { name: 'Show as text' }));
    expect(screen.getByLabelText('Mock Code Editor')).toBeInTheDocument();
  });

  it('goes to the text for a line', () => {
    renderViewer({ viewersFor, jumpRequest: { path: 'app.php', line: 1, nonce: 1 } });
    expect(screen.getByLabelText('Mock Code Editor')).toBeInTheDocument();
  });

  it('shows a binary file too, without a text view', () => {
    const file = { name: 'a.stl', path: 'a.stl', language: '', preview: 'binary' as const, size_bytes: 1, line_count: 0, mod_time: '' };
    renderViewer({ viewersFor, file });
    expect(screen.getByText('drawn')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Text' })).toBeNull();
  });
});

describe('FileDiffViewer VS Code-lite upgrades', () => {
  it('renders status bar with Ln/Col, indent cycling, and font controls', () => {
    renderViewer();
    expect(screen.getByRole('status', { name: 'Editor status bar' })).toBeInTheDocument();
    expect(screen.getByText(/Ln 1, Col 1/)).toBeInTheDocument();
    const indentBtn = screen.getByRole('button', { name: /Spaces: 4/i });
    fireEvent.click(indentBtn);
    expect(screen.getByRole('button', { name: /Tabs: 4/i })).toBeInTheDocument();
  });

  it('surfaces disk conflict banner on 409 file_conflict and supports Reload from Disk', async () => {
    const request = vi.fn().mockImplementation((method: string, path: string) => {
      if (method === 'PUT' && path.endsWith('/file')) {
        return Promise.reject(
          new DaemonAPIError(409, 'file_conflict', 'app.php changed on disk', {
            code: 'file_conflict',
            error: 'app.php changed on disk',
            current: {
              name: 'app.php',
              path: 'app.php',
              language: 'php',
              preview: 'text',
              content: '<?php echo "from disk";',
              content_hash: 'sha256:disknew',
              size_bytes: 23,
              line_count: 1,
              mod_time: '2026-12-25T19:01:00Z',
            },
          }),
        );
      }
      return Promise.resolve({ status: 'no_profile', available: false, diagnostics: [] });
    });

    renderViewer({
      projectId: 'proj-1',
      file: {
        name: 'app.php',
        path: 'app.php',
        language: 'php',
        preview: 'text',
        content: '<?php echo 1;',
        content_hash: 'sha256:orig',
        size_bytes: 13,
        line_count: 1,
        mod_time: '2026-12-25T19:00:00Z',
      },
      transport: { request } as unknown as React.ComponentProps<typeof FileDiffViewer>['transport'],
    });

    fireEvent.change(screen.getByLabelText('Mock Code Editor'), { target: { value: '<?php echo "local";' } });
    fireEvent.click(screen.getByRole('button', { name: /^Save$/i }));

    expect(await screen.findByRole('alert')).toHaveTextContent('app.php changed on disk');
    fireEvent.click(screen.getByRole('button', { name: /Reload from Disk/i }));

    await waitFor(() => {
      expect(screen.getByLabelText('Mock Code Editor')).toHaveValue('<?php echo "from disk";');
    });
  });

  it('jumps to Source mode when clicking a new line number in inline diff', () => {
    const onChangeMode = vi.fn();
    const onSelectFile = vi.fn();
    renderViewer({
      mode: 'diff',
      onChangeMode,
      onSelectFile,
      diff: {
        path: 'app.php',
        status: 'M',
        language: 'php',
        additions: 1,
        deletions: 0,
        unified: '',
        hunks: [
          {
            header: '@@ -1,1 +1,2 @@',
            old_start: 1,
            old_count: 1,
            new_start: 1,
            new_count: 2,
            lines: [
              { kind: 'context', old_line: 1, new_line: 1, content: '<?php' },
              { kind: 'add', new_line: 2, content: 'echo 42;' },
            ],
          },
        ],
      },
    });

    fireEvent.click(screen.getByTitle('Open app.php at line 2'));
    expect(onSelectFile).toHaveBeenCalledWith('app.php');
    expect(onChangeMode).toHaveBeenCalledWith('file');
  });
});
