import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { StoryViewerDrawer } from './StoryViewerDrawer';
import type { KanbanBoardCardDTO, PMStoryDetailDTO } from '../api/types';

const meta: Meta<typeof StoryViewerDrawer> = {
  title: 'Features/Tasks/StoryViewerDrawer',
  component: StoryViewerDrawer,
  decorators: [
    (Story) => {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return (
        <QueryClientProvider client={qc}>
          <TooltipProvider>
            <div className="relative h-[680px] w-full bg-background">
              <Story />
            </div>
          </TooltipProvider>
        </QueryClientProvider>
      );
    },
  ],
};

export default meta;
type Story = StoryObj<typeof StoryViewerDrawer>;

const linearCard: KanbanBoardCardDTO = {
  id: 'ext:linear:CON-18',
  project_id: 'proj-conduit',
  project_name: 'conduit-go',
  source: 'linear',
  key: 'CON-18',
  title: 'Official PM provider plugins: Linear, GitHub Spec Kit viewer, Jira & ClickUp',
  status: 'in_progress',
  status_label: 'In Progress',
  priority: 2,
  position: 100,
  labels: ['Feature', 'Plugins'],
  assignee: 'Martin',
  external_provider: 'linear',
  external_id: 'CON-18',
  external_url: 'https://linear.app/conduit-harness/issue/CON-18',
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-24T12:00:00Z',
};

const linearDetail: PMStoryDetailDTO = {
  provider: 'linear',
  plugin_id: 'conduit.linear',
  project_id: 'proj-conduit',
  story: {
    id: 'uuid-18',
    key: 'CON-18',
    title: linearCard.title,
    description:
      '## Scope\n\n- Unified **Story Viewer + Comments** inside Conduit\n- Official adapters: Linear, GitHub Spec Kit, Jira, ClickUp\n- Rate-limit protection & approval-gated MCP writes for `@assistant`',
    status: 'In Progress',
    status_kind: 'in_progress',
    priority: 2,
    assignee: 'Martin',
    url: linearCard.external_url,
    labels: ['Feature', 'Plugins'],
  },
  comments: [
    {
      id: 'c1',
      story_id: 'uuid-18',
      author: 'Martin',
      body: 'Make sure ClickUp honors a conservative 100 calls/day budget guard.',
      created_at: '2026-12-24T11:30:00Z',
    },
  ],
};

export const LinearWithComments: Story = {
  args: {
    open: true,
    card: linearCard,
    staticDetail: linearDetail,
    onClose: () => {},
    onOpenThread: () => {},
    onSubmitCommentOverride: async () => {},
    onTransitionOverride: async () => {},
  },
};

export const SpecKitTasksProgress: Story = {
  args: {
    open: true,
    card: {
      ...linearCard,
      id: 'ext:speckit:specs/020-kanban',
      source: 'speckit',
      key: 'SPEC-020',
      title: '020 — Global Kanban, Plugin Platform & PM Integrations',
      external_provider: 'speckit',
      external_id: 'specs/020-kanban',
      external_url: undefined,
    },
    staticDetail: {
      provider: 'speckit',
      plugin_id: 'conduit.speckit',
      project_id: 'proj-conduit',
      story: {
        id: 'specs/020-kanban',
        key: 'SPEC-020',
        title: '020 — Global Kanban, Plugin Platform & PM Integrations',
        description: 'Reads local `.specify/` and `specs/` directly from the repository worktree.',
        status: 'In Progress',
        status_kind: 'in_progress',
      },
      comments: [],
      spec_tasks: {
        total: 4,
        done: 2,
        in_progress: 1,
        percent: 50,
        items: [
          { index: 0, line: 3, text: 'Build Linear GraphQL PMProvider', status: 'done' },
          { index: 1, line: 4, text: 'Build GitHub Spec Kit file-based viewer', status: 'done' },
          { index: 2, line: 5, text: 'Build ClickUp rate-limit guard', status: 'in_progress' },
          { index: 3, line: 6, text: 'Wire unified Story Viewer drawer', status: 'pending' },
        ],
      },
    },
    onClose: () => {},
    onOpenThread: () => {},
    onSubmitCommentOverride: async () => {},
    onToggleSpecTaskOverride: async () => {},
  },
};

export const ClickUpRateLimitAndCommentsError: Story = {
  args: {
    open: true,
    card: {
      ...linearCard,
      id: 'ext:clickup:cu-99',
      source: 'clickup',
      key: 'CU-99',
      title: 'ClickUp rate-limited task preview',
      external_provider: 'clickup',
      external_id: 'cu-99',
    },
    staticDetail: {
      provider: 'clickup',
      plugin_id: 'conduit.clickup',
      project_id: 'proj-conduit',
      story: {
        id: 'cu-99',
        key: 'CU-99',
        title: 'ClickUp rate-limited task preview',
        description: 'Demonstrates daily budget visibility and explicit comments error banner.',
        status: 'In Progress',
        status_kind: 'in_progress',
      },
      comments: [],
      comments_error: 'pm provider rate limit exceeded: clickup daily safety budget (100/day) reached',
      rate_limit: {
        provider: 'clickup',
        daily_limit: 100,
        daily_used: 100,
        cooldown_until: '2026-12-25T00:00:00Z',
      },
    },
    onClose: () => {},
  },
};
