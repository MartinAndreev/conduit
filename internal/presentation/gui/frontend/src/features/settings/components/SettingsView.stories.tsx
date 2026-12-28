import type { Meta, StoryObj } from '@storybook/react';
import { SettingsView } from './SettingsView';
import { mockBots, mockProjects, mockQuota, mockSkills, mockStartupState } from '@/shared/test/mock-data';

const meta: Meta<typeof SettingsView> = {
  title: 'Workbench / SettingsView',
  component: SettingsView,
  tags: ['autodocs'],
  args: {
    locale: 'en',
    health: {
      instance_id: 'daemon_01jfb8a9',
      pid: 48210,
      state: 'running',
      head_cursor: 42,
      started_at: new Date().toISOString(),
      uptime_ms: 185000,
    },
    startup: mockStartupState,
    bots: mockBots,
    projects: mockProjects,
    skills: mockSkills,
    quota: mockQuota,
    wsState: 'connected',
    wsCursor: 42,
    onChangeLocale: () => {},
    onReconnectWS: () => {},
    onRefreshQuota: () => {},
    onBackToApp: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof SettingsView>;

export const Default: Story = {
  render: (args) => (
    <div className="h-[680px]">
      <SettingsView {...args} />
    </div>
  ),
};
