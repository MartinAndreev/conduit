import type { Meta, StoryObj } from '@storybook/react';
import type { CleanupJobDTO } from '@/shared/api/types';
import { BulkCleanupProgressModal } from './BulkCleanupProgressModal';

const RUNNING_JOB: CleanupJobDTO = {
  id: 'clean_demo_1',
  status: 'running',
  total: 3,
  completed: 1,
  deleted: 1,
  failed: 0,
  delete_branches: true,
  force_dirty: false,
  started_at: '2026-12-26T00:00:00Z',
  items: [
    {
      project_id: 'proj_1',
      project_name: 'conduit-go',
      worktree_id: 'wt_1',
      branch_name: 'feat/con-18-old-coder',
      canonical_path: '/Users/dev/.conduit/worktrees/conduit-go/con-18-old-coder',
      role: 'child',
      status: 'deleted',
    },
    {
      project_id: 'proj_1',
      project_name: 'conduit-go',
      worktree_id: 'wt_2',
      branch_name: 'feat/con-18-old',
      canonical_path: '/Users/dev/.conduit/worktrees/conduit-go/con-18-old',
      role: 'integration',
      status: 'deleting',
    },
    {
      project_id: 'proj_2',
      project_name: 'fakturirane-bg',
      worktree_id: 'wt_3',
      branch_name: 'fix/pdf-export',
      canonical_path: '/Users/dev/.conduit/worktrees/fakturirane-bg/pdf-export',
      role: 'integration',
      status: 'pending',
    },
  ],
};

const COMPLETED_WITH_ERROR_JOB: CleanupJobDTO = {
  ...RUNNING_JOB,
  status: 'completed_with_errors',
  completed: 3,
  deleted: 2,
  failed: 1,
  finished_at: '2026-12-26T00:00:12Z',
  items: [
    RUNNING_JOB.items[0],
    { ...RUNNING_JOB.items[1], status: 'deleted' },
    {
      ...RUNNING_JOB.items[2],
      status: 'failed',
      error: 'worktree has uncommitted changes; enable Force dirty to remove',
    },
  ],
};

const meta: Meta<typeof BulkCleanupProgressModal> = {
  title: 'Resources / BulkCleanupProgressModal',
  component: BulkCleanupProgressModal,
  args: {
    open: true,
    onRunInBackground: () => {},
    onClose: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof BulkCleanupProgressModal>;

export const InProgress: Story = {
  args: { job: RUNNING_JOB },
};

export const CompletedWithWarning: Story = {
  args: { job: COMPLETED_WITH_ERROR_JOB },
};
