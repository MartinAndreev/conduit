import type { Meta, StoryObj } from '@storybook/react';
import { NotificationsView } from './NotificationsView';
import { mockApprovals, mockNotifications } from '@/shared/test/mock-data';

const meta: Meta<typeof NotificationsView> = {
  title: 'Workbench / NotificationsView',
  component: NotificationsView,
  tags: ['autodocs'],
  args: {
    approvals: mockApprovals,
    notifications: mockNotifications,
    locale: 'en',
    onApproveCard: () => {},
    onDismissCard: () => {},
    onMarkRead: () => {},
    onDismissNotification: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof NotificationsView>;

export const Default: Story = {
  render: (args) => (
    <div className="h-[680px]">
      <NotificationsView {...args} />
    </div>
  ),
};
