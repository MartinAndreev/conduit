import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import {
  mockApprovals,
  mockBotMemory,
  mockBotMemoryRevisions,
  mockBots,
  mockChanges,
  mockFileContent,
  mockFileDiff,
  mockFileTree,
  mockGroups,
  mockHandovers,
  mockMessages,
  mockNotes,
  mockNotifications,
  mockPRs,
  mockProjects,
  mockQuota,
  mockSkills,
  mockSlashCommands,
  mockStartupState,
  mockThreads,
  mockTodos,
  mockWorktrees,
} from '@/shared/test/mock-data';
import { createFakePanelTransport, panelsPlugin } from '@/shared/test/fake-panels';
import {
  initialWorkbenchNavState,
  pickSmartInitialSelection,
  workbenchNavReducer,
} from '../hooks/useWorkbenchNavigation';
import { WorkbenchShell, type WorkbenchShellProps } from './WorkbenchShell';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

function renderMobileShell(overrides: Partial<WorkbenchShellProps> = {}) {
  Object.defineProperty(window, 'innerWidth', {
    configurable: true,
    writable: true,
    value: 360,
  });

  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const props: WorkbenchShellProps = {
    locale: 'en',
    onChangeLocale: vi.fn(),
    wsState: 'connected',
    wsCursor: 42,
    onReconnectWS: vi.fn(),
    health: null,
    startup: mockStartupState,
    railSection: 'workspace',
    onSelectRailSection: vi.fn(),
    projects: mockProjects,
    threadsByProject: mockThreads,
    worktreesByProject: mockWorktrees,
    prsByProject: { proj_conduit: mockPRs },
    bots: mockBots,
    groups: mockGroups,
    skills: mockSkills,
    slashCommands: mockSlashCommands,
    activeSelection: {
      kind: 'thread',
      projectId: 'proj_conduit',
      threadId: 'thr_con9',
      worktreeId: 'wt_int_1',
    },
    onSelectThread: vi.fn(),
    onSelectBot: vi.fn(),
    chatMode: 'group',
    onSelectChatMode: vi.fn(),
    messages: mockMessages,
    approvals: mockApprovals,
    notifications: mockNotifications,
    threadSettings: null,
    onSendMessage: vi.fn(),
    onPauseThread: vi.fn(),
    onResumeThread: vi.fn(),
    onApproveCard: vi.fn(),
    onDismissCard: vi.fn(),
    onMarkNotificationRead: vi.fn(),
    onDismissNotification: vi.fn(),
    botMemoryDoc: mockBotMemory,
    botMemoryRevisions: mockBotMemoryRevisions,
    botMemoryScope: 'global',
    onChangeBotMemoryScope: vi.fn(),
    fileTree: mockFileTree,
    fileContent: mockFileContent,
    onSelectFile: vi.fn(),
    changes: mockChanges,
    fileDiff: mockFileDiff,
    onSelectDiffFile: vi.fn(),
    editorViewMode: 'diff',
    onChangeEditorViewMode: vi.fn(),
    todos: mockTodos,
    handovers: mockHandovers,
    memoryRecords: [],
    verifications: [],
    crossLinks: [],
    notes: mockNotes,
    quota: mockQuota,
    quotaWindow: 'day',
    onChangeQuotaWindow: vi.fn(),
    ...overrides,
  };

  return {
    ...render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <WorkbenchShell {...props} />
        </TooltipProvider>
      </QueryClientProvider>,
    ),
    props,
  };
}

