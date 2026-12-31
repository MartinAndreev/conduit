import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ToastViewport } from '@/shared/ui/toast';
import { UsageStatusBar } from './UsageStatusBar';
import type { HarnessQuotaSummaryDTO } from '@/shared/api/types';

const sampleSummaries: HarnessQuotaSummaryDTO[] = [
  {
    harness_id: 'claude',
    installed: true,
    plan_type: 'max',
    used_percent: 41,
    primary_resets_at: '2026-12-26T07:25:00Z',
    event_count: 120,
    input_tokens: 10000,
    output_tokens: 50000,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
    cost_micro_usd: 0,
    duration_ms: 0,
    hop_count: 0,
    error_count: 0,
    extra_usage: {
      enabled: true,
      spent: 10.83,
      spend_limit: 10.0,
      used_percent: 100,
      currency_code: 'USD',
    },
    windows: [
      { id: '5h', label: '5h', window_minutes: 300, used_percent: 19, resets_at: '2026-12-24T19:12:00Z' },
      { id: 'weekly', label: 'Weekly', window_minutes: 10080, used_percent: 41, resets_at: '2026-12-26T07:25:00Z' },
      { id: 'weekly_fable', label: 'Fable', window_minutes: 10080, used_percent: 2, resets_at: '2026-12-26T07:25:00Z' },
    ],
  },
  {
    harness_id: 'codex',
    installed: true,
    plan_type: 'prolite',
    used_percent: 40,
    primary_resets_at: '2026-12-26T21:25:00Z',
    credits_balance: 217.11,
    event_count: 0,
    input_tokens: 0,
    output_tokens: 0,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
    cost_micro_usd: 0,
    duration_ms: 0,
    hop_count: 0,
    error_count: 0,
    windows: [{ id: 'weekly', label: 'Weekly', window_minutes: 10080, used_percent: 40 }],
  },
  {
    harness_id: 'antigravity',
    installed: true,
    plan_type: 'Gemini',
    used_percent: 28.4,
    primary_resets_at: '2026-12-29T15:28:30Z',
    event_count: 0,
    input_tokens: 0,
    output_tokens: 0,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
    cost_micro_usd: 0,
    duration_ms: 0,
    hop_count: 0,
    error_count: 0,
    windows: [
      {
        id: 'gemini-weekly',
        label: 'Gemini · Weekly',
        window_minutes: 10080,
        used_percent: 28.4,
        resets_at: '2026-12-29T15:28:30Z',
      },
    ],
  },
  {
    harness_id: 'opencode',
    installed: true,
    plan_type: 'Go',
    used_percent: 11,
    primary_resets_at: '2026-12-26T15:25:00Z',
    event_count: 0,
    input_tokens: 0,
    output_tokens: 0,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
    cost_micro_usd: 0,
    duration_ms: 0,
    hop_count: 0,
    error_count: 0,
    windows: [
      { id: '5h', label: '5h', window_minutes: 300, used_percent: 0 },
      { id: 'weekly', label: 'Weekly', window_minutes: 10080, used_percent: 1 },
      { id: 'monthly', label: 'Monthly', window_minutes: 43200, used_percent: 11 },
    ],
  },
];

