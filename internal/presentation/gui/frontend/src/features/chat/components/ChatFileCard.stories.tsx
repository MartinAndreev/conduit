import type { Meta, StoryObj } from '@storybook/react';
import { useMemo, type ReactNode } from 'react';
import { PluginWorkbench } from '@/features/plugins';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { LinkActionsProvider } from '@/shared/lib/linkActions';
import { createFakePanelTransport, panelsPlugin } from '@/shared/test/fake-panels';
import { AttachmentList } from './AttachmentList';
import { ChatMarkdown } from './ChatMarkdown';

const message = 'The part is ready.\n\n::conduit-file{path="parts/gear.stl" title="Gear" kind="model3d"}\n\nIt has 24 teeth.';

function Example({ plugins, file, children }: { plugins: PluginRuntimeSnapshotDTO[]; file?: string | Error; children?: ReactNode }) {
  const { transport } = useMemo(() => createFakePanelTransport({ file: file ?? btoa('solid gear') }), [file]);
  const attachment = {
    id: 'a1',
    conversation_id: 'c1',
    file_name: 'gear.stl',
    media_type: 'model/stl',
    kind: 'file' as const,
    size_bytes: 20480,
    created_at: '2026-12-28T00:00:00Z',
  };
  return (
    <LinkActionsProvider value={{ workspaceRoots: ['/repo'], onOpenFileInEditor: () => {} }}>
      <PluginWorkbench plugins={plugins} transport={transport} locale="en" projectId="p1" maxOpen={3} onOpenSettings={() => {}}>
        <div className="max-w-3xl space-y-3 p-4">
          <ChatMarkdown content={message} transport={transport} />
          <AttachmentList attachments={[attachment]} transport={transport} />
          {children}
        </div>
      </PluginWorkbench>
    </LinkActionsProvider>
  );
}

const meta: Meta<typeof Example> = { title: 'Chat / File cards', component: Example, args: { plugins: [panelsPlugin] } };
export default meta;
type Story = StoryObj<typeof Example>;

export const InAPluginViewer: Story = {};
export const Refused: Story = { args: { file: new Error('The file is over the limit of 16 MB.') } };
export const NoPlugin: Story = { args: { plugins: [] } };
export const PluginTurnedOff: Story = {
  args: { plugins: [{ ...panelsPlugin, enabled: false }] },
};
