import { useMemo, useReducer } from 'react';
import type { ExternalTaskItem, TaskProvider, TaskStatusKind } from '@/shared/api/types';

export interface TasksHubState {
  provider: TaskProvider;
  subTab: 'issues' | 'projects' | 'views' | 'has_workspace';
  viewMode: 'list' | 'board';
  teamFilter: string;
  statusFilter: TaskStatusKind | 'all';
  search: string;
}

export type TasksHubAction =
  | { type: 'set_provider'; provider: TaskProvider }
  | { type: 'set_sub_tab'; subTab: TasksHubState['subTab'] }
  | { type: 'set_view_mode'; viewMode: 'list' | 'board' }
  | { type: 'set_team_filter'; team: string }
  | { type: 'set_status_filter'; status: TaskStatusKind | 'all' }
  | { type: 'set_search'; search: string };

export function tasksHubReducer(state: TasksHubState, action: TasksHubAction): TasksHubState {
  switch (action.type) {
    case 'set_provider':
      return { ...state, provider: action.provider, teamFilter: 'all' };
    case 'set_sub_tab':
      return { ...state, subTab: action.subTab };
    case 'set_view_mode':
      return { ...state, viewMode: action.viewMode };
    case 'set_team_filter':
      return { ...state, teamFilter: action.team };
    case 'set_status_filter':
      return { ...state, statusFilter: action.status };
    case 'set_search':
      return { ...state, search: action.search };
    default:
      return state;
  }
}

export function useTasksHub(
  tasks: ExternalTaskItem[],
  initialProvider: TaskProvider,
  initialViewMode: 'list' | 'board',
) {
  const [state, dispatch] = useReducer(tasksHubReducer, {
    provider: initialProvider,
    subTab: 'issues',
    viewMode: initialViewMode,
    teamFilter: 'all',
    statusFilter: 'all',
    search: '',
  });

  const providerTasks = useMemo(
    () => (state.provider === 'local' ? tasks : tasks.filter((item) => item.provider === state.provider)),
    [tasks, state.provider],
  );

  const teams = useMemo(
    () => Array.from(new Set(providerTasks.map((t) => t.team))),
    [providerTasks],
  );

  const filteredTasks = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    return providerTasks.filter((item) => {
      if (state.teamFilter !== 'all' && item.team !== state.teamFilter) return false;
      if (state.statusFilter !== 'all' && item.status !== state.statusFilter) return false;
      if (state.subTab === 'has_workspace' && !item.linkedThreadId) return false;
      if (q && !item.key.toLowerCase().includes(q) && !item.title.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [providerTasks, state.teamFilter, state.statusFilter, state.subTab, state.search]);

  return {
    state,
    dispatch,
    teams,
    filteredTasks,
  };
}
