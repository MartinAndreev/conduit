import type { Meta, StoryObj } from '@storybook/react';
import { databaseUpdateCheck, gitDatabasePlugin, waitingDatabasePlugin } from '../model/samples';
import { PluginUpdateNote } from './PluginUpdateNote';

const noop = () => {};
const meta: Meta<typeof PluginUpdateNote> = {
  title: 'Plugins / PluginUpdateNote',
  component: PluginUpdateNote,
  args: { plugin: gitDatabasePlugin, locale: 'en', onUpdate: noop, onReview: noop, onDiscard: noop },
};

export default meta;
type Story = StoryObj<typeof PluginUpdateNote>;

export const Available: Story = { args: { check: databaseUpdateCheck } };
export const TagMoved: Story = {
  args: { check: { ...databaseUpdateCheck, latest: { commit: 'f'.repeat(40), tag: 'v1.1.0' }, tag_moved: true } },
};
export const WaitsForApproval: Story = { args: { plugin: waitingDatabasePlugin } };
export const CheckFailed: Story = {
  args: { check: { ...databaseUpdateCheck, state: 'failed', code: 'locally_changed', latest: undefined } },
};
export const Bulgarian: Story = { args: { plugin: waitingDatabasePlugin, locale: 'bg' } };
