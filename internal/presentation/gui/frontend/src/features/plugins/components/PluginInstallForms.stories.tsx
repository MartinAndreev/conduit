import type { Meta, StoryObj } from '@storybook/react';
import { PluginAddressForm, PluginFolderForm } from './PluginInstallForms';

const noop = () => {};
const meta: Meta<typeof PluginAddressForm> = {
  title: 'Plugins / PluginInstallForms',
  component: PluginAddressForm,
  args: { locale: 'en', address: '', version: '', onEdit: noop, onSubmit: noop, onClose: noop },
};

export default meta;
type Story = StoryObj<typeof PluginAddressForm>;

export const Address: Story = {};
export const Fetching: Story = { args: { address: 'https://github.com/acme/tool', pending: true } };
export const Bulgarian: Story = { args: { locale: 'bg' } };
export const Folder: Story = {
  render: () => (
    <PluginFolderForm locale="en" folder="/home/me/work/tool" onEdit={noop} onBrowse={noop} onSubmit={noop} onClose={noop} />
  ),
};
