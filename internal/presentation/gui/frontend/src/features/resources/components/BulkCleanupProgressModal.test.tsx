import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { CleanupJobDTO } from '@/shared/api/types';
import { BulkCleanupProgressModal } from './BulkCleanupProgressModal';

const JOB_RUNNING: CleanupJobDTO = {
  id: 'clean_1',
  status: 'running',
  total: 3,
  completed: 2,
  deleted: 2,
  failed: 0,
  delete_branches: true,
  force_dirty: false,
  started_at: '2026-12-26T00:00:00Z',
  items: [
    { project_id: 'p1', project_name: 'conduit', worktree_id: 'wt1', branch_name: 'feat/a', status: 'deleted' },
    { project_id: 'p1', project_name: 'conduit', worktree_id: 'wt2', branch_name: 'feat/b', status: 'deleted' },
    { project_id: 'p1', project_name: 'conduit', worktree_id: 'wt3', branch_name: 'feat/c', status: 'deleting' },
  ],
};

describe('BulkCleanupProgressModal', () => {
  it('renders live progress counter, per-row states, and triggers Run in background', () => {
    const onBg = vi.fn();
    render(
      <BulkCleanupProgressModal
        open
        job={JOB_RUNNING}
        onRunInBackground={onBg}
        onClose={() => {}}
      />,
    );

    expect(screen.getByRole('dialog', { name: 'Deleting 3 workspaces' })).toBeInTheDocument();
    expect(screen.getByText('2 of 3 deleted')).toBeInTheDocument();
    expect(screen.getAllByText('Deleted')).toHaveLength(2);
    expect(screen.getByText('Deleting...')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Run in background/i }));
    expect(onBg).toHaveBeenCalledTimes(1);
  });

  it('displays errors and Done action when finished with failures', () => {
    const onClose = vi.fn();
    render(
      <BulkCleanupProgressModal
        open
        job={{
          ...JOB_RUNNING,
          status: 'completed_with_errors',
          completed: 3,
          deleted: 2,
          failed: 1,
          items: [
            JOB_RUNNING.items[0],
            JOB_RUNNING.items[1],
            { ...JOB_RUNNING.items[2], status: 'failed', error: 'uncommitted changes detected' },
          ],
        }}
        onRunInBackground={() => {}}
        onClose={onClose}
      />,
    );

    expect(screen.getByText('uncommitted changes detected')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Done' }));
    expect(onClose).toHaveBeenCalledWith(true);
  });
});
