import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { KeepAwakePopover } from './KeepAwakePopover';

const qc = new QueryClient();

const meta: Meta<typeof KeepAwakePopover> = {
  title: 'Resources / KeepAwakePopover',
  component: KeepAwakePopover,
  decorators: [
    (Story) => (
      <QueryClientProvider client={qc}>
        <div className="flex h-[360px] items-end justify-end bg-background p-6">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
  args: {
    initialOpen: true,
  },
};

export default meta;
type Story = StoryObj<typeof KeepAwakePopover>;

export const AgentActive: Story = {
  args: {
    mockStatus: {
      mode: 'agent',
      keep_screen_on: true,
      active: true,
      active_work_count: 2,
      status_label: 'Agent · Active',
      backend: 'caffeinate',
      supported: true,
      updated_at: '2026-12-26T00:00:00Z',
    },
  },
};

export const OnActive: Story = {
  args: {
    mockStatus: {
      mode: 'on',
      keep_screen_on: false,
      active: true,
      active_work_count: 0,
      status_label: 'On · Active',
      backend: 'caffeinate',
      supported: true,
      updated_at: '2026-12-26T00:00:00Z',
    },
  },
};

export const OffInactive: Story = {
  args: {
    mockStatus: {
      mode: 'off',
      keep_screen_on: false,
      active: false,
      active_work_count: 0,
      status_label: 'Off · Inactive',
      backend: 'caffeinate',
      supported: true,
      updated_at: '2026-12-26T00:00:00Z',
    },
  },
};
