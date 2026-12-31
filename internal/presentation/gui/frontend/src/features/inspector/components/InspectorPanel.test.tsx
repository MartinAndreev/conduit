import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { ToastViewport, clearToasts } from '@/shared/ui/toast';
import { setUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { DaemonTransport } from '@/shared/api/http';
import type { FileTreeResponse } from '@/shared/api/types';
import { InspectorPanel } from './InspectorPanel';

vi.mock('../hooks/usePRMonitor', () => ({ usePRMonitor: () => ({}) }));

const fileTree: FileTreeResponse = {
  root_path: '/repo',
  entries: [
    { name: 'cmd', path: 'cmd', kind: 'dir', has_children: true },
    { name: 'empty', path: 'empty', kind: 'dir', has_children: false },
    { name: 'go.mod', path: 'go.mod', kind: 'file' },
  ],
} as FileTreeResponse;

afterEach(() => act(clearToasts));

describe('InspectorPanel files', () => {
  it('loads a folder when it opens and selects a file in it', async () => {
    const request = vi.fn().mockResolvedValue({ entries: [{ name: 'main.go', path: 'cmd/main.go', kind: 'file' }] });
    const onSelectFile = vi.fn();
    render(
      <TooltipProvider>
        <InspectorPanel
          activeTab="files"
          onSelectTab={() => {}}
          fileTree={fileTree}
          onSelectFile={onSelectFile}
          changes={null}
          onSelectDiffFile={() => {}}
          todos={[]}
          handovers={[]}
          memoryRecords={[]}
          notes={[]}
          pullRequests={[]}
          verifications={[]}
          crossLinks={[]}
          transport={{ request } as unknown as DaemonTransport}
          projectId="p1"
          locale="en"
        />
      </TooltipProvider>,
    );

    fireEvent.click(screen.getByRole('treeitem', { name: 'empty' }));
    expect(request).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('treeitem', { name: 'cmd' }));
    fireEvent.click(await screen.findByRole('treeitem', { name: 'main.go' }));
    expect(request).toHaveBeenCalledTimes(1);
    expect(request.mock.calls[0][1]).toContain('/projects/p1/files?path=cmd&depth=2');
    expect(onSelectFile).toHaveBeenCalledWith('cmd/main.go');
  });

  function showTree(answer: () => unknown, tree: FileTreeResponse | null = fileTree) {
    const request = vi.fn(async (method: string, path: string) => {
      if (method === 'GET') {
        const dir = new URLSearchParams(path.split('?')[1]).get('path')!;
        return { entries: [{ name: 'main.go', path: `${dir}/main.go`, kind: 'file' }] };
      }
      return answer();
    });
    const onPathRenamed = vi.fn();
    const onSelectFile = vi.fn();
    render(
      <TooltipProvider>
        <InspectorPanel
          activeTab="files"
          onSelectTab={() => {}}
          fileTree={tree}
          onSelectFile={onSelectFile}
          onPathRenamed={onPathRenamed}
          changes={null}
          onSelectDiffFile={() => {}}
          todos={[]}
          handovers={[]}
          memoryRecords={[]}
          notes={[]}
          pullRequests={[]}
          verifications={[]}
          crossLinks={[]}
          transport={{ request } as unknown as DaemonTransport}
          projectId="p1"
          locale="en"
        />
        <ToastViewport />
      </TooltipProvider>,
    );
    return { request, onPathRenamed, onSelectFile };
  }
  const type = async (value: string) => {
    fireEvent.change(screen.getByRole('textbox'), { target: { value } });
    await act(async () => void fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' }));
  };

  it('renames a file in its row, in the same folder, without opening it', async () => {
    const { request, onPathRenamed, onSelectFile } = showTree(() => ({ path: 'cmd/app.go', kind: 'file' }));
    fireEvent.click(screen.getByRole('treeitem', { name: 'cmd' }));
    fireEvent.keyDown(await screen.findByRole('treeitem', { name: /main.go/ }), { key: 'F2' });
    expect(screen.queryByRole('dialog')).toBeNull();
    request.mockClear();
    await type('app.go');
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/projects/p1/files/rename', expect.objectContaining({
      old_path: 'cmd/main.go',
      new_path: 'cmd/app.go',
    }));
    expect(onPathRenamed).toHaveBeenCalledWith('cmd/main.go', 'cmd/app.go');
    // The opened folder is read again and does not turn empty.
    expect(request.mock.calls.map(([, path]) => path)).toContain('/api/v1/projects/p1/files?path=cmd&depth=2');
    expect(onSelectFile).not.toHaveBeenCalled();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('opens the field from the pencil, and says why a name is not possible', async () => {
    showTree(() => {
      throw new Error('already exists: go.sum');
    });
    fireEvent.click(screen.getByRole('button', { name: 'Rename go.mod' }));
    await type('go.sum');
    expect(screen.getByRole('alert')).toHaveTextContent(/Nothing was renamed.*already exists/);
    expect(screen.getByRole('textbox')).toHaveValue('go.sum');
  });

  it('does not rename a folder with unsaved files', async () => {
    setUnsavedFiles('test', ['cmd/main.go']);
    const { request } = showTree(() => ({}));
    fireEvent.click(screen.getByRole('button', { name: 'Rename cmd' }));
    await type('app');
    expect(screen.getByRole('alert')).toHaveTextContent(/Save cmd\/main.go first/);
    expect(request).not.toHaveBeenCalled();
    setUnsavedFiles('test', []);
  });

  it('creates a file in a folder that was closed, and opens it', async () => {
    const { request, onSelectFile } = showTree(() => ({ path: 'cmd/app.go', kind: 'file' }));
    fireEvent.click(screen.getByRole('button', { name: 'New file in cmd' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('textbox', { name: 'Name of the new file' })).toHaveFocus();
    expect(await screen.findByRole('treeitem', { name: /main.go/ })).toBeInTheDocument();
    await type('app.go');
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/projects/p1/files/create', expect.objectContaining({
      path: 'cmd/app.go',
      is_dir: false,
    }));
    expect(onSelectFile).toHaveBeenCalledWith('cmd/app.go');
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('creates a folder at the top of a project without files', async () => {
    const { request, onSelectFile } = showTree(() => ({ path: 'src/ui', kind: 'dir' }), null);
    fireEvent.click(screen.getByRole('button', { name: 'New folder' }));
    await type('src/ui/');
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/projects/p1/files/create', expect.objectContaining({
      path: 'src/ui',
      is_dir: true,
    }));
    expect(onSelectFile).not.toHaveBeenCalled();
  });

  it('creates nothing after Escape, and keeps a name that is taken', async () => {
    const { request } = showTree(() => {
      throw new Error('already exists: go.mod');
    });
    fireEvent.click(screen.getByRole('button', { name: 'New file' }));
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'New file' }));
    await type('go.mod');
    expect(screen.getByRole('alert')).toHaveTextContent(/Nothing was created.*already exists/);
    expect(screen.getByRole('textbox')).toHaveValue('go.mod');
  });
});
