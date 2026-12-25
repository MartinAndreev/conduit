import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ResourceSnapshotDTO } from '@/shared/api/types';
import { ResourceMonitorPopover } from './ResourceMonitorPopover';

const qc = new QueryClient();

const MOCK_SNAPSHOT: ResourceSnapshotDTO = {
  collected_at: '2026-12-26T00:00:00Z',
  system_total_bytes: 16 * 1024 * 1024 * 1024,
  total_rss_bytes: 540 * 1024 * 1024,
  total_cpu_percent: 18.4,
  active_pty_count: 2,
  categories: [
    { id: 'conduit', label: 'Conduit', rss_bytes: 160 * 1024 * 1024, cpu_percent: 2.1, process_count: 2 },
    { id: 'agents', label: 'Bots & Agents', rss_bytes: 110 * 1024 * 1024, cpu_percent: 9.5, process_count: 2 },
    { id: 'terminals', label: 'Terminals', rss_bytes: 95 * 1024 * 1024, cpu_percent: 4.2, process_count: 3 },
    { id: 'browser', label: 'Browser', rss_bytes: 155 * 1024 * 1024, cpu_percent: 2.4, process_count: 4 },
    { id: 'plugins', label: 'Plugins', rss_bytes: 20 * 1024 * 1024, cpu_percent: 0.2, process_count: 1 },
  ],
  tree: [
    {
      id: 'group:conduit',
      kind: 'group',
      label: 'Conduit Core',
      subtitle: 'Daemon, GUI & Plugins',
      cpu_percent: 2.3,
      rss_bytes: 180 * 1024 * 1024,
      children: [
        { id: 'conduit:daemon', kind: 'daemon', label: 'Conduit Daemon', subtitle: 'conduit', status: 'running', pid: 41002, cpu_percent: 0.9, rss_bytes: 48 * 1024 * 1024 },
        { id: 'conduit:gui', kind: 'gui', label: 'Conduit Desktop GUI', subtitle: 'Conduit', status: 'running', pid: 41018, cpu_percent: 1.2, rss_bytes: 112 * 1024 * 1024 },
      ],
    },
    {
      id: 'project:proj_conduit',
      kind: 'project',
      label: 'conduit-go',
      subtitle: '/Users/dev/Projects/conduit-go',
      cpu_percent: 16.1,
      rss_bytes: 360 * 1024 * 1024,
      children: [
        { id: 'session:sess_1', kind: 'agent', label: '@coder', subtitle: 'claude · claude-sonnet-4-6', status: 'running', conversation_id: 'conv_1', bot_id: 'coder', can_stop: true, cpu_percent: 9.5, rss_bytes: 110 * 1024 * 1024 },
        { id: 'pty:term_1', kind: 'terminal', label: 'Terminal 1', subtitle: 'CON-24 · zsh', status: 'running', pid: 42110, terminal_id: 'term_1', can_stop: true, cpu_percent: 4.2, rss_bytes: 95 * 1024 * 1024 },
        { id: 'browser:proj_conduit', kind: 'browser', label: 'Chromium (proj_conduit)', subtitle: '1 tab · http://localhost:5173', status: 'running', pid: 42200, cpu_percent: 2.4, rss_bytes: 155 * 1024 * 1024 },
      ],
    },
  ],
  ptys: [
    {
      id: 'term_1',
      name: 'Terminal 1',
      project_id: 'proj_conduit',
      project_name: 'conduit-go',
      thread_id: 'thr_1',
      thread_title: 'CON-24',
      shell: 'zsh',
      cwd: '/Users/dev/Projects/conduit-go',
      status: 'running',
      owner_actor: 'human',
      shared_with_bots: false,
      pid: 42110,
      cpu_percent: 4.2,
      rss_bytes: 95 * 1024 * 1024,
      process_count: 2,
      created_at: '2026-12-26T00:00:00Z',
    },
    {
      id: 'term_2',
      name: 'Bot Shell',
      project_id: 'proj_conduit',
      project_name: 'conduit-go',
      thread_id: 'thr_1',
      thread_title: 'CON-24',
      shell: 'zsh',
      cwd: '/Users/dev/Projects/conduit-go',
      status: 'running',
      owner_actor: 'bot',
      last_bot_id: 'coder',
      shared_with_bots: true,
      pid: 42155,
      cpu_percent: 0.4,
      rss_bytes: 14 * 1024 * 1024,
      process_count: 1,
      created_at: '2026-12-26T00:00:00Z',
    },
  ],
  cleanup: {
    total_worktrees: 5,
    stale_worktrees: 2,
    archived_threads: 2,
    projects: [
      { project_id: 'proj_conduit', project_name: 'conduit-go', total_worktrees: 5, stale_worktrees: 2, archived_threads: 2 },
    ],
  },
};

const meta: Meta<typeof ResourceMonitorPopover> = {
  title: 'Resources / ResourceMonitorPopover',
  component: ResourceMonitorPopover,
  decorators: [
    (Story) => (
      <QueryClientProvider client={qc}>
        <div className="flex h-[560px] items-end justify-end bg-background p-6">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
  args: {
    mockSnapshot: MOCK_SNAPSHOT,
    initialOpen: true,
  },
};

export default meta;
type Story = StoryObj<typeof ResourceMonitorPopover>;

export const ResourcesTree: Story = {
  args: { initialTab: 'resources' },
};

export const ActivePTYs: Story = {
  args: { initialTab: 'ptys' },
};

export const CleanupOverview: Story = {
  args: {
    initialTab: 'cleanup',
    mockCandidates: [
      {
        project_id: 'proj_conduit',
        project_name: 'conduit-go',
        worktree_id: 'wt_1',
        branch_name: 'feat/con-18-old-coder',
        canonical_path: '/Users/dev/.conduit/worktrees/conduit-go/con-18-old-coder',
        role: 'child',
        dirty: false,
        missing: false,
        size_bytes: 142 * 1024 * 1024,
        updated_at: '2026-11-21T00:00:00Z',
        age_days: 35,
        recommended: true,
        reason: 'Archived thread',
        active_pty_count: 1,
        thread_archived: true,
      },
      {
        project_id: 'proj_conduit',
        project_name: 'conduit-go',
        worktree_id: 'wt_2',
        branch_name: 'feat/wip-dirty',
        canonical_path: '/Users/dev/.conduit/worktrees/conduit-go/wip-dirty',
        role: 'integration',
        dirty: true,
        missing: false,
        size_bytes: 68 * 1024 * 1024,
        updated_at: '2026-12-24T00:00:00Z',
        age_days: 2,
        recommended: false,
        reason: 'Active (2d ago)',
        active_pty_count: 0,
        thread_archived: false,
      },
    ],
  },
};
