import { useMemo, useReducer } from 'react';
import type { ArtifactDTO } from '@/shared/api/types';

export interface ArtifactsState {
  selectedId: string;
  kindFilter: 'all' | ArtifactDTO['kind'];
  search: string;
}

export type ArtifactsAction =
  | { type: 'select'; id: string }
  | { type: 'set_kind_filter'; kind: ArtifactsState['kindFilter'] }
  | { type: 'set_search'; search: string };

export function artifactsReducer(state: ArtifactsState, action: ArtifactsAction): ArtifactsState {
  switch (action.type) {
    case 'select':
      return { ...state, selectedId: action.id };
    case 'set_kind_filter':
      return { ...state, kindFilter: action.kind };
    case 'set_search':
      return { ...state, search: action.search };
    default:
      return state;
  }
}

export function useArtifactsState(artifacts: ArtifactDTO[]) {
  const [state, dispatch] = useReducer(artifactsReducer, {
    selectedId: artifacts[0]?.id ?? '',
    kindFilter: 'all',
    search: '',
  });

  const filtered = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    return artifacts.filter((a) => {
      if (state.kindFilter !== 'all' && a.kind !== state.kindFilter) return false;
      if (q && !a.title.toLowerCase().includes(q) && !a.fileName.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [artifacts, state.kindFilter, state.search]);

  const active = filtered.find((a) => a.id === state.selectedId) ?? filtered[0] ?? null;

  return {
    state,
    dispatch,
    filtered,
    active,
  };
}
