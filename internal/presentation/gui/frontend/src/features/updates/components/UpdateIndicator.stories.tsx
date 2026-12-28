import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { updateSamples, updatesTransport } from '../model/samples';
import { UpdateIndicator } from './UpdateIndicator';

const meta: Meta<typeof UpdateIndicator> = {
  title: 'Updates / UpdateIndicator',
  component: UpdateIndicator,
  args: { transport: null, version: '0.8.1', locale: 'en' },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <footer className="flex h-7 items-center justify-end border-t border-border bg-rail/95 px-2.5">
          <Story />
        </footer>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof UpdateIndicator>;

export const UpToDate: Story = { args: { transport: updatesTransport(updateSamples.upToDate) } };
export const Checking: Story = { args: { transport: updatesTransport(updateSamples.checking) } };
export const Available: Story = { args: { transport: updatesTransport(updateSamples.available) } };
export const Downloading: Story = { args: { transport: updatesTransport(updateSamples.downloading) } };
export const Verifying: Story = { args: { transport: updatesTransport(updateSamples.verifying) } };
export const Ready: Story = { args: { transport: updatesTransport(updateSamples.ready) } };
export const Restarting: Story = { args: { transport: updatesTransport(updateSamples.restarting) } };
export const Failed: Story = { args: { transport: updatesTransport(updateSamples.failed) } };
export const FromSource: Story = { args: { transport: updatesTransport(updateSamples.fromSource) } };
export const Phone: Story = { args: { transport: null } };
export const Bulgarian: Story = { args: { transport: updatesTransport(updateSamples.available), locale: 'bg' } };
