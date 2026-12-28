import type { Meta, StoryObj } from '@storybook/react';
import { linkedDatabasePlugin } from '../model/samples';
import { PluginBuildProblems, PluginDevelopmentLogs } from './PluginDevelopmentLogs';

const development = linkedDatabasePlugin.development!;
const meta: Meta<typeof PluginDevelopmentLogs> = {
  title: 'Plugins / PluginDevelopmentLogs',
  component: PluginDevelopmentLogs,
  args: { development, locale: 'en' },
};

export default meta;
type Story = StoryObj<typeof PluginDevelopmentLogs>;

export const WithOutput: Story = { args: { output: ['listening', 'GET tables 12 ms'] } };
export const NoOutput: Story = {};
export const Mistakes: Story = { render: () => <PluginBuildProblems problems={development.problems} locale="en" /> };
