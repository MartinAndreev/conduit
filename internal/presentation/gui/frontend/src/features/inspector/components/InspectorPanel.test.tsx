import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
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
});
