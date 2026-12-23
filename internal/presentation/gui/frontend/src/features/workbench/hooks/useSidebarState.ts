import { useMemo, useReducer } from 'react';
import type { CatalogEntryDTO, EffectiveBotProfile, ThreadDTO } from '@/shared/api/types';

export interface SidebarState {
  search: string;
  collapsedProjects: Record<string, boolean>;
  botsExpanded: boolean;
}

export type SidebarAction =
  | { type: 'set_search'; search: string }
  | { type: 'toggle_project'; projectId: string }
  | { type: 'toggle_bots_expanded' };

export const initialSidebarState: SidebarState = {
  search: '',
  collapsedProjects: {},
  botsExpanded: true,
};

export function sidebarReducer(state: SidebarState, action: SidebarAction): SidebarState {
  switch (action.type) {
    case 'set_search':
      return { ...state, search: action.search };
    case 'toggle_project':
      return {
        ...state,
        collapsedProjects: {
          ...state.collapsedProjects,
          [action.projectId]: !state.collapsedProjects[action.projectId],
        },
      };
    case 'toggle_bots_expanded':
      return { ...state, botsExpanded: !state.botsExpanded };
    default:
      return state;
  }
}

export function useSidebarState(
  bots: EffectiveBotProfile[],
  projects: CatalogEntryDTO[],
  threadsByProject: Record<string, ThreadDTO[]>,
) {
  const [state, dispatch] = useReducer(sidebarReducer, initialSidebarState);
  const query = state.search.trim().toLowerCase();

  const filteredBots = useMemo(() => {
    const active = bots.filter((b) => b.enabled);
    if (!query) return active;
    return bots.filter(
      (b) =>
        b.name.toLowerCase().includes(query) ||
        b.handle.toLowerCase().includes(query) ||
        (b.description ?? '').toLowerCase().includes(query),
    );
  }, [bots, query]);

  const filteredProjects = useMemo(() => {
    if (!query) return projects;
    return projects.filter((entry) => {
      if (entry.project.name.toLowerCase().includes(query)) return true;
      const threads = threadsByProject[entry.project.id] ?? [];
      return threads.some(
        (th) => th.title.toLowerCase().includes(query) || th.slug.toLowerCase().includes(query),
      );
    });
  }, [projects, threadsByProject, query]);

  return {
    state,
    dispatch,
    query,
    filteredBots,
    filteredProjects,
  };
}
