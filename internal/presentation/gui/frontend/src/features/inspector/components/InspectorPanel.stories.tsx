import type { Meta, StoryObj } from '@storybook/react';
import { InspectorPanel } from './InspectorPanel';
import {
  mockChanges,
  mockCrossLinks,
  mockFileTree,
  mockHandovers,
  mockNotes,
  mockPRs,
  mockProjectMemory,
  mockTodos,
  mockVerifications,
} from '@/shared/test/mock-data';

const meta: Meta<typeof InspectorPanel> = {
  title: 'Workbench / InspectorPanel',
  component: InspectorPanel,
  tags: ['autodocs'],
  args: {
    activeTab: 'files',
    fileTree: mockFileTree,
    selectedFilePath: 'internal/daemon/httpapi/validation.go',
    changes: mockChanges,
    selectedDiffPath: 'internal/daemon/httpapi/server.go',
    todos: mockTodos,
    handovers: mockHandovers,
    memoryRecords: mockProjectMemory,
    notes: mockNotes,
    pullRequests: mockPRs,
    verifications: mockVerifications,
    crossLinks: mockCrossLinks,
    locale: 'en',
    onSelectTab: () => {},
    onSelectFile: () => {},
    onSelectDiffFile: () => {},
    onCreateTodo: () => {},
    onToggleTodo: () => {},
    onDeleteTodo: () => {},
    onCreateNote: () => {},
    onUpdateNote: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof InspectorPanel>;

export const FilesTab: Story = {
  args: { activeTab: 'files' },
  render: (args) => (
    <div className="h-[680px] flex justify-end">
      <InspectorPanel {...args} />
    </div>
  ),
};

export const ChangesTab: Story = {
  args: { activeTab: 'changes' },
  render: (args) => (
    <div className="h-[680px] flex justify-end">
      <InspectorPanel {...args} />
    </div>
  ),
};

export const TodoAndMemoryTab: Story = {
  args: { activeTab: 'todo' },
  render: (args) => (
    <div className="h-[680px] flex justify-end">
      <InspectorPanel {...args} />
    </div>
  ),
};

export const NotesTab: Story = {
  args: { activeTab: 'notes' },
  render: (args) => (
    <div className="h-[680px] flex justify-end">
      <InspectorPanel {...args} />
    </div>
  ),
};

export const PRAndStoryTab: Story = {
  args: { activeTab: 'pr' },
  render: (args) => (
    <div className="h-[680px] flex justify-end">
      <InspectorPanel {...args} />
    </div>
  ),
};
