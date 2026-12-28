import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { mockBots } from '@/shared/test/mock-data';
import type { AddressingChoice } from '../model/addressing';
import { AddressingFields } from './AddressingFields';

const meta: Meta<typeof AddressingFields> = {
  title: 'Chat / AddressingFields',
  component: AddressingFields,
  args: { bots: mockBots, value: { mode: 'all', botId: '' } },
  render: function Render(args) {
    const [value, setValue] = useState<AddressingChoice>(args.value);
    return (
      <div className="w-80">
        <AddressingFields {...args} value={value} onChange={setValue} />
      </div>
    );
  },
};

export default meta;
type Story = StoryObj<typeof AddressingFields>;

export const All: Story = {};
export const DefaultBot: Story = { args: { value: { mode: 'default_bot', botId: mockBots[0].id } } };
export const MissingBot: Story = { args: { value: { mode: 'default_bot', botId: 'retired' } } };
export const Bulgarian: Story = { args: { locale: 'bg', value: { mode: 'explicit_only', botId: '' } } };
