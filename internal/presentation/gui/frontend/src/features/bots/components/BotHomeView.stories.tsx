import type { Meta, StoryObj } from '@storybook/react';
import { BotHomeView } from './BotHomeView';
import {
  mockBotMemory,
  mockBotMemoryRevisions,
  mockBots,
  mockMessages,
  mockProjects,
  mockSkills,
  mockSlashCommands,
} from '@/shared/test/mock-data';

const meta: Meta<typeof BotHomeView> = {
  title: 'Workbench / BotHomeView',
  component: BotHomeView,
  tags: ['autodocs'],
  args: {
    bot: mockBots[4],
    allBots: mockBots,
    projects: mockProjects,
    messages: [mockMessages[0], mockMessages[1]],
    slashCommands: mockSlashCommands,
    memoryDoc: mockBotMemory,
    memoryRevisions: mockBotMemoryRevisions,
    memoryScope: 'global',
    skills: mockSkills,
    locale: 'en',
    onChangeMemoryScope: () => {},
    onSendMessage: () => {},
    onSaveSoul: () => {},
    onSaveMemory: () => {},
    onRollbackMemory: () => {},
    onSaveBotProfile: () => {},
    onDeleteOrResetBot: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof BotHomeView>;

export const OrcaStyleSettings: Story = {
  args: { initialSubTab: 'settings' },
  render: (args) => (
    <div className="h-[780px]">
      <BotHomeView {...args} />
    </div>
  ),
};

export const SoulMemorySkills: Story = {
  args: { initialSubTab: 'profile' },
  render: (args) => (
    <div className="h-[680px]">
      <BotHomeView {...args} />
    </div>
  ),
};

export const GlobalHomeChat: Story = {
  args: { initialSubTab: 'home_chat' },
  render: (args) => (
    <div className="h-[680px]">
      <BotHomeView {...args} />
    </div>
  ),
};
