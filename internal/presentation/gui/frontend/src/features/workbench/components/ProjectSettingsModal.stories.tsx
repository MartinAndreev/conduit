import type { Meta, StoryObj } from '@storybook/react';
import { ProjectSettingsModal } from './ProjectSettingsModal';
import { mockBots, mockProjects } from '@/shared/test/mock-data';

const meta: Meta<typeof ProjectSettingsModal> = {
  title: 'Workbench/ProjectSettingsModal',
  component: ProjectSettingsModal,
  args: {
    open: true,
    entry: mockProjects[0],
    bots: mockBots,
    onClose: () => {},
    onLoadSettings: async (projectId: string) => ({
      project_id: projectId,
      display_name: mockProjects[0]?.project.name ?? 'conduit-go',
      default_base_branch: 'feature/go-migration',
      setup_command: 'pnpm install',
      pm_mappings: [
        { provider: 'linear', team: 'CON', project_key: 'Go Rewrite' },
      ],
    }),
    onSave: async () => {},
  },
};

export default meta;
type Story = StoryObj<typeof ProjectSettingsModal>;

export const Default: Story = {};
