import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { DaemonTransport } from '@/shared/api/http';
import { mockBots } from '@/shared/test/mock-data';
import { AutomationsView } from './AutomationsView';
import {
  buildCreateAutomationRulePayload,
  buildCreateSchedulePayload,
  createInitialAutomationsState,
} from '../hooks/useAutomationsState';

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

  it('closes Create Scheduled Task with Escape and gives focus back to its button', async () => {
    renderWithProviders(<AutomationsView bots={mockBots} automations={[]} runs={[]} />);
    const opener = screen.getByRole('button', { name: /New Schedule/i });
    opener.focus();
    fireEvent.click(opener);
    expect(screen.getByLabelText('Schedule title')).toHaveFocus();

    fireEvent.keyDown(screen.getByLabelText('Schedule title'), { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(opener).toHaveFocus());
  });

  it('keeps edits to a schedule after a click outside and after a failed save', async () => {
    const schedule = {
      id: 's1',
      name: 'Nightly audit',
      prompt: 'Audit',
      scope: 'global',
      target_bot_id: 'assistant',
      execution_mode: 'read_only',
      spec: { kind: 'cron', cron_expr: '0 2 * * *' },
      wake_policy: 'skip',
      enabled: true,
      version: 1,
    };
    const request = vi.fn((_method: string, path: string) =>
      Promise.resolve(path.includes('/schedules') ? { schedules: [schedule], runs: [] } : { rules: [], runs: [] }),
    );
    const transport = { request } as unknown as DaemonTransport;
    renderWithProviders(<AutomationsView transport={transport} bots={mockBots} automations={[]} runs={[]} />);

    fireEvent.click(await screen.findByRole('button', { name: 'Edit Nightly audit' }));
    const dialog = screen.getByRole('dialog', { name: 'Edit Scheduled Task' });
    fireEvent.change(screen.getByLabelText('Prompt'), { target: { value: 'Audit twice' } });

    await new Promise((resolve) => setTimeout(resolve, 0)); // Radix starts to listen on the next tick.
    fireEvent.pointerDown(dialog.parentElement as HTMLElement, { button: 0 });
    fireEvent.click(dialog.parentElement as HTMLElement);
    expect(screen.getByLabelText('Prompt')).toHaveValue('Audit twice');

    // A failed save keeps the form and its text. Vitest fails the run if the rejection is left unhandled.
    let fail = (_error: Error) => {};
    request.mockImplementationOnce(() => new Promise((_resolve, reject) => (fail = reject)));
    const save = screen.getByRole('button', { name: 'Save Changes' });
    fireEvent.click(save);
    await waitFor(() => expect(save).toBeDisabled());
    fail(new Error('version conflict'));
    await waitFor(() => expect(save).toBeEnabled());
    expect(screen.getByLabelText('Prompt')).toHaveValue('Audit twice');

    fireEvent.click(save);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('builds valid CON-20 event trigger payloads and renders untrusted repo trust gate', () => {
    const base = createInitialAutomationsState(false, 'proj-1');
    const rulePayload = buildCreateAutomationRulePayload({
      ...base,
      ruleName: 'Coder -> Reviewer',
      ruleTrigger: 'on_task_completed',
      ruleSourceBotId: '@coder',
      ruleTargetBotId: '@reviewer',
      ruleCooldownSeconds: '45',
      ruleMaxTriggersPerHour: '8',
      ruleMaxChainDepth: '2',
    });
    expect(rulePayload.trigger_kind).toBe('on_task_completed');
    expect(rulePayload.filter.source_bot_id).toBe('coder');
    expect(rulePayload.target_bot_id).toBe('reviewer');
    expect(rulePayload.cooldown_seconds).toBe(45);
    expect(rulePayload.max_triggers_per_hour).toBe(8);
    expect(rulePayload.max_chain_depth).toBe(2);

    const onTrust = vi.fn();
    const onCreateRule = vi.fn();
    renderWithProviders(
      <AutomationsView
        bots={mockBots}
        automations={[]}
        eventRules={[
          {
            id: 'repo_proj1_ci',
            name: 'Repo CI Triage',
            project_id: 'proj-1',
            trigger_kind: 'on_ci_failed',
            filter: {},
            target_bot_id: 'coder',
            action_kind: 'run_bot_turn',
            execution_mode: 'action_worktree',
            enabled: false,
            trusted: false,
            source: 'repo',
            cooldown_seconds: 60,
            max_triggers_per_hour: 10,
            max_chain_depth: 3,
            created_at: '2026-12-24T12:00:00Z',
            updated_at: '2026-12-24T12:00:00Z',
          },
        ]}
        onTrustEventRule={onTrust}
        onCreateEventRule={onCreateRule}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Event Triggers \(1\)/i }));
    expect(screen.getByText('Repo CI Triage')).toBeInTheDocument();
    expect(screen.getByText('.conduit/ Untrusted')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Approve & Trust/i }));
    expect(onTrust).toHaveBeenCalledWith('repo_proj1_ci');

    fireEvent.click(screen.getByRole('button', { name: /New Event Trigger/i }));
    expect(screen.getByRole('dialog', { name: /Create event trigger/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Create Event Trigger/i }));
    expect(onCreateRule).toHaveBeenCalledWith(
      expect.objectContaining({
        trigger_kind: 'on_task_completed',
        target_bot_id: 'reviewer',
      }),
    );
  });
});
