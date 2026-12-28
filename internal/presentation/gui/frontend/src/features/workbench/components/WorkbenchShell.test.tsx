import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { daemonKeys } from '@/shared/api/keys';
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

function renderShell(overrides: Partial<React.ComponentProps<typeof WorkbenchShell>> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={qc}>
    <TooltipProvider>
      <WorkbenchShell
        locale="en"
        onChangeLocale={vi.fn()}
        wsState="connected"
        wsCursor={12}
        health={null}
        startup={mockStartupState}
        railSection="workspace"
        onSelectRailSection={vi.fn()}
        projects={mockProjects}
        threadsByProject={mockThreads}
        worktreesByProject={mockWorktrees}
        prsByProject={{ proj_conduit: mockPRs }}
        bots={mockBots}
        groups={mockGroups}
        skills={mockSkills}
        activeSelection={{ kind: 'thread', projectId: 'proj_conduit', threadId: 'thr_con9', worktreeId: 'wt_int_1' }}
        onSelectThread={vi.fn()}
        onSelectBot={vi.fn()}
        chatMode="group"
        onSelectChatMode={vi.fn()}
        messages={mockMessages}
        slashCommands={mockSlashCommands}
        threadSettings={null}
        onSendMessage={vi.fn()}
        approvals={mockApprovals}
        notifications={mockNotifications}
        onApproveCard={vi.fn()}
        onDismissCard={vi.fn()}
        onMarkNotificationRead={vi.fn()}
        onDismissNotification={vi.fn()}
        botMemoryDoc={mockBotMemory}
        botMemoryRevisions={mockBotMemoryRevisions}
        botMemoryScope="global"
        onChangeBotMemoryScope={vi.fn()}
        fileTree={mockFileTree}
        fileContent={mockFileContent}
        onSelectFile={vi.fn()}
        changes={mockChanges}
        fileDiff={mockFileDiff}
        onSelectDiffFile={vi.fn()}
        editorViewMode="diff"
        onChangeEditorViewMode={vi.fn()}
        todos={mockTodos}
        handovers={mockHandovers}
        memoryRecords={mockProjectMemory}
        notes={mockNotes}
        verifications={mockVerifications}
        crossLinks={mockCrossLinks}
        quota={mockQuota}
        quotaWindow="day"
        onChangeQuotaWindow={vi.fn()}
        {...overrides}
      />
    </TooltipProvider>
    </QueryClientProvider>,
  );
  return { ...view, client: qc };
}