describe('WorkbenchShell Mobile 360px PWA layout (CON-22 / CON-37)', () => {
  const originalInnerWidth = window.innerWidth;

  afterEach(() => {
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      writable: true,
      value: originalInnerWidth,
    });
  });

  it('renders hamburger drawer from Feed & Chat, clean 5-item bottom nav, and inspector sheet', () => {
    const onSelectRail = vi.fn();
    renderMobileShell({ onSelectRailSection: onSelectRail });

    const mobileNav = screen.getByRole('navigation', { name: /Mobile navigation/i });
    expect(mobileNav).toBeInTheDocument();
    expect(mobileNav.querySelectorAll('button')).toHaveLength(5);

    // Starts on Orca-style Mobile Feed with top-left hamburger menu
    expect(screen.getByRole('heading', { name: 'Feed' })).toBeInTheDocument();
    expect(screen.getByLabelText('Bots')).toBeInTheDocument();
    expect(screen.getByLabelText('Computers')).toBeInTheDocument();

    // Open sidebar drawer directly from top-left hamburger on Feed
    fireEvent.click(screen.getByRole('button', { name: /Open sidebar menu/i }));
    expect(screen.getByRole('dialog', { name: 'Projects, Threads & Bots' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Close mobile drawer/i }));

    // Tap Chat tab -> top-left hamburger opens sidebar drawer; Feed button returns to Feed
    fireEvent.click(screen.getByRole('button', { name: /^Chat$/i }));
    fireEvent.click(screen.getByRole('button', { name: /Open sidebar menu/i }));
    expect(screen.getByRole('dialog', { name: 'Projects, Threads & Bots' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Close mobile drawer/i }));

    fireEvent.click(screen.getByRole('button', { name: /^Feed$/i }));
    expect(screen.getByRole('heading', { name: 'Feed' })).toBeInTheDocument();

    // Open More bottom sheet -> PR Monitor inspector drawer
    fireEvent.click(screen.getByRole('button', { name: /^More$/i }));
    expect(screen.getByRole('dialog', { name: 'More' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /PR Monitor/i }));
    expect(screen.getByRole('dialog', { name: 'PR Monitor, TODOs & Files' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Close inspector drawer/i }));

    // Tap Approvals & Board tabs
    fireEvent.click(screen.getByRole('button', { name: /Approvals/i }));
    expect(onSelectRail).toHaveBeenCalledWith('notifications');

    fireEvent.click(screen.getByRole('button', { name: /Board/i }));
    expect(onSelectRail).toHaveBeenCalledWith('kanban');
  });

  it('shows a conversation picker on mobile Chat when no conversation has been selected yet', () => {
    const onSelectThread = vi.fn();
    renderMobileShell({
      activeSelection: { kind: 'thread', projectId: '', threadId: '' },
      onSelectThread,
    });

    fireEvent.click(screen.getByRole('button', { name: /^Chat$/i }));
    expect(screen.getByText('Choose a conversation')).toBeInTheDocument();

    // Picking a thread from Recent Threads selects it explicitly
    const firstThread = mockThreads.proj_conduit[0];
    fireEvent.click(screen.getByText(firstThread.title));
    expect(onSelectThread).toHaveBeenCalledWith(
      'proj_conduit',
      firstThread.id,
      firstThread.integration_worktree_id,
    );
  });

  it('smart initial selection restores persisted chat, skips archived threads, and avoids forcing project 0 on mobile', () => {
    const threadsByProject = {
      proj_a: [
        {
          id: 'thr_a_archived',
          project_id: 'proj_a',
          slug: 'archived',
          title: 'Archived Thread',
          kind: 'task' as const,
          status: 'archived' as const,
          version: 1,
          created_at: '2026-12-20T00:00:00Z',
          updated_at: '2026-12-26T10:00:00Z',
        },
        {
          id: 'thr_a_old',
          project_id: 'proj_a',
          slug: 'general',
          title: 'General',
          kind: 'free' as const,
          status: 'active' as const,
          version: 1,
          created_at: '2026-12-20T00:00:00Z',
          updated_at: '2026-12-21T00:00:00Z',
        },
      ],
      proj_b: [
        {
          id: 'thr_b_recent',
          project_id: 'proj_b',
          slug: 'con-9',
          title: 'CON-9',
          kind: 'task' as const,
          status: 'active' as const,
          version: 1,
          created_at: '2026-12-22T00:00:00Z',
          updated_at: '2026-12-25T12:00:00Z',
        },
      ],
    };
    const projects = [
      { ...mockProjects[0], project: { ...mockProjects[0].project, id: 'proj_a', name: 'Project A' } },
      { ...mockProjects[0], project: { ...mockProjects[0].project, id: 'proj_b', name: 'Project B' } },
    ];

    // Mobile with no persisted selection -> returns null (never forces project 0!)
    expect(
      pickSmartInitialSelection({
        projects,
        threadsByProject,
        bots: mockBots,
        persisted: null,
        isMobile: true,
      }),
    ).toBeNull();

    // Mobile with valid persisted thread + DM mode -> restores exact chat & mode
    expect(
      pickSmartInitialSelection({
        projects,
        threadsByProject,
        bots: mockBots,
        persisted: {
          kind: 'thread',
          projectId: 'proj_b',
          threadId: 'thr_b_recent',
          chatMode: 'thread_dm',
          activeDMBotId: 'coder',
        },
        isMobile: true,
      }),
    ).toEqual({
      kind: 'thread',
      projectId: 'proj_b',
      threadId: 'thr_b_recent',
      worktreeId: undefined,
      chatMode: 'thread_dm',
      activeDMBotId: 'coder',
      activeSubChatId: undefined,
    });

    // Persisted archived thread is ignored (returns null on mobile, falls back to most recent active on desktop)
    expect(
      pickSmartInitialSelection({
        projects,
        threadsByProject,
        bots: mockBots,
        persisted: { kind: 'thread', projectId: 'proj_a', threadId: 'thr_a_archived' },
        isMobile: true,
      }),
    ).toBeNull();

    // Desktop with no persisted selection -> picks most recently updated ACTIVE thread (proj_b, skipping archived proj_a)
    expect(
      pickSmartInitialSelection({
        projects,
        threadsByProject,
        bots: mockBots,
        persisted: null,
        isMobile: false,
      }),
    ).toEqual({
      kind: 'thread',
      projectId: 'proj_b',
      threadId: 'thr_b_recent',
      worktreeId: undefined,
    });

    // Reducer: explicit select_thread switches mobilePane to 'chat', whereas select_initial_thread keeps 'feed'
    const afterInit = workbenchNavReducer(initialWorkbenchNavState, {
      type: 'select_initial_thread',
      projectId: 'proj_b',
      threadId: 'thr_b_recent',
      chatMode: 'thread_dm',
      activeDMBotId: 'coder',
    });
    expect(afterInit.mobilePane).toBe('feed');
    expect(afterInit.chatMode).toBe('thread_dm');
    expect(afterInit.activeDMBotId).toBe('coder');

    const afterExplicit = workbenchNavReducer(initialWorkbenchNavState, {
      type: 'select_thread',
      projectId: 'proj_b',
      threadId: 'thr_b_recent',
    });
    expect(afterExplicit.mobilePane).toBe('chat');
  });
});

describe('panels of plugins on a phone', () => {
  it('opens a panel for the right side from More, over the whole screen, and goes back to the chat', async () => {
    const { transport } = createFakePanelTransport({ plugins: [panelsPlugin] });
    renderMobileShell({ daemonTransport: transport, mobilePane: 'chat' });
    fireEvent.click(screen.getByRole('button', { name: 'More' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Actions' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(document.querySelector('iframe[title="Actions"]')).not.toBeNull());
    fireEvent.click(screen.getByRole('button', { name: 'Back to the chat' }));
    expect(document.querySelector('iframe[title="Actions"]')!.closest('.fixed')).toHaveStyle({ visibility: 'hidden' });
  });
});
