import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { updateSamples, updatesTransport } from '../model/samples';
import { UpdatesSection } from './UpdatesSection';

const meta: Meta<typeof UpdatesSection> = {
  title: 'Updates / UpdatesSection',
  component: UpdatesSection,
  args: { transport: updatesTransport(updateSamples.upToDate), locale: 'en' },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <Story />
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof UpdatesSection>;

export const UpToDate: Story = { args: { transport: updatesTransport(updateSamples.upToDate) } };
export const Available: Story = { args: { transport: updatesTransport(updateSamples.available) } };
export const Offline: Story = { args: { transport: updatesTransport(updateSamples.offline) } };
export const Downloading: Story = { args: { transport: updatesTransport(updateSamples.downloading) } };
export const Failed: Story = { args: { transport: updatesTransport(updateSamples.failed) } };
export const FromSource: Story = { args: { transport: updatesTransport(updateSamples.fromSource) } };
export const Bulgarian: Story = { args: { transport: updatesTransport(updateSamples.available), locale: 'bg' } };
