import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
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
import { WorkbenchShell } from './WorkbenchShell';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

describe('WorkbenchShell Mobile 360px PWA layout (CON-22)', () => {
  const originalInnerWidth = window.innerWidth;

  afterEach(() => {
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      writable: true,
      value: originalInnerWidth,
    });
  });

  it('renders mobile bottom nav, approvals badge, and slide-over drawers at 360px viewport', () => {
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      writable: true,
      value: 360,
    });

    const onSelectRail = vi.fn();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <WorkbenchShell
            locale="en"
            onChangeLocale={vi.fn()}
            wsState="connected"
            wsCursor={42}
            onReconnectWS={vi.fn()}
            health={null}
            startup={mockStartupState}
            railSection="workspace"
            onSelectRailSection={onSelectRail}
            projects={mockProjects}
            threadsByProject={mockThreads}
            worktreesByProject={mockWorktrees}
            prsByProject={{ proj_conduit: mockPRs }}
            bots={mockBots}
            groups={mockGroups}
            skills={mockSkills}
            slashCommands={mockSlashCommands}
            activeSelection={{
              kind: 'thread',
              projectId: 'proj_conduit',
              threadId: 'thr_con9',
              worktreeId: 'wt_int_1',
            }}
            onSelectThread={vi.fn()}
            onSelectBot={vi.fn()}
            chatMode="group"
            onSelectChatMode={vi.fn()}
            messages={mockMessages}
            approvals={mockApprovals}
            notifications={mockNotifications}
            threadSettings={null}
            onSendMessage={vi.fn()}
            onPauseThread={vi.fn()}
            onResumeThread={vi.fn()}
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
            memoryRecords={[]}
            verifications={[]}
            crossLinks={[]}
            notes={mockNotes}
            quota={mockQuota}
            quotaWindow="day"
            onChangeQuotaWindow={vi.fn()}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );

    const mobileNav = screen.getByRole('navigation', { name: /Mobile navigation/i });
    expect(mobileNav).toBeInTheDocument();

    // Open mobile sidebar drawer ("Threads")
    fireEvent.click(screen.getByRole('button', { name: /Threads/i }));
    expect(screen.getByRole('dialog', { name: /Mobile workspace drawer/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Close mobile drawer/i }));

    // Open mobile PR / Info inspector drawer
    fireEvent.click(screen.getByRole('button', { name: /PR \/ Info/i }));
    expect(screen.getByRole('dialog', { name: /Mobile inspector drawer/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Close inspector drawer/i }));

    // Tap Approvals & Board tabs
    fireEvent.click(screen.getByRole('button', { name: /Approvals/i }));
    expect(onSelectRail).toHaveBeenCalledWith('notifications');

    fireEvent.click(screen.getByRole('button', { name: /Board/i }));
    expect(onSelectRail).toHaveBeenCalledWith('kanban');
  });
});
