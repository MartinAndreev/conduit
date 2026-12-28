import type { Meta, StoryObj } from '@storybook/react';
import { TasksIntegrationsView } from './TasksIntegrationsView';
import { mockExternalTasks } from '@/shared/test/mock-data';

const meta: Meta<typeof TasksIntegrationsView> = {
  title: 'Workbench / TasksIntegrationsView',
  component: TasksIntegrationsView,
  tags: ['autodocs'],
  args: {
    tasks: mockExternalTasks,
    onOpenTaskWorkspace: () => {},
    onCreateTask: () => {},
    onRefresh: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof TasksIntegrationsView>;

export const LinearIssuesTable: Story = {
  args: {
    initialProvider: 'linear',
    initialViewMode: 'list',
  },
  render: (args) => (
    <div className="h-[720px]">
      <TasksIntegrationsView {...args} />
    </div>
  ),
};

export const GitHubIssuesAndPRs: Story = {
  args: {
    initialProvider: 'github',
    initialViewMode: 'list',
  },
  render: (args) => (
    <div className="h-[720px]">
      <TasksIntegrationsView {...args} />
    </div>
  ),
};

export const JiraIssuesTable: Story = {
  args: {
    initialProvider: 'jira',
    initialViewMode: 'list',
  },
  render: (args) => (
    <div className="h-[720px]">
      <TasksIntegrationsView {...args} />
    </div>
  ),
};

export const UnifiedKanbanBoard: Story = {
  args: {
    initialProvider: 'local',
    initialViewMode: 'board',
    initialGrouping: 'unified',
  },
  render: (args) => (
    <div className="h-[720px]">
      <TasksIntegrationsView {...args} />
    </div>
  ),
};

export const GroupedByProjectSwimlanes: Story = {
  args: {
    initialProvider: 'local',
    initialViewMode: 'board',
    initialGrouping: 'project',
  },
  render: (args) => (
    <div className="h-[720px]">
      <TasksIntegrationsView {...args} />
    </div>
  ),
};
