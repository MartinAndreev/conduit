import type { Meta, StoryObj } from '@storybook/react';
import { runningDatabasePlugin, sampleConnections } from '../model/samples';
import { PluginConnectionDialog } from './PluginConnectionDialog';

const meta: Meta<typeof PluginConnectionDialog> = {
  title: 'Plugins / PluginConnectionDialog',
  component: PluginConnectionDialog,
  args: {
    pluginName: 'Database',
    spec: runningDatabasePlugin.manifest.backend!.connections!,
    connection: null,
    draft: { name: '', values: { host: '', port: '5432', ssl_mode: '', pooled: false }, secrets: {} },
    problems: {},
    locale: 'en',
    dispatch: () => {},
    onSave: () => {},
    onClose: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof PluginConnectionDialog>;

export const New: Story = {};
export const WithProblems: Story = { args: { problems: { '': 'missing', host: 'missing', password: 'short' } } };
export const EditOneThatWrites: Story = {
  args: {
    connection: sampleConnections[0],
    draft: {
      name: 'Staging',
      values: { host: 'staging.example.com', port: '5433', ssl_mode: 'require', pooled: true },
      secrets: { client_key: '' },
    },
    error: 'the keychain did not answer',
  },
};
