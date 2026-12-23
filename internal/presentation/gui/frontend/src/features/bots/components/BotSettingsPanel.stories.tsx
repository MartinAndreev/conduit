import type { Meta, StoryObj } from '@storybook/react';
import { BotSettingsPanel } from './BotSettingsPanel';
import { mockBots, mockProjects, mockSkills } from '@/shared/test/mock-data';

const meta: Meta<typeof BotSettingsPanel> = {
  title: 'Workbench / BotSettingsPanel',
  component: BotSettingsPanel,
  tags: ['autodocs'],
  args: {
    bot: mockBots[4], // Kyle (custom bot with avatar photo & full Orca settings)
    projects: mockProjects,
    skills: mockSkills,
    onSave: () => {},
    onDeleteOrReset: () => {},
    onOpenSoulMemory: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof BotSettingsPanel>;

export const CustomBotKyle: Story = {
  render: (args) => (
    <div className="h-[820px]">
      <BotSettingsPanel {...args} />
    </div>
  ),
};

export const BuiltinBotOverride: Story = {
  args: {
    bot: mockBots[1], // Backend Go (builtin with user override)
  },
  render: (args) => (
    <div className="h-[820px]">
      <BotSettingsPanel {...args} />
    </div>
  ),
};
