import type { Meta, StoryObj } from '@storybook/react';
import { PRMonitorPanel } from './PRMonitorPanel';
import type { EffectiveBotProfile, PRMonitorViewDTO } from '@/shared/api/types';

const storyBots: EffectiveBotProfile[] = [
  {
    id: 'coder',
    name: 'Coder',
    handle: '@coder',
    role: 'coder',
    avatar: 'CD',
    enabled: true,
    soul: '',
    primary_source: 'builtin',
    has_repo_override: false,
    effective_capabilities: [],
    workspace_writable: true,
  },
  {
    id: 'reviewer',
    name: 'Kyle',
    handle: '@kyle',
    role: 'reviewer',
    avatar: 'KY',
    enabled: true,
    soul: '',
    primary_source: 'builtin',
    has_repo_override: false,
    effective_capabilities: [],
    workspace_writable: false,
  },
];

const meta: Meta<typeof PRMonitorPanel> = {
  title: 'Inspector/PRMonitorPanel',
  component: PRMonitorPanel,
  parameters: { layout: 'centered' },
  decorators: [
    (Story) => (
      <div className="w-[308px] rounded-xl border border-border bg-panel p-3 text-foreground">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof PRMonitorPanel>;

const conflictAndFailedCIMonitor: PRMonitorViewDTO = {
  project_id: 'proj_conduit',
  thread_id: 'thr_auth',
  remote: {
    plugin_id: 'conduit.github',
    provider_name: 'github',
    host: 'github.com',
    repo: 'MartinAndreev/conduit',
  },
  active_branch: 'feature/pr-mr-integration',
  base_branch: 'feature/go-migration',
  auth_required: false,
  synced_at: new Date().toISOString(),
  pull_requests: [
    {
      provider: 'github',
      unresolved_review_count: 1,
      matches_branch: true,
      pr: {
        id: '39',
        number: 39,
        repo: 'MartinAndreev/conduit',
        title: 'GitHub & GitLab PR/MR integration with human-only merge',
        state: 'open',
        draft: false,
        head_branch: 'feature/pr-mr-integration',
        head_sha: '8b73189633dedf70929143d574c03ed2f7141cf5',
        base_branch: 'feature/go-migration',
        has_conflicts: true,
        ci_state: 'failing',
        url: 'https://github.com/MartinAndreev/conduit/pull/39',
      },
      ci: {
        repo: 'MartinAndreev/conduit',
        ref: '8b73189',
        overall: 'failing',
        checks: [
          {
            name: 'Go Tests, Vet & Cross-Compile',
            status: 'completed',
            conclusion: 'failure',
            log_excerpt: '--- FAIL: TestGitHubMerge\n    expected status 403, got 200',
          },
          {
            name: 'Frontend (Vitest & Storybook)',
            status: 'completed',
            conclusion: 'success',
          },
        ],
      },
      comments: [
        {
          id: 'review:501',
          discussion_id: 'review:501',
          author: 'kyle',
          path: 'internal/daemon/httpapi/pr_controller.go',
          line: 189,
          body: 'Bind merge confirmation to the reviewed head SHA and a single-use server token.',
          created_at: new Date(Date.now() - 120_000).toISOString(),
        },
      ],
    },
  ],
};

export const ConflictAndFailedCI: Story = {
  args: {
    projectId: 'proj_conduit',
    threadId: 'thr_auth',
    monitor: conflictAndFailedCIMonitor,
    cachedPullRequests: [],
    bots: storyBots,
    onRefresh: () => {},
    onCreateOrUpdatePR: async () => {},
    onReplyComment: async () => {},
    onMergePRHuman: async () => ({ merged: true }),
    onForwardToBotChat: () => {},
  },
};

export const ReadyToMerge: Story = {
  args: {
    projectId: 'proj_conduit',
    threadId: 'thr_ready',
    monitor: {
      ...conflictAndFailedCIMonitor,
      pull_requests: [
        {
          ...conflictAndFailedCIMonitor.pull_requests[0],
          pr: {
            ...conflictAndFailedCIMonitor.pull_requests[0].pr,
            has_conflicts: false,
            ci_state: 'passing',
          },
          ci: {
            repo: 'MartinAndreev/conduit',
            ref: '8b73189',
            overall: 'passing',
            checks: [
              { name: 'Go Tests, Vet & Cross-Compile', status: 'completed', conclusion: 'success' },
              { name: 'Frontend (Vitest & Storybook)', status: 'completed', conclusion: 'success' },
            ],
          },
        },
      ],
    },
    cachedPullRequests: [],
    bots: storyBots,
    onRefresh: () => {},
    onMergePRHuman: async () => ({ merged: true }),
  },
};
