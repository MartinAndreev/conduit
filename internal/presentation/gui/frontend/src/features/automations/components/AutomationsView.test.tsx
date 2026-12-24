import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { mockBots } from '@/shared/test/mock-data';
import { AutomationsView } from './AutomationsView';
import { buildCreateSchedulePayload, createInitialAutomationsState } from '../hooks/useAutomationsState';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>{ui}</TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('AutomationsView (CON-19 Scheduled Tasks)', () => {
  it('builds valid global read-only and project action_worktree schedule payloads', () => {
    const base = createInitialAutomationsState(true, 'proj-1');
    const projectPayload = buildCreateSchedulePayload({
      ...base,
      scope: 'project',
      projectId: 'proj-1',
      executionMode: 'action_worktree',
      scheduleKind: 'cron',
      cronExpr: '0 2 * * *',
      wakePolicy: 'skip',
    });
    expect(projectPayload.scope).toBe('project');
    expect(projectPayload.execution_mode).toBe('action_worktree');
    expect(projectPayload.spec.cron_expr).toBe('0 2 * * *');
    expect(projectPayload.wake_grace_seconds).toBe(0);

    const globalPayload = buildCreateSchedulePayload({
      ...base,
      scope: 'global',
      executionMode: 'action_worktree', // must normalize to read_only for global scope
      wakePolicy: 'run_on_wake',
      graceHours: '6',
    });
    expect(globalPayload.scope).toBe('global');
    expect(globalPayload.project_id).toBeUndefined();
    expect(globalPayload.execution_mode).toBe('read_only');
    expect(globalPayload.wake_grace_seconds).toBe(6 * 3600);
  });

  it('opens Create Scheduled Task modal and submits schedule cleanly', () => {
    const onCreate = vi.fn();
    renderWithProviders(
      <AutomationsView
        bots={mockBots}
        automations={[]}
        runs={[]}
        onCreateAutomation={onCreate}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /New Schedule/i }));
    expect(screen.getByRole('dialog', { name: /Create scheduled task/i })).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Schedule title'), {
      target: { value: 'Daily Digest' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Create Schedule/i }));
    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Daily Digest',
        enabled: true,
      }),
    );
  });
});
