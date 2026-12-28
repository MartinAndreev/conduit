import type { Meta, StoryObj } from '@storybook/react';
import { HarnessQuotaBar } from './HarnessQuotaBar';
import { mockQuota } from '@/shared/test/mock-data';

const meta: Meta<typeof HarnessQuotaBar> = {
  title: 'Workbench / HarnessQuotaBar',
  component: HarnessQuotaBar,
  tags: ['autodocs'],
  args: {
    quota: mockQuota,
    windowKind: 'day',
    locale: 'en',
    onChangeWindow: () => {},
    onRefresh: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof HarnessQuotaBar>;

export const Populated: Story = {
  render: (args) => (
    <div className="w-[264px] border border-border rounded-md overflow-hidden m-4">
      <HarnessQuotaBar {...args} />
    </div>
  ),
};

export const EmptyWindow: Story = {
  args: { quota: { ...mockQuota, summaries: [] } },
  render: (args) => (
    <div className="w-[264px] border border-border rounded-md overflow-hidden m-4">
      <HarnessQuotaBar {...args} />
    </div>
  ),
};
