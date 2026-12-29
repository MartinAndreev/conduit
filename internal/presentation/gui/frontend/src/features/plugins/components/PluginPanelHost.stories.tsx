import type { Meta, StoryObj } from '@storybook/react';
import { useMemo } from 'react';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { createFakePanelTransport, panelsPlugin } from '@/shared/test/fake-panels';
import { changedDatabasePlugin } from '../model/samples';
import { PluginPanelHost } from './PluginPanelHost';

interface Args {
  plugin: PluginRuntimeSnapshotDTO;
  /** A scene of the example frame. */
  panel: string;
  openError?: Error;
}

function Example({ plugin, panel, openError }: Args) {
  const { transport } = useMemo(() => createFakePanelTransport({ openError }), [openError]);
  return (
    <div className="h-[560px] w-full max-w-4xl">
      <PluginPanelHost
        transport={transport}
        plugin={plugin}
        target={{ kind: 'panel', id: panel, title: 'Tables' }}
        projectId="p1"
        locale="en"
        visible
        onOpenSettings={() => {}}
        onCompose={(text) => console.info('compose', text)}
      />
    </div>
  );
}

const meta: Meta<typeof Example> = {
  title: 'Plugins / Panel',
  component: Example,
  args: { plugin: panelsPlugin, panel: 'database' },
};
export default meta;
type Story = StoryObj<typeof Example>;

export const Components: Story = {};
export const OwnPage: Story = { args: { panel: 'cube' } };
/** Asks for things that Conduit does: the message box, links, notices, questions. It also breaks and hangs. */
export const Actions: Story = { args: { panel: 'actions' } };
export const Loading: Story = { args: { panel: 'silent' } };
export const ErrorAtTheStart: Story = { args: { panel: 'fails' } };
export const Refused: Story = { args: { openError: new Error('The project has no folder.') } };
export const TurnedOff: Story = { args: { plugin: { ...panelsPlugin, enabled: false } } };
export const WaitsForApproval: Story = { args: { plugin: changedDatabasePlugin } };
