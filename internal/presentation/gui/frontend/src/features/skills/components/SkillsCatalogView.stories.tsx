import type { Meta, StoryObj } from '@storybook/react';
import { SkillsCatalogView } from './SkillsCatalogView';
import { mockRegistrySkills } from '@/shared/test/mock-data';

const meta: Meta<typeof SkillsCatalogView> = {
  title: 'Workbench / SkillsCatalogView',
  component: SkillsCatalogView,
  tags: ['autodocs'],
  args: {
    skills: mockRegistrySkills,
    onInstallSkill: () => {},
    onAddRepoSource: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof SkillsCatalogView>;

export const RepoAndRegistryCatalog: Story = {
  render: (args) => (
    <div className="h-[720px]">
      <SkillsCatalogView {...args} />
    </div>
  ),
};
