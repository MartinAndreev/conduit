import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { UsageStatusBar } from './UsageStatusBar';
import type { HarnessQuotaSummaryDTO } from '@/shared/api/types';

const sampleSummaries: HarnessQuotaSummaryDTO[] = [
  {
    harness_id: 'claude',
    installed: true,
    plan_type: 'max',
    event_count: 120,
    input_tokens: 10000,
    output_tokens: 50000,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
    cost_micro_usd: 0,
    duration_ms: 0,
    hop_count: 0,
    error_count: 0,
    windows: [{ id: '5h', label: '5h', window_minutes: 300, event_count: 10, input_tokens: 1000, output_tokens: 5000 }],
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

      // Hover Antigravity row -> flyout appears with live 28% data
      fireEvent.mouseEnter(screen.getByRole('button', { name: /Antigravity/i }));
      const flyout = screen.getByTestId('usage-detail-flyout');
      expect(flyout).toBeInTheDocument();
      expect(flyout).toHaveTextContent('Gemini · Weekly');
      expect(flyout).toHaveTextContent('28%');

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
});
