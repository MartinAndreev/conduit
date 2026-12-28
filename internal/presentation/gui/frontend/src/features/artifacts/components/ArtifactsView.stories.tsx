import type { Meta, StoryObj } from '@storybook/react';
import { ArtifactsView } from './ArtifactsView';
import { mockArtifacts } from '@/shared/test/mock-data';

const meta: Meta<typeof ArtifactsView> = {
  title: 'Workbench / ArtifactsView',
  component: ArtifactsView,
  tags: ['autodocs'],
  args: {
    artifacts: mockArtifacts,
    onRefresh: () => {},
    onShareFile: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof ArtifactsView>;

export const SharedArtifactsGallery: Story = {
  render: (args) => (
    <div className="h-[720px]">
      <ArtifactsView {...args} />
    </div>
  ),
};

export const EmptyState: Story = {
  args: { artifacts: [] },
  render: (args) => (
    <div className="h-[720px]">
      <ArtifactsView {...args} />
    </div>
  ),
};
