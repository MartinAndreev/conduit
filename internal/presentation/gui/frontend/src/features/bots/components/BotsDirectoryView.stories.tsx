import type { Meta, StoryObj } from '@storybook/react';
import { BotsDirectoryView } from './BotsDirectoryView';
import { mockBots } from '@/shared/test/mock-data';

const meta: Meta<typeof BotsDirectoryView> = {
  title: 'Workbench / BotsDirectoryView',
  component: BotsDirectoryView,
  tags: ['autodocs'],
  args: {
    bots: mockBots,
    onToggleBotEnabled: () => {},
    onToggleAllBuiltins: () => {},
    onOpenBotSettings: () => {},
    onOpenBotChat: () => {},
    onCreateBot: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof BotsDirectoryView>;

export const AllBotsAndDefaultToggles: Story = {
  render: (args) => (
    <div className="h-[720px]">
      <BotsDirectoryView {...args} />
    </div>
  ),
};

export const CreateBotFormOpen: Story = {
  args: { initialShowCreate: true },
  render: (args) => (
    <div className="h-[720px]">
      <BotsDirectoryView {...args} />
    </div>
  ),
};