describe('WorkbenchShell 4-zone & responsive layout', () => {
  it('renders all 4 zones, toggles Split View, and collapses sidebar/inspector on narrow resize', () => {
    renderShell();

    expect(screen.getByLabelText('Activity Rail')).toBeInTheDocument();
    expect(screen.getByLabelText('Workspace Sidebar')).toBeInTheDocument();
    expect(screen.getByLabelText('Right Inspector')).toBeInTheDocument();
    expect(screen.getByLabelText('Usage status bar')).toBeInTheDocument();

    // Open global Orca-style Usage popover -> renders two-pane dialog
    fireEvent.click(screen.getByRole('button', { name: /used/i }));
    expect(screen.getByRole('dialog', { name: 'Usage across all agents' })).toBeInTheDocument();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(screen.queryByRole('dialog', { name: 'Usage across all agents' })).not.toBeInTheDocument();

    // Switch to Terminal center tab -> renders Shared Worktree Terminal panel, then Notes & Memory, then return to Chat
    const topBar = within(screen.getByRole('banner'));
    fireEvent.click(topBar.getByRole('button', { name: /terminal/i }));
    expect(screen.getByLabelText('Shared Worktree Terminal')).toBeInTheDocument();

    fireEvent.click(topBar.getByRole('button', { name: /^notes$/i }));
    expect(screen.getByPlaceholderText('Search notes...')).toBeInTheDocument();

    fireEvent.click(topBar.getByRole('button', { name: /^memory$/i }));
    expect(screen.getByText(/Project Memory Inspector/i)).toBeInTheDocument();

    fireEvent.click(topBar.getByRole('button', { name: /^browser$/i }));
    expect(screen.getByLabelText('Embedded CDP Browser')).toBeInTheDocument();

    fireEvent.click(topBar.getByRole('button', { name: /chat/i }));

    // Toggle Split View on -> both Chat and Diff/Terminal appear together
    const splitBtn = screen.getByRole('button', { name: /split/i });
    fireEvent.click(splitBtn);
    expect(splitBtn).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('internal/daemon/httpapi/server.go')).toBeInTheDocument();

    // Simulate narrow desktop window resize (< 760px) -> both Inspector & Sidebar auto-collapse
    act(() => {
      Object.defineProperty(window, 'innerWidth', { writable: true, configurable: true, value: 700 });
      window.dispatchEvent(new Event('resize'));
    });
    expect(screen.queryByLabelText('Right Inspector')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Workspace Sidebar')).not.toBeInTheDocument();

    // Re-open sidebar manually
    fireEvent.click(screen.getByLabelText('Toggle sidebar'));
    expect(screen.getByLabelText('Workspace Sidebar')).toBeInTheDocument();
  });

  it('opens @ mention and / slash command popovers in Composer and supports keyboard selection', () => {
    renderShell();
    const textarea = screen.getByPlaceholderText(/message @bot/i);
    fireEvent.change(textarea, { target: { value: 'Check this @' } });
    expect(screen.getByRole('listbox', { name: 'Mention suggestions' })).toBeInTheDocument();

    // ArrowDown moves selection to second candidate, Enter inserts it into textarea.
    fireEvent.keyDown(textarea, { key: 'ArrowDown' });
    fireEvent.keyDown(textarea, { key: 'Enter' });
    expect((textarea as HTMLTextAreaElement).value).toMatch(/^Check this @[a-z0-9_-]+ $/);

    fireEvent.change(textarea, { target: { value: '/com' } });
    expect(screen.getByRole('listbox', { name: 'Slash commands' })).toBeInTheDocument();
    expect(screen.getByText('/compact')).toBeInTheDocument();
    fireEvent.keyDown(textarea, { key: 'Escape' });
    expect(screen.queryByRole('listbox', { name: 'Slash commands' })).not.toBeInTheDocument();
  });

  it('renders Bots Directory with default bot toggles and Orca-style Bot Settings', () => {
    const onToggleBotEnabled = vi.fn();
    const onSaveBotProfile = vi.fn();
    const { unmount } = renderShell({
      activeSelection: { kind: 'bots_directory' },
      onToggleBotEnabled,
    });

    expect(screen.getByText('Default Built-in Bots')).toBeInTheDocument();
    const testerToggle = screen.getByLabelText('Toggle QA Tester');
    fireEvent.click(testerToggle);
    expect(onToggleBotEnabled).toHaveBeenCalledWith('tester', true);
    unmount();

    renderShell({
      activeSelection: { kind: 'bot', botId: 'kyle' },
      initialBotSubTab: 'settings',
      onSaveBotProfile,
    });
    expect(screen.getByLabelText('Bot name')).toHaveValue('Kyle');
    expect(screen.getByText('Mute notifications')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Bot name'), { target: { value: 'Kyle Pro' } });
    fireEvent.click(screen.getAllByRole('button', { name: /save/i })[0]);
    expect(onSaveBotProfile).toHaveBeenCalledWith(
      'kyle',
      expect.objectContaining({ name: 'Kyle Pro', new_id: 'kyle-pro' }),
    );
  });

  it('opens SKILL.md viewer dialog when clicking a skill card in BotHomeView', () => {
    renderShell({
      activeSelection: { kind: 'bot', botId: 'backend' },
      initialBotSubTab: 'profile',
    });
    fireEvent.click(screen.getByText(mockSkills[0].name));
    expect(screen.getByRole('dialog', { name: mockSkills[0].name })).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Close skill viewer'));
    expect(screen.queryByRole('dialog', { name: mockSkills[0].name })).not.toBeInTheDocument();
  });

  it('switches between Linear, GitHub, Jira, and Kanban Board in TasksIntegrationsView', () => {
    renderShell({
      railSection: 'kanban',
      externalTasks: mockExternalTasks,
      initialTasksProvider: 'linear',
    });

    expect(screen.getByText('LINEAR ISSUES')).toBeInTheDocument();
    expect(screen.getByText('CON-9')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'GitHub' }));
    expect(screen.getByText('GITHUB ISSUES & PRS')).toBeInTheDocument();
    expect(screen.getByText('#28')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Jira' }));
    expect(screen.getByText('JIRA ISSUES')).toBeInTheDocument();
    expect(screen.getByText('PLAT-412')).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Kanban board view'));
    expect(screen.getAllByText('In Review').length).toBeGreaterThanOrEqual(1);
  });

  it('renders Automations Create modal, Skills repo catalog install, and Artifacts empty/gallery views', () => {
    const onInstallSkill = vi.fn();
    const { unmount } = renderShell({
      railSection: 'automations',
      automations: mockAutomations,
      automationRuns: mockAutomationRuns,
      initialShowCreateAutomation: true,
    });
    expect(screen.getByText('Create Scheduled Task')).toBeInTheDocument();
    expect(screen.getByDisplayValue('Weekday PR & CI Digest')).toBeInTheDocument();
    unmount();

    const { unmount: unmountSkills } = renderShell({
      railSection: 'skills',
      registrySkills: mockRegistrySkills,
      onInstallSkill,
    });
    expect(screen.getByText('Skills & Repo Registry')).toBeInTheDocument();
    const installButtons = screen.getAllByRole('button', { name: /^install$/i });
    fireEvent.click(installButtons[0]);
    expect(onInstallSkill).toHaveBeenCalled();
    unmountSkills();

    const { unmount: unmountArt } = renderShell({
      railSection: 'artifacts',
      artifacts: mockArtifacts,
    });
    expect(screen.getAllByText('CON-9 Workbench Architecture & CQRS Plan').length).toBeGreaterThanOrEqual(1);
    unmountArt();

    renderShell({
      railSection: 'artifacts',
      artifacts: [],
    });
    expect(screen.getByText('No shared artifacts')).toBeInTheDocument();
  });
});

