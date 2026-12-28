import { useMemo, useReducer } from 'react';
import type { TaskProvider, TaskStatusKind } from '@/shared/api/types';
import type { KanbanBoardCardDTO, KanbanProjectSummaryDTO } from '../api/types';

export type KanbanGroupingMode = 'unified' | 'project';

export interface TasksHubState {
  provider: TaskProvider;
  subTab: 'issues' | 'projects' | 'views' | 'has_workspace';
  viewMode: 'list' | 'board';
  grouping: KanbanGroupingMode;
  scopeProjectId: string;
  teamFilter: string;
  statusFilter: TaskStatusKind | 'all';
  search: string;
  collapsedLanes: Record<string, boolean>;
}

export type TasksHubAction =
  | { type: 'set_provider'; provider: TaskProvider }
  | { type: 'set_sub_tab'; subTab: TasksHubState['subTab'] }
  | { type: 'set_view_mode'; viewMode: 'list' | 'board' }
  | { type: 'set_grouping'; grouping: KanbanGroupingMode }
  | { type: 'set_scope_project'; projectId: string }
  | { type: 'set_team_filter'; team: string }
  | { type: 'set_status_filter'; status: TaskStatusKind | 'all' }
  | { type: 'set_search'; search: string }
  | { type: 'toggle_lane'; projectId: string };

export function tasksHubReducer(state: TasksHubState, action: TasksHubAction): TasksHubState {
  switch (action.type) {
    case 'set_provider':
      return { ...state, provider: action.provider, teamFilter: 'all' };
    case 'set_sub_tab':
      return { ...state, subTab: action.subTab };
    case 'set_view_mode':
      return { ...state, viewMode: action.viewMode };
    case 'set_grouping':
      return { ...state, grouping: action.grouping };
    case 'set_scope_project':
      return {
        ...state,
        scopeProjectId: action.projectId,
        grouping: action.projectId !== 'all' ? 'unified' : state.grouping,
      };
    case 'set_team_filter':
      return { ...state, teamFilter: action.team };
    case 'set_status_filter':
      return { ...state, statusFilter: action.status };
    case 'set_search':
      return { ...state, search: action.search };
    case 'toggle_lane':
      return {
        ...state,
        collapsedLanes: {
          ...state.collapsedLanes,
          [action.projectId]: !state.collapsedLanes[action.projectId],
        },
      };
    default:
      return state;
  }
}

export interface ProjectSwimlane {
  projectId: string;
  projectName: string;
  cards: KanbanBoardCardDTO[];
}

export function groupCardsByProject(
  cards: KanbanBoardCardDTO[],
  projects: KanbanProjectSummaryDTO[],
  includeEmptyProjects = true,
): ProjectSwimlane[] {
  const byProject = new Map<string, ProjectSwimlane>();

  if (includeEmptyProjects) {
    for (const p of projects) {
      byProject.set(p.id, {
        projectId: p.id,
        projectName: p.name || p.id,
        cards: [],
      });
    }
  }

  for (const card of cards) {
    const laneKey = card.project_id || '__unmapped__';
    let lane = byProject.get(laneKey);
    if (!lane) {
      lane = {
        projectId: laneKey,
        projectName: card.project_id
          ? card.project_name || card.project_id
          : 'Unmapped External Tasks',
        cards: [],
      };
      byProject.set(laneKey, lane);
    }
    lane.cards.push(card);
  }

  return Array.from(byProject.values());
}

export function useTasksHub(
  cards: KanbanBoardCardDTO[],
  projects: KanbanProjectSummaryDTO[],
  initialProvider: TaskProvider,
  initialViewMode: 'list' | 'board',
  initialScopeProjectId = 'all',
  initialGrouping: KanbanGroupingMode = 'unified',
) {
  const [state, dispatch] = useReducer(tasksHubReducer, {
    provider: initialProvider,
    subTab: 'issues',
    viewMode: initialViewMode,
    grouping: initialGrouping,
    scopeProjectId: initialScopeProjectId,
    teamFilter: 'all',
    statusFilter: 'all',
    search: '',
    collapsedLanes: {},
  });

  const scopedCards = useMemo(() => {
    if (state.scopeProjectId === 'all') return cards;
    return cards.filter((c) => c.project_id === state.scopeProjectId);
  }, [cards, state.scopeProjectId]);

  const providerCards = useMemo(() => {
    if (state.provider === 'local') return scopedCards;
    return scopedCards.filter(
      (item) => item.source === state.provider || item.external_provider === state.provider,
    );
  }, [scopedCards, state.provider]);

  const teams = useMemo(
    () => Array.from(new Set(providerCards.map((t) => t.project_name).filter(Boolean))),
    [providerCards],
  );

  const filteredCards = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    return providerCards.filter((item) => {
      if (state.teamFilter !== 'all' && item.project_name !== state.teamFilter) return false;
      if (state.statusFilter !== 'all' && item.status !== state.statusFilter) return false;
      if (state.subTab === 'has_workspace' && !item.linked_thread) return false;
      if (q) {
        const hay = [
          item.key,
          item.title,
          item.description ?? '',
          item.project_name,
          ...(item.labels ?? []),
        ]
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [providerCards, state.teamFilter, state.statusFilter, state.subTab, state.search]);

  const swimlanes = useMemo(() => {
    const hasNarrowingFilter =
      state.search.trim().length > 0 ||
      state.statusFilter !== 'all' ||
      state.subTab === 'has_workspace' ||
      state.teamFilter !== 'all' ||
      state.provider !== 'local';
    const relevantProjects =
      state.scopeProjectId === 'all'
        ? projects
        : projects.filter((p) => p.id === state.scopeProjectId);
    return groupCardsByProject(filteredCards, relevantProjects, !hasNarrowingFilter);
  }, [
    filteredCards,
    projects,
    state.scopeProjectId,
    state.search,
    state.statusFilter,
    state.subTab,
    state.teamFilter,
    state.provider,
  ]);

  return {
    state,
    dispatch,
    teams,
    filteredCards,
    swimlanes,
  };
}