describe('UsageStatusBar hover-only flyout', () => {
  it('hides the detail flyout on initial open and reveals it strictly on row hover', () => {
    vi.useFakeTimers();
    try {
      render(
        <UsageStatusBar
          quota={{ window: 'month', summaries: sampleSummaries }}
          windowKind="month"
          onChangeWindow={() => {}}
          wsState="connected"
          wsCursor={10}
        />,
      );

      // Open Usage popover
      fireEvent.click(screen.getByRole('button', { name: /Used/i }));
      expect(screen.getByRole('dialog', { name: /Usage across all agents/i })).toBeInTheDocument();
      // Right detail panel MUST NOT be visible until user hovers a row
      expect(screen.queryByTestId('usage-detail-flyout')).not.toBeInTheDocument();

      // Hover Claude row -> flyout shows live 5h/Weekly/Fable + Usage credits
      fireEvent.mouseEnter(screen.getByRole('button', { name: /Claude/i }));
      const claudeFlyout = screen.getByTestId('usage-detail-flyout');
      expect(claudeFlyout).toHaveTextContent('Fable');
      expect(claudeFlyout).toHaveTextContent('$10.83 / $10.00');
      expect(claudeFlyout).toHaveTextContent('100% used');

      // Hover Codex row -> flyout shows rounded credits (not dollars)
      fireEvent.mouseEnter(screen.getByRole('button', { name: /Codex/i }));
      const codexFlyout = screen.getByTestId('usage-detail-flyout');
      expect(codexFlyout).toHaveTextContent('217 credits available');
      expect(codexFlyout).not.toHaveTextContent('$217');

      // Hover Antigravity row -> flyout appears with live 28% data
      fireEvent.mouseEnter(screen.getByRole('button', { name: /Antigravity/i }));
      const flyout = screen.getByTestId('usage-detail-flyout');
      expect(flyout).toBeInTheDocument();
      expect(flyout).toHaveTextContent('Gemini · Weekly');
      expect(flyout).toHaveTextContent('28%');

      // Hover OpenCode Go row -> flyout shows Monthly 11%
      fireEvent.mouseEnter(screen.getByRole('button', { name: /OpenCode Go/i }));
      const ocFlyout = screen.getByTestId('usage-detail-flyout');
      expect(ocFlyout).toHaveTextContent('OpenCode Go');
      expect(ocFlyout).toHaveTextContent('Monthly');
      expect(ocFlyout).toHaveTextContent('11%');

      // Leave popover -> flyout closes cleanly after grace timeout
      fireEvent.mouseLeave(screen.getByRole('dialog', { name: /Usage across all agents/i }));
      act(() => {
        vi.advanceTimersByTime(200);
      });
      expect(screen.queryByTestId('usage-detail-flyout')).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it('turns the refresh icon until the new numbers are here', async () => {
    let finish = () => {};
    const onRefresh = vi.fn(() => new Promise<void>((resolve) => (finish = resolve)));
    render(
      <UsageStatusBar
        quota={{ window: 'month', summaries: sampleSummaries }}
        windowKind="month"
        onChangeWindow={() => {}}
        onRefresh={onRefresh}
        wsState="connected"
        wsCursor={1}
      />,
    );
    const button = screen.getByRole('button', { name: 'Refresh harness usage' });
    fireEvent.click(button);
    fireEvent.click(button);
    expect(onRefresh).toHaveBeenCalledTimes(1);
    expect(button).toHaveAttribute('aria-busy', 'true');
    expect(button.querySelector('.animate-spin')).not.toBeNull();
    finish();
    await waitFor(() => expect(button).toHaveAttribute('aria-busy', 'false'), { timeout: 3000 });
    expect(button.querySelector('.animate-spin')).toBeNull();
  });

  it('says when the refresh did not work', async () => {
    render(
      <>
        <UsageStatusBar
          quota={null}
          windowKind="month"
          onChangeWindow={() => {}}
          onRefresh={() => Promise.reject(new Error('no daemon'))}
          wsState="connected"
          wsCursor={1}
        />
        <ToastViewport />
      </>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Refresh harness usage' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/Could not refresh the usage.*no daemon/);
  });

  it('says why Claude has no percentages', () => {
    const claude = { ...sampleSummaries[0], used_percent: undefined, live_problem: 'signed_out' as const };
    render(
      <UsageStatusBar
        quota={{ window: 'month', summaries: [claude] }}
        windowKind="month"
        onChangeWindow={() => {}}
        wsState="connected"
        wsCursor={1}
      />,
    );
    fireEvent.click(screen.getByText('60.0k').closest('button')!);
    fireEvent.mouseEnter(screen.getByRole('button', { name: /Claude/ }));
    expect(screen.getByTestId('usage-detail-flyout')).toHaveTextContent(/not signed in with a subscription/);
  });
});
