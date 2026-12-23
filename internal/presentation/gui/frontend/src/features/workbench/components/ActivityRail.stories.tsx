import type { Meta, StoryObj } from '@storybook/react';
import { ActivityRail } from './ActivityRail';

const meta: Meta<typeof ActivityRail> = {
  title: 'Workbench / ActivityRail',
  component: ActivityRail,
  tags: ['autodocs'],
  args: {
    activeSection: 'workspace',
    unreadNotifications: 2,
    pendingApprovals: 1,
    wsState: 'connected',
    locale: 'en',
    onSelectSection: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof ActivityRail>;

export const Default: Story = {
  render: (args) => (
    <div className="h-[520px] flex">
      <ActivityRail {...args} />
    </div>
  ),
};

export const ReconnectingBulgarian: Story = {
  args: {
    activeSection: 'notifications',
    wsState: 'reconnecting',
    locale: 'bg',
    pendingApprovals: 2,
  },
  render: (args) => (
    <div className="h-[520px] flex">
      <ActivityRail {...args} />
    </div>
  ),
};
