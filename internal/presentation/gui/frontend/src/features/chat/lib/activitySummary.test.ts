import { describe, expect, it } from 'vitest';
import type { CollapsibleEntryDTO } from '@/shared/api/types';
import {
  classifyActivityEntry,
  coalesceActivityEntries,
  formatActivityLabel,
  summarizeActivityEntries,
} from './activitySummary';

describe('activitySummary', () => {
  it('classifies and formats activity entries cleanly', () => {
    expect(classifyActivityEntry({ kind: 'reasoning', label: 'Reasoning summary', collapsed: true })).toBe('reasoning');
    expect(classifyActivityEntry({ kind: 'tool', label: 'Glob', collapsed: true })).toBe('search');
    expect(classifyActivityEntry({ kind: 'tool', label: 'mcp__conduit__conduit_notes_read', collapsed: true })).toBe('read');
    expect(classifyActivityEntry({ kind: 'tool', label: 'Edit', collapsed: true })).toBe('edit');
    expect(classifyActivityEntry({ kind: 'tool', label: 'Bash', collapsed: true })).toBe('command');

    expect(formatActivityLabel({ kind: 'reasoning', label: 'Reasoning summary', collapsed: true })).toBe('Reasoning');
    expect(
      formatActivityLabel({ kind: 'tool', label: 'mcp__conduit__conduit_get_thread_context', collapsed: true }),
    ).toBe('conduit_get_thread_context');
  });

  it('builds a compact Orca-style summary sentence and counts failures', () => {
    const entries: CollapsibleEntryDTO[] = [
      { kind: 'tool', label: 'ToolSearch', status: 'succeeded', collapsed: true },
      { kind: 'tool', label: 'Glob', status: 'failed', collapsed: true },
      { kind: 'tool', label: 'Grep', status: 'failed', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', collapsed: true },
      { kind: 'tool', label: 'mcp__conduit__conduit_notes_read', status: 'succeeded', duration_ms: 120, collapsed: true },
      { kind: 'tool', label: 'conduit_render_visual', status: 'succeeded', duration_ms: 80, collapsed: true },
    ];

    const summary = summarizeActivityEntries(entries);
    expect(summary.headline).toBe('Read 1 item, searched 3 times, used 1 tool, and 2 reasoning steps');
    expect(summary.failedCount).toBe(2);
    expect(summary.totalDurationMs).toBe(200);
  });

  it('coalesces fragmented streaming reasoning chunks and trailing snapshot into one entry', () => {
    const entries: CollapsibleEntryDTO[] = [
      { kind: 'reasoning', label: 'Reasoning summary', detail: 'Н', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', detail: 'ям', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', detail: 'ам достъп.', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', detail: 'Нямам достъп.', collapsed: true },
      { kind: 'tool', label: 'Read', status: 'succeeded', collapsed: true },
    ];
    const merged = coalesceActivityEntries(entries);
    expect(merged).toHaveLength(2);
    expect(merged[0].detail).toBe('Нямам достъп.');
    expect(merged[1].label).toBe('Read');
  });
});
