import type { Meta, StoryObj } from '@storybook/react';
import { databasePlugin, listeningPlugin, mcpServerPlugin } from '../model/samples';
import { PluginAccessSummary } from './PluginAccessSummary';

const meta: Meta<typeof PluginAccessSummary> = {
  title: 'Plugins / PluginAccessSummary',
  component: PluginAccessSummary,
};

export default meta;
type Story = StoryObj<typeof PluginAccessSummary>;

export const Everything: Story = { args: { access: databasePlugin.access, locale: 'en' } };
export const ContentOnly: Story = {
  args: {
    access: {
      level: 'data',
      languages: [{ id: 'zig', name: 'Zig', grammar: 'zig.json', scope_name: 'source.zig', extensions: ['.zig'] }],
    },
    locale: 'en',
  },
};
export const McpServer: Story = {
  args: { access: mcpServerPlugin.access, agentTools: mcpServerPlugin.agent_tools, locale: 'en' },
};
export const Events: Story = { args: { access: listeningPlugin.access, locale: 'en' } };
