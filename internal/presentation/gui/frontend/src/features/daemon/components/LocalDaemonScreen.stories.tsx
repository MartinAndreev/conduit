import type { Meta, StoryObj } from '@storybook/react';
import { daemonSamples } from '../model/localDaemon';
import { LocalDaemonScreen } from './LocalDaemonScreen';

const nothing = () => {};
const meta: Meta<typeof LocalDaemonScreen> = {
  title: 'Features / Daemon / LocalDaemonScreen',
  component: LocalDaemonScreen,
  args: { locale: 'en', onStart: nothing, onRestart: nothing, onOpenAnyway: nothing },
};

export default meta;
type Story = StoryObj<typeof LocalDaemonScreen>;

export const Starting: Story = { args: { screen: 'starting', status: daemonSamples.starting } };
export const AnotherVersion: Story = { args: { screen: 'outdated', status: daemonSamples.outdated } };
export const NothingRuns: Story = { args: { screen: 'outdated', status: daemonSamples.idle } };
export const WorkUnknown: Story = { args: { screen: 'outdated', status: daemonSamples.outdatedWithoutWork } };
export const NewerService: Story = { args: { screen: 'newer', status: daemonSamples.newer } };
export const NotStarted: Story = { args: { screen: 'failed', status: daemonSamples.failed } };
export const ProgramMissing: Story = { args: { screen: 'failed', status: daemonSamples.noProgram } };
export const Bulgarian: Story = { args: { screen: 'outdated', status: daemonSamples.outdated, locale: 'bg' } };
