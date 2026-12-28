import type { Meta, StoryObj } from '@storybook/react';
import { AutomationsView } from './AutomationsView';
import { mockAutomationRuns, mockAutomations } from '@/shared/test/mock-data';

const meta: Meta<typeof AutomationsView> = {
  title: 'Workbench / AutomationsView',
  component: AutomationsView,
  tags: ['autodocs'],
  args: {
    automations: mockAutomations,
    runs: mockAutomationRuns,
    onToggleAutomation: () => {},
    onCreateAutomation: () => {},
    onRunNow: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof AutomationsView>;

export const CreateAutomationModal: Story = {
  args: { initialShowCreateModal: true },
  render: (args) => (
    <div className="h-[800px]">
      <AutomationsView {...args} />
    </div>
  ),
};

export const AutomationsList: Story = {
  args: { initialShowCreateModal: false },
  render: (args) => (
    <div className="h-[720px]">
      <AutomationsView {...args} />
    </div>
  ),
};
