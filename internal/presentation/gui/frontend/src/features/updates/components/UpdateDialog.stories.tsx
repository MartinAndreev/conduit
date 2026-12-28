import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { updateSamples, updatesTransport } from '../model/samples';
import { UpdateDialog } from './UpdateDialog';

const meta: Meta<typeof UpdateDialog> = {
  title: 'Updates / UpdateDialog',
  component: UpdateDialog,
  args: { open: true, onOpenChange: () => {}, transport: updatesTransport(updateSamples.available), locale: 'en' },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <Story />
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof UpdateDialog>;

export const Available: Story = { args: { transport: updatesTransport(updateSamples.available) } };
export const WithAgents: Story = { args: { transport: updatesTransport(updateSamples.withAgents) } };
export const Downloading: Story = { args: { transport: updatesTransport(updateSamples.downloading) } };
export const Restarting: Story = { args: { transport: updatesTransport(updateSamples.restarting) } };
export const Failed: Story = { args: { transport: updatesTransport(updateSamples.failed) } };
export const FailedAfterRestart: Story = { args: { transport: updatesTransport(updateSamples.failedAfterRestart) } };
export const Manual: Story = { args: { transport: updatesTransport(updateSamples.manual) } };
export const FromSource: Story = { args: { transport: updatesTransport(updateSamples.fromSource) } };
export const Bulgarian: Story = { args: { transport: updatesTransport(updateSamples.withAgents), locale: 'bg' } };