describe('panels of plugins in the shell', () => {
  it('adds tabs, and keeps a hidden panel running in the same frame', async () => {
    const { transport, requests } = createFakePanelTransport({ plugins: [panelsPlugin] });
    renderShell({ daemonTransport: transport });
    fireEvent.click(await screen.findByRole('button', { name: 'Tables' }));
    const frame = await waitFor(() => {
      const found = document.querySelector('iframe[title="Tables"]');
      expect(found).not.toBeNull();
      return found;
    });
    const layer = frame!.closest('.fixed');
    expect(layer).not.toHaveStyle({ visibility: 'hidden' });

    fireEvent.click(screen.getByRole('button', { name: 'Group Chat' }));
    expect(layer).toHaveStyle({ visibility: 'hidden' });
    fireEvent.click(screen.getByRole('button', { name: 'Split' }));
    fireEvent.click(screen.getByRole('button', { name: 'Tables' }));
    expect(document.querySelector('iframe[title="Tables"]')).toBe(frame);
    expect(layer).not.toHaveStyle({ visibility: 'hidden' });
    expect(requests.filter((r) => r.path.endsWith('/panel-sessions')).map((r) => r.body)).toEqual([
      { panel_id: 'database', project_id: 'proj_conduit', worktree_id: 'wt_int_1' },
    ]);

    fireEvent.click(within(screen.getByLabelText('Right Inspector')).getByRole('button', { name: 'Actions' }));
    await waitFor(() => expect(document.querySelector('iframe[title="Actions"]')).not.toBeNull());
  });

  it('follows a plugin that is turned off or removed', async () => {
    const plugins = [panelsPlugin];
    const { transport } = createFakePanelTransport({ plugins });
    const { client } = renderShell({ daemonTransport: transport, initialCenterTab: 'plugin:acme.database/database' });
    await screen.findByRole('button', { name: '3D' });

    plugins[0] = { ...panelsPlugin, enabled: false };
    await act(() => client.invalidateQueries({ queryKey: daemonKeys.plugins() }));
    expect(await screen.findByText('Database is turned off')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '3D' })).toBeNull();
    expect(document.querySelector('iframe[title="Tables"]')).toBeNull();

    plugins.length = 0;
    await act(() => client.invalidateQueries({ queryKey: daemonKeys.plugins() }));
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Tables' })).toBeNull());
    expect(screen.queryByText('Database is turned off')).toBeNull();
  });
});
