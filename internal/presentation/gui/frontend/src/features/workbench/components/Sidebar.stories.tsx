import type { Meta, StoryObj } from '@storybook/react';
import { Sidebar } from './Sidebar';
import { mockBots, mockPRs, mockProjects, mockQuota, mockThreads, mockWorktrees } from '@/shared/test/mock-data';

const meta: Meta<typeof Sidebar> = {
  title: 'Workbench / Sidebar',
  component: Sidebar,
  tags: ['autodocs'],
  args: {
    projects: mockProjects,
    threadsByProject: mockThreads,
    worktreesByProject: mockWorktrees,
    prsByProject: { proj_conduit: mockPRs },
    bots: mockBots,
    botUnreadCounts: { assistant: 1, backend: 2 },
    botLastSnippet: {
      assistant: 'Prepared merge-back approval card',
      backend: 'Race test suite green (3.2s)',
      frontend: 'Storybook UI kit updated',
      reviewer: 'Ready to audit CON-9 diff',
    },
    activeSelection: { kind: 'thread', projectId: 'proj_conduit', threadId: 'thr_con9', worktreeId: 'wt_int_1' },
    quota: mockQuota,
    quotaWindow: 'day',
    locale: 'en',
    onSelectThread: () => {},
    onSelectBot: () => {},
    onCreateThread: () => {},
    onManageBots: () => {},
    onChangeQuotaWindow: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof Sidebar>;

export const DefaultWorkspace: Story = {
  render: (args) => (
    <div className="h-[760px] flex">
      <Sidebar {...args} />
    </div>
  ),
};

export const ChildWorktreeSelected: Story = {
  args: {
    activeSelection: { kind: 'thread', projectId: 'proj_conduit', threadId: 'thr_con9', worktreeId: 'wt_child_ui' },
  },
  render: (args) => (
    <div className="h-[760px] flex">
      <Sidebar {...args} />
    </div>
  ),
};

export const BotHomeSelected: Story = {
  args: {
    activeSelection: { kind: 'bot', botId: 'backend' },
  },
  render: (args) => (
    <div className="h-[760px] flex">
      <Sidebar {...args} />
    </div>
  ),
};
