import type { Meta, StoryObj } from '@storybook/react';
import { FileDiffViewer } from './FileDiffViewer';
import { mockFileContent, mockFileDiff } from '@/shared/test/mock-data';

const meta: Meta<typeof FileDiffViewer> = {
  title: 'Workbench / FileDiffViewer',
  component: FileDiffViewer,
  tags: ['autodocs'],
  args: {
    file: mockFileContent,
    diff: mockFileDiff,
    onChangeMode: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof FileDiffViewer>;

export const LiveGitDiff: Story = {
  args: { mode: 'diff' },
  render: (args) => (
    <div className="h-[520px] max-w-4xl border border-border rounded-lg overflow-hidden mx-auto my-4">
      <FileDiffViewer {...args} />
    </div>
  ),
};

export const FileSourcePreview: Story = {
  args: { mode: 'file' },
  render: (args) => (
    <div className="h-[520px] max-w-4xl border border-border rounded-lg overflow-hidden mx-auto my-4">
      <FileDiffViewer {...args} />
    </div>
  ),
};
