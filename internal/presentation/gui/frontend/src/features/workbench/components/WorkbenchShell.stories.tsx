import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createFakePanelTransport, panelsPlugin } from '@/shared/test/fake-panels';
import { WorkbenchShell } from './WorkbenchShell';
import {
  mockApprovals,
  mockArtifacts,
  mockAutomationRuns,
  mockAutomations,
  mockBotMemory,
  mockBotMemoryRevisions,
  mockBots,
  mockChanges,
  mockCrossLinks,
  mockExternalTasks,
  mockFileContent,
  mockFileDiff,
  mockFileTree,
  mockGroups,
  mockHandovers,
  mockMessages,
  mockNotes,
  mockNotifications,
  mockPRs,
  mockProjectMemory,
  mockProjects,
  mockQuota,
  mockRegistrySkills,
  mockSkills,
  mockSlashCommands,
  mockStartupState,
  mockThreads,
  mockTodos,
  mockVerifications,
  mockWorktrees,
} from '@/shared/test/mock-data';

const storyQueryClient = new QueryClient();

const meta: Meta<typeof WorkbenchShell> = {
  title: 'Workbench / Full 4-Zone Shell',
  component: WorkbenchShell,
  tags: ['autodocs'],
  decorators: [
    (Story) => (
      <QueryClientProvider client={storyQueryClient}>
        <Story />
      </QueryClientProvider>
    ),
  ],
  args: {
    locale: 'en',
    wsState: 'connected',
    wsCursor: 42,
    health: {
      instance_id: 'daemon_demo',
      pid: 41200,
      state: 'running',
      head_cursor: 42,
      started_at: new Date().toISOString(),
      uptime_ms: 90000,
    },
    startup: mockStartupState,
    railSection: 'workspace',
    projects: mockProjects,
    threadsByProject: mockThreads,
    worktreesByProject: mockWorktrees,
    prsByProject: { proj_conduit: mockPRs },
    bots: mockBots,
    groups: mockGroups,
    skills: mockSkills,
    activeSelection: { kind: 'thread', projectId: 'proj_conduit', threadId: 'thr_con9', worktreeId: 'wt_int_1' },
    chatMode: 'group',
    messages: mockMessages,
    botHomeMessages: [mockMessages[0], mockMessages[1]],
    slashCommands: mockSlashCommands,
    threadSettings: null,
    approvals: mockApprovals,
    notifications: mockNotifications,
    botMemoryDoc: mockBotMemory,
    botMemoryRevisions: mockBotMemoryRevisions,
    botMemoryScope: 'global',
    fileTree: mockFileTree,
    selectedFilePath: 'internal/daemon/httpapi/validation.go',
    fileContent: mockFileContent,
    changes: mockChanges,
    selectedDiffPath: 'internal/daemon/httpapi/server.go',
    fileDiff: mockFileDiff,
    editorViewMode: 'diff',
    todos: mockTodos,
    handovers: mockHandovers,
    memoryRecords: mockProjectMemory,
    notes: mockNotes,
    verifications: mockVerifications,
    crossLinks: mockCrossLinks,
    quota: mockQuota,
    quotaWindow: 'day',
    externalTasks: mockExternalTasks,
    automations: mockAutomations,
    automationRuns: mockAutomationRuns,
    artifacts: mockArtifacts,
    registrySkills: mockRegistrySkills,
    onChangeLocale: () => {},
    onSelectRailSection: () => {},
    onSelectThread: () => {},
    onSelectBot: () => {},
    onSelectChatMode: () => {},
    onSendMessage: () => {},
    onApproveCard: () => {},
    onDismissCard: () => {},
    onMarkNotificationRead: () => {},
    onDismissNotification: () => {},
    onChangeBotMemoryScope: () => {},
    onSelectFile: () => {},
    onSelectDiffFile: () => {},
    onChangeEditorViewMode: () => {},
    onChangeQuotaWindow: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof WorkbenchShell>;

export const WorkspaceGroupChat: Story = {};

export const SplitChatAndLiveDiff: Story = {
  args: {
    initialSplitView: true,
    initialInspectorTab: 'changes',
    editorViewMode: 'diff',
  },
};

export const BotHomeSoulAndMemory: Story = {
  args: {
    activeSelection: { kind: 'bot', botId: 'backend' },
    initialBotSubTab: 'profile',
  },
};

export const BotSettingsKyle: Story = {
  args: {
    activeSelection: { kind: 'bot', botId: 'kyle' },
    initialBotSubTab: 'settings',
  },
};

export const BotsDirectoryAndDefaultToggles: Story = {
  args: {
    activeSelection: { kind: 'bots_directory' },
  },
};

export const TasksLinearIssues: Story = {
  args: {
    railSection: 'kanban',
    initialTasksProvider: 'linear',
    initialTasksViewMode: 'list',
  },
};

export const TasksUnifiedKanbanBoard: Story = {
  args: {
    railSection: 'kanban',
    initialTasksProvider: 'local',
    initialTasksViewMode: 'board',
  },
};

export const AutomationsCreateModal: Story = {
  args: {
    railSection: 'automations',
    initialShowCreateAutomation: true,
  },
};

export const SkillsCatalogAndRegistry: Story = {
  args: {
    railSection: 'skills',
  },
};

export const ArtifactsGallery: Story = {
  args: {
    railSection: 'artifacts',
  },
};

export const ArtifactsEmptyState: Story = {
  args: {
    railSection: 'artifacts',
    artifacts: [],
  },
};

export const NotificationsAndApprovals: Story = {
  args: {
    railSection: 'notifications',
  },
};

export const CompactWindowCollapsedInspector: Story = {
  args: {
    initialInspectorOpen: false,
    initialSidebarOpen: true,
  },
  parameters: {
    viewport: { defaultViewport: 'narrowWindow' },
  },
};

export const PluginPanels: Story = {
  args: {
    daemonTransport: createFakePanelTransport({ plugins: [panelsPlugin], file: btoa('solid gear') }).transport,
    initialCenterTab: 'plugin:acme.database/database',
    initialInspectorTab: 'plugin:acme.database/actions',
  },
};

export const FileInAPluginViewer: Story = {
  args: {
    ...PluginPanels.args,
    initialCenterTab: 'editor',
    initialInspectorTab: 'files',
    editorViewMode: 'file',
    fileContent: {
      path: 'parts/gear.stl',
      name: 'gear.stl',
      language: '',
      preview: 'binary',
      reason: 'binary file',
      size_bytes: 20480,
      line_count: 0,
      mod_time: '2026-12-28T00:00:00Z',
    },
    selectedFilePath: 'parts/gear.stl',
    openFileTabs: ['parts/gear.stl'],
  },
};
