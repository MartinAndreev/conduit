import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { mockBots } from '@/shared/test/mock-data';
import { GroupChatDefaultsSection } from './GroupChatDefaultsSection';

const transport = {
  request: async (_method: string, _path: string, body?: unknown) =>
    body ?? { default_addressing: 'default_bot', default_bot_id: mockBots[0].id },
} as unknown as DaemonTransport;

const meta: Meta<typeof GroupChatDefaultsSection> = {
  title: 'Settings / GroupChatDefaultsSection',
  component: GroupChatDefaultsSection,
  args: { transport, bots: mockBots, locale: 'en' },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <Story />
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof GroupChatDefaultsSection>;

export const Default: Story = {};
export const Bulgarian: Story = { args: { locale: 'bg' } };
