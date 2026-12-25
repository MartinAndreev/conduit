import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { mockBots, mockExternalTasks, mockGroups } from '@/shared/test/mock-data';
import { TasksIntegrationsView } from './TasksIntegrationsView';
import { KanbanCardModal } from './KanbanCardModal';

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>{ui}</TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('TasksIntegrationsView (CON-16 Kanban Board)', () => {
  it('toggles between Unified board and Grouped by Project swimlanes', () => {
    const onOpenTaskWorkspace = vi.fn();
    renderWithProviders(
      <TasksIntegrationsView
        tasks={mockExternalTasks}
        bots={mockBots}
        groups={mockGroups}
        initialProvider="local"
        initialViewMode="board"
        initialGrouping="unified"
        onOpenTaskWorkspace={onOpenTaskWorkspace}
      />,
    );

    expect(screen.getByTestId('kanban-unified')).toBeInTheDocument();
    expect(screen.queryByTestId('kanban-swimlanes')).not.toBeInTheDocument();

    const byProjectBtn = screen.getByRole('button', { name: 'By Project' });
    fireEvent.click(byProjectBtn);

    expect(screen.getByTestId('kanban-swimlanes')).toBeInTheDocument();
    expect(screen.queryByTestId('kanban-unified')).not.toBeInTheDocument();

    // Switch back to Unified view
    fireEvent.click(screen.getByRole('button', { name: 'Unified' }));
    expect(screen.getByTestId('kanban-unified')).toBeInTheDocument();
  });

  it('allows assigning a registered bot from the Assignee selector in KanbanCardModal', () => {
    const onCreate = vi.fn();
    renderWithProviders(
      <KanbanCardModal
        open
        mode="create"
        projects={[{ id: 'proj-1', name: 'Conduit', card_count: 0 }]}
        bots={mockBots}
        groups={mockGroups}
        defaultProjectId="proj-1"
        onClose={() => {}}
        onCreate={onCreate}
        onUpdate={() => {}}
      />,
    );

    const titleInput = screen.getByPlaceholderText(/OAuth callback/i);
    fireEvent.change(titleInput, { target: { value: 'Implement Kanban bot assignment' } });

    const assigneeTrigger = screen.getByRole('button', { name: 'Card assignee' });
    fireEvent.click(assigneeTrigger);

    const targetBot = mockBots[0];
    const botOption = screen.getByRole('option', { name: new RegExp(targetBot.name, 'i') });
    fireEvent.click(botOption);

    fireEvent.click(screen.getByRole('button', { name: /Create Card/i }));
    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: 'proj-1',
        title: 'Implement Kanban bot assignment',
        assignee: `@${targetBot.id}`,
      }),
    );
  });

  it('hides unconfigured provider tabs, exposes Add source link to settings, and opens StoryViewerDrawer on card click', () => {
    const onOpenIntegrations = vi.fn();
    renderWithProviders(
      <TasksIntegrationsView
        tasks={mockExternalTasks}
        bots={mockBots}
        groups={mockGroups}
        initialProvider="local"
        initialViewMode="board"
        onOpenIntegrations={onOpenIntegrations}
      />,
    );

    // Configured/present sources from mockExternalTasks appear; unconfigured Spec Kit & ClickUp stay hidden.
    expect(screen.getByRole('tab', { name: 'All / Local' })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: 'Linear' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Spec Kit' })).not.toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'ClickUp' })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Add integration source' }));
    expect(onOpenIntegrations).toHaveBeenCalledTimes(1);

    const firstTitle = mockExternalTasks[0].title;
    fireEvent.click(screen.getByRole('button', { name: firstTitle }));
    expect(screen.getByTestId('story-viewer-drawer')).toBeInTheDocument();
  });
});
