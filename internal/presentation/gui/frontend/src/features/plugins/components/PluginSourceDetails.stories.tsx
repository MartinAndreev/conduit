import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { gitDatabasePlugin, linkedDatabasePlugin } from '../model/samples';
import { PluginSourceDetails } from './PluginSourceDetails';

const meta: Meta<typeof PluginSourceDetails> = {
  title: 'Plugins / PluginSourceDetails',
  component: PluginSourceDetails,
  args: { transport: null, locale: 'en', onRemove: () => {} },
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <div className="max-w-2xl space-y-2 p-6 text-[11px]">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof PluginSourceDetails>;

export const FromGit: Story = { args: { plugin: gitDatabasePlugin } };
export const LinkedFolder: Story = { args: { plugin: linkedDatabasePlugin } };
