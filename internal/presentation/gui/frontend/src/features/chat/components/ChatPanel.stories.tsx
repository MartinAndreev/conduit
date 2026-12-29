import type { Meta, StoryObj } from '@storybook/react';
import { ChatPanel } from './ChatPanel';
import { mockApprovals, mockBots, mockGroups, mockMessages, mockSlashCommands } from '@/shared/test/mock-data';

const meta: Meta<typeof ChatPanel> = {
  title: 'Workbench / ChatPanel',
  component: ChatPanel,
  tags: ['autodocs'],
  args: {
    mode: 'group',
    messages: mockMessages,
    approvals: mockApprovals,
    bots: mockBots,
    groups: mockGroups,
    slashCommands: mockSlashCommands,
    locale: 'en',
    onSendMessage: () => {},
    onSelectMode: () => {},
    onPauseThread: () => {},
    onResumeThread: () => {},
    onApproveCard: () => {},
    onDismissCard: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof ChatPanel>;

export const GroupChatWithApproval: Story = {
  render: (args) => (
    <div className="h-[680px] max-w-3xl border border-border mx-auto my-2 rounded-lg overflow-hidden">
      <ChatPanel {...args} />
    </div>
  ),
};

export const ThreadPrivateDM: Story = {
  args: {
    mode: 'thread_dm',
    activeDMBotId: 'backend',
    approvals: [],
    messages: [mockMessages[0], mockMessages[1]],
  },
  render: (args) => (
    <div className="h-[680px] max-w-3xl border border-border mx-auto my-2 rounded-lg overflow-hidden">
      <ChatPanel {...args} />
    </div>
  ),
};

export const PausedLoopGuard: Story = {
  args: {
    threadSettings: {
      project_id: 'proj_conduit',
      thread_id: 'thr_con9',
      default_addressing: 'explicit_only',
      max_bot_hops: 5,
      paused: true,
      pause_reason: 'max_bot_hops reached',
    },
  },
  render: (args) => (
    <div className="h-[680px] max-w-3xl border border-border mx-auto my-2 rounded-lg overflow-hidden">
      <ChatPanel {...args} />
    </div>
  ),
};
