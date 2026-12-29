import type { Meta, StoryObj } from '@storybook/react';
import { installProblem } from '../model/installer';
import { PluginProblemNote } from './PluginProblemNote';

const meta: Meta<typeof PluginProblemNote> = { title: 'Plugins / PluginProblemNote', component: PluginProblemNote };

export default meta;
type Story = StoryObj<typeof PluginProblemNote>;

export const PrivateRepository: Story = {
  args: { problem: installProblem('en', 'no_access', 'fatal: Authentication failed'), onDismiss: () => {} },
};
export const NotAPlugin: Story = { args: { problem: installProblem('en', 'no_manifest', '') } };
export const Bulgarian: Story = {
  args: { problem: installProblem('bg', 'needs_newer_conduit', 'the plugin needs Conduit 9.0.0, this is 0.1.0') },
};
