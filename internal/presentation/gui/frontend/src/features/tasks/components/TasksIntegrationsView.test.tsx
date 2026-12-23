import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { mockExternalTasks } from '@/shared/test/mock-data';
import { TasksIntegrationsView } from './TasksIntegrationsView';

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
});
