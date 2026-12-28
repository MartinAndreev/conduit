import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ResourceSnapshotDTO } from '@/shared/api/types';
import { ResourceMonitorPopover } from './ResourceMonitorPopover';

const SAMPLE_SNAPSHOT: ResourceSnapshotDTO = {
  collected_at: '2026-12-26T00:00:00Z',
  system_total_bytes: 16 * 1024 * 1024 * 1024,
  total_rss_bytes: 256 * 1024 * 1024,
  total_cpu_percent: 12.5,
  active_pty_count: 1,
  categories: [
    { id: 'conduit', label: 'Conduit', rss_bytes: 100 * 1024 * 1024, cpu_percent: 2.0, process_count: 2 },
    { id: 'agents', label: 'Bots & Agents', rss_bytes: 80 * 1024 * 1024, cpu_percent: 8.5, process_count: 1 },
    { id: 'terminals', label: 'Terminals', rss_bytes: 76 * 1024 * 1024, cpu_percent: 2.0, process_count: 2 },
  ],
  tree: [
    {
      id: 'project:proj_1',
      kind: 'project',
      label: 'conduit-go',
      cpu_percent: 10.5,
      rss_bytes: 156 * 1024 * 1024,
      children: [
        {
          id: 'session:sess_1',
          kind: 'agent',
          label: '@coder',
          subtitle: 'claude · sonnet',
          status: 'running',
          conversation_id: 'conv_1',
          bot_id: 'coder',
          can_stop: true,
          cpu_percent: 8.5,
          rss_bytes: 80 * 1024 * 1024,
        },
        {
          id: 'pty:term_1',
          kind: 'terminal',
          label: 'Terminal 1',
          subtitle: 'zsh',
          status: 'running',
          pid: 9001,
          terminal_id: 'term_1',
          can_stop: true,
          cpu_percent: 2.0,
          rss_bytes: 76 * 1024 * 1024,
        },
      ],
    },
  ],
  ptys: [
    {
      id: 'term_1',
      name: 'Terminal 1',
      project_id: 'proj_1',
      project_name: 'conduit-go',
      thread_id: 'thr_1',
      thread_title: 'Main',
      shell: 'zsh',
      cwd: '/repo/conduit',
      status: 'running',
      owner_actor: 'human',
      shared_with_bots: false,
      pid: 9001,
      cpu_percent: 2.0,
      rss_bytes: 76 * 1024 * 1024,
      process_count: 2,
      created_at: '2026-12-26T00:00:00Z',
    },
  ],
  cleanup: {
    total_worktrees: 3,
    stale_worktrees: 1,
    archived_threads: 1,
    projects: [
      {
        project_id: 'proj_1',
        project_name: 'conduit-go',
        total_worktrees: 3,
        stale_worktrees: 1,
        archived_threads: 1,
      },
    ],
  },
};

function renderWithQuery(ui: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

describe('ResourceMonitorPopover', () => {
  it('opens on click, displays tree and allows stopping agent sessions', () => {
    const onEvict = vi.fn();
    renderWithQuery(
      <ResourceMonitorPopover
        mockSnapshot={SAMPLE_SNAPSHOT}
        onEvictSessionOverride={onEvict}
      />,
    );

    const trigger = screen.getByRole('button', { name: 'Resource Monitor and Active PTYs' });
    fireEvent.click(trigger);

    expect(screen.getByRole('dialog', { name: 'Resource Monitor' })).toBeInTheDocument();
    expect(screen.getByText('@coder')).toBeInTheDocument();
    expect(screen.getByText('Terminal 1')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Stop @coder' }));
    expect(onEvict).toHaveBeenCalledWith('conv_1', 'coder');
  });

  it('switches to PTYs and Cleanup tabs and triggers jump, close, and worktree manage actions', () => {
    const onJump = vi.fn();
    const onClose = vi.fn();
    const onManage = vi.fn();

    renderWithQuery(
      <ResourceMonitorPopover
        mockSnapshot={SAMPLE_SNAPSHOT}
        initialOpen
        onJumpToTerminal={onJump}
        onClosePTYOverride={onClose}
        onOpenProjectWorktrees={onManage}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /^PTYs/i }));
    expect(screen.getByText(/PID 9001/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Close PTY Terminal 1' }));
    expect(onClose).toHaveBeenCalledWith('term_1');

    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(onJump).toHaveBeenCalledWith(SAMPLE_SNAPSHOT.ptys[0]);

    // Reopen and test Cleanup tab multi-select bulk deletion.
    fireEvent.click(screen.getByRole('button', { name: 'Resource Monitor and Active PTYs' }));
    fireEvent.click(screen.getByRole('button', { name: /^Cleanup/i }));
    expect(screen.getByText('Total worktrees')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Manage' }));
    expect(onManage).toHaveBeenCalledWith('proj_1');
  });

  it('supports multi-select bulk cleanup candidates with dirty warnings and dispatches cleanup', () => {
    const onStartCleanup = vi.fn();
    renderWithQuery(
      <ResourceMonitorPopover
        mockSnapshot={SAMPLE_SNAPSHOT}
        mockCandidates={[
          {
            project_id: 'proj_1',
            project_name: 'conduit-go',
            worktree_id: 'wt_old',
            branch_name: 'feat/old-branch',
            canonical_path: '/repo/wt-old',
            role: 'child',
            dirty: false,
            missing: false,
            size_bytes: 50 * 1024 * 1024,
            updated_at: '2026-11-20T00:00:00Z',
            age_days: 35,
            recommended: true,
            reason: 'Child agent worktree',
            active_pty_count: 1,
            thread_archived: true,
          },
          {
            project_id: 'proj_1',
            project_name: 'conduit-go',
            worktree_id: 'wt_dirty',
            branch_name: 'feat/wip',
            canonical_path: '/repo/wt-wip',
            role: 'integration',
            dirty: true,
            missing: false,
            size_bytes: 12 * 1024 * 1024,
            updated_at: '2026-12-25T00:00:00Z',
            age_days: 1,
            recommended: false,
            reason: 'Active (1d ago)',
            active_pty_count: 0,
            thread_archived: false,
          },
        ]}
        initialOpen
        initialTab="cleanup"
        onStartCleanupOverride={onStartCleanup}
      />,
    );

    expect(screen.getByText('feat/old-branch')).toBeInTheDocument();
    expect(screen.getByText('Uncommitted changes')).toBeInTheDocument();
    expect(screen.getByText(/35d ago/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Select recommended' }));
    fireEvent.click(screen.getByRole('button', { name: /Delete 1 workspace/i }));

    expect(onStartCleanup).toHaveBeenCalledWith({
      items: [{ project_id: 'proj_1', worktree_id: 'wt_old' }],
      delete_branches: true,
      force_dirty: false,
    });
  });
});
