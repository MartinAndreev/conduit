import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import type { PluginConnectionDTO } from '@/shared/api/types';
import { runningDatabasePlugin, sampleConnections } from '../model/samples';
import { PluginConnections } from './PluginConnections';

const daemonWith = (connections: PluginConnectionDTO[]) =>
  ({ request: async () => ({ connections }) }) as unknown as DaemonTransport;

const meta: Meta<typeof PluginConnections> = {
  title: 'Plugins / PluginConnections',
  component: PluginConnections,
  args: { plugin: runningDatabasePlugin, spec: runningDatabasePlugin.manifest.backend!.connections!, locale: 'en' },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <div className="max-w-xl p-6 text-[11px]">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof PluginConnections>;

export const OneCanWrite: Story = { args: { transport: daemonWith(sampleConnections) } };
export const Bulgarian: Story = { args: { transport: daemonWith(sampleConnections), locale: 'bg' } };
export const Empty: Story = { args: { transport: daemonWith([]) } };
