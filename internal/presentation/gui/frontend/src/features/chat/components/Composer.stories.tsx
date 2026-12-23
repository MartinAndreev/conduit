import type { Meta, StoryObj } from '@storybook/react';
import { Composer } from './Composer';
import { mockBots, mockGroups, mockSlashCommands } from '@/shared/test/mock-data';

const meta: Meta<typeof Composer> = {
  title: 'Workbench / Composer',
  component: Composer,
  tags: ['autodocs'],
  args: {
    bots: mockBots,
    groups: mockGroups,
    slashCommands: mockSlashCommands,
    locale: 'en',
    onSend: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof Composer>;

export const Default: Story = {
  render: (args) => (
    <div className="pt-56 max-w-2xl mx-auto">
      <Composer {...args} />
    </div>
  ),
};

export const MentionAutocompleteOpen: Story = {
  args: {
    initialValue: 'Please audit the CQRS controller diff @',
  },
  render: (args) => (
    <div className="pt-60 max-w-2xl mx-auto">
      <Composer {...args} />
    </div>
  ),
};

export const SlashPaletteOpen: Story = {
  args: {
    initialValue: '/',
    attachments: [{ id: 'a1', fileName: 'diff-screenshot.png', mediaType: 'image/png', sizeBytes: 94210 }],
  },
  render: (args) => (
    <div className="pt-64 max-w-2xl mx-auto">
      <Composer {...args} />
    </div>
  ),
};
