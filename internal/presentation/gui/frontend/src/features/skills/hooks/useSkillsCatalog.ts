import { useMemo, useReducer } from 'react';
import type { RegistrySkillItem } from '@/shared/api/types';

export interface SkillsCatalogState {
  tab: 'all' | 'installed' | 'registry';
  search: string;
  repoURL: string;
  installedOverride: Record<string, boolean>;
  selectedId: string;
}

export type SkillsCatalogAction =
  | { type: 'set_tab'; tab: SkillsCatalogState['tab'] }
  | { type: 'set_search'; search: string }
  | { type: 'set_repo_url'; repoURL: string }
  | { type: 'mark_installed'; skillId: string }
  | { type: 'select_skill'; skillId: string };

export function skillsCatalogReducer(
  state: SkillsCatalogState,
  action: SkillsCatalogAction,
): SkillsCatalogState {
  switch (action.type) {
    case 'set_tab':
      return { ...state, tab: action.tab };
    case 'set_search':
      return { ...state, search: action.search };
    case 'set_repo_url':
      return { ...state, repoURL: action.repoURL };
    case 'mark_installed':
      return {
        ...state,
        installedOverride: { ...state.installedOverride, [action.skillId]: true },
      };
    case 'select_skill':
      return { ...state, selectedId: action.skillId };
    default:
      return state;
  }
}

export function useSkillsCatalog(
  skills: RegistrySkillItem[],
  onInstallSkill?: (skillId: string) => void,
) {
  const [state, dispatch] = useReducer(skillsCatalogReducer, {
    tab: 'all',
    search: '',
    repoURL: 'https://github.com/conduit-harness/skills',
    installedOverride: {},
    selectedId: skills[0]?.id ?? '',
  });

  const enriched = useMemo(
    () =>
      skills.map((s) => ({
        ...s,
        installed: state.installedOverride[s.id] ?? s.installed,
      })),
    [skills, state.installedOverride],
  );

  const filtered = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    return enriched.filter((s) => {
      if (state.tab === 'installed' && !s.installed) return false;
      if (state.tab === 'registry' && s.installed) return false;
      if (
        q &&
        !s.name.toLowerCase().includes(q) &&
        !s.slashCommand.toLowerCase().includes(q) &&
        !s.description.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [enriched, state.tab, state.search]);

  const active = filtered.find((s) => s.id === state.selectedId) ?? filtered[0] ?? null;

  const installSkill = (skillId: string) => {
    dispatch({ type: 'mark_installed', skillId });
    onInstallSkill?.(skillId);
  };

  return {
    state,
    dispatch,
    enriched,
    filtered,
    active,
    installSkill,
  };
}
