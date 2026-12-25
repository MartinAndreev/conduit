import { describe, expect, it } from 'vitest';
import { buildBoardColumns } from './KanbanBoardCanvas';
import type { KanbanBoardCardDTO } from '../api/types';

function card(status: KanbanBoardCardDTO['status'], statusLabel: string): KanbanBoardCardDTO {
  return {
    id: `c-${statusLabel}`,
    project_id: '',
    project_name: 'CON',
    source: 'linear',
    key: 'CON-1',
    title: 'Sample',
    status,
    status_label: statusLabel,
    priority: 2,
    position: 1,
    created_at: '2026-12-25T00:00:00Z',
    updated_at: '2026-12-25T00:00:00Z',
  };
}

describe('buildBoardColumns', () => {
  it('preserves native provider workflow columns in logical workflow order', () => {
    const cols = buildBoardColumns(
      [
        card('done', 'Canceled'),
        card('in_review', 'QA'),
        card('backlog', 'Todo'),
        card('done', 'Done'),
        card('backlog', 'Triage'),
        card('in_progress', 'In Progress'),
        card('backlog', 'Backlog'),
        card('in_review', 'In Review'),
      ],
      true,
    );

    expect(cols.map((c) => c.title)).toEqual([
      'Triage',
      'Backlog',
      'Todo',
      'In Progress',
      'In Review',
      'QA',
      'Done',
      'Canceled',
    ]);
    expect(cols.every((c) => c.native)).toBe(true);
  });

  it('returns 4 canonical columns when useNativeColumns is false', () => {
    const cols = buildBoardColumns([card('backlog', 'Triage')], false);
    expect(cols.map((c) => c.id)).toEqual(['backlog', 'in_progress', 'in_review', 'done']);
  });
});
