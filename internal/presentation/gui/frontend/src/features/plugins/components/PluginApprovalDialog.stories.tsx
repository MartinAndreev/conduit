import type { Meta, StoryObj } from '@storybook/react';
import { reviewOf } from '../model/installer';
import {
  changedDatabasePlugin,
  databasePlugin,
  linkedPackagePlugin,
  movedTagDatabasePlugin,
  stagedDatabase,
  stagedGrammar,
} from '../model/samples';
import { PluginApprovalDialog } from './PluginApprovalDialog';

const meta: Meta<typeof PluginApprovalDialog> = {
  title: 'Plugins / PluginApprovalDialog',
  component: PluginApprovalDialog,
  args: { locale: 'en', onApprove: () => {}, onClose: () => {} },
};

export default meta;
type Story = StoryObj<typeof PluginApprovalDialog>;

export const FirstTime: Story = { args: { plugin: databasePlugin } };
export const AfterAChange: Story = { args: { plugin: changedDatabasePlugin } };
export const ChangedWhileOpen: Story = { args: { plugin: changedDatabasePlugin, filesChanged: true } };
export const Bulgarian: Story = { args: { plugin: changedDatabasePlugin, locale: 'bg' } };
export const InstallFromGit: Story = { args: { plugin: reviewOf(stagedDatabase.preview), installing: true } };
export const MovedTag: Story = { args: { plugin: movedTagDatabasePlugin } };
export const DevelopmentFolder: Story = { args: { plugin: linkedPackagePlugin } };
export const InstallContentOnly: Story = { args: { plugin: reviewOf(stagedGrammar.preview), installing: true } };
