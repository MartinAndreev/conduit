import { describe, expect, it } from 'vitest';
import { groupCardsByProject, tasksHubReducer, type TasksHubState } from './useTasksHub';
import type { KanbanBoardCardDTO, KanbanProjectSummaryDTO } from '../api/types';

const SAMPLE_PROJECTS: KanbanProjectSummaryDTO[] = [
  { id: 'proj-a', name: 'Conduit', card_count: 2 },
  { id: 'proj-b', name: 'Docs', card_count: 1 },
  { id: 'proj-c', name: 'Empty App', card_count: 0 },
];

const SAMPLE_CARDS: KanbanBoardCardDTO[] = [
  {
    id: 'c1',
    project_id: 'proj-a',
    project_name: 'Conduit',
    source: 'local',
    key: 'LOCAL-1',
    title: 'Global Kanban board',
    status: 'in_progress',
    priority: 1,
    position: 100,
    created_at: '2026-12-24T00:00:00Z',
    updated_at: '2026-12-24T00:00:00Z',
  },
  {
    id: 'c2',
    project_id: 'proj-a',
    project_name: 'Conduit',
    source: 'linear',
    key: 'CON-16',
    title: 'Swimlanes toggle',
    status: 'in_review',
    priority: 2,
    position: 200,
    created_at: '2026-12-24T00:00:00Z',
    updated_at: '2026-12-24T00:00:00Z',
  },
  {
    id: 'c3',
    project_id: 'proj-b',
    project_name: 'Docs',
    source: 'local',
    key: 'LOCAL-2',
    title: 'Write docs',
    status: 'backlog',
    priority: 3,
    position: 100,
    created_at: '2026-12-24T00:00:00Z',
    updated_at: '2026-12-24T00:00:00Z',
  },
];

describe('tasksHubReducer & groupCardsByProject', () => {
  it('toggles between unified and grouped-by-project swimlanes and resets grouping when scoping to a single project', () => {
    const initial: TasksHubState = {
      provider: 'local',
      subTab: 'issues',
      viewMode: 'board',
      grouping: 'unified',
      scopeProjectId: 'all',
      teamFilter: 'all',
      statusFilter: 'all',
      search: '',
      collapsedLanes: {},
    };

    const grouped = tasksHubReducer(initial, { type: 'set_grouping', grouping: 'project' });
    expect(grouped.grouping).toBe('project');

    const collapsed = tasksHubReducer(grouped, { type: 'toggle_lane', projectId: 'proj-a' });
    expect(collapsed.collapsedLanes['proj-a']).toBe(true);

    const scoped = tasksHubReducer(collapsed, { type: 'set_scope_project', projectId: 'proj-a' });
    expect(scoped.scopeProjectId).toBe('proj-a');
    expect(scoped.grouping).toBe('unified');
  });

  it('groups cards into project swimlanes preserving empty projects when requested', () => {
    const lanes = groupCardsByProject(SAMPLE_CARDS, SAMPLE_PROJECTS, true);
    expect(lanes.map((l) => l.projectId)).toEqual(['proj-a', 'proj-b', 'proj-c']);
    expect(lanes[0].cards).toHaveLength(2);
    expect(lanes[1].cards).toHaveLength(1);
    expect(lanes[2].cards).toHaveLength(0);

    const nonEmpty = groupCardsByProject(SAMPLE_CARDS, SAMPLE_PROJECTS, false);
    expect(nonEmpty.map((l) => l.projectId)).toEqual(['proj-a', 'proj-b']);
  });
});
