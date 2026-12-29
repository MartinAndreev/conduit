import type { PluginTabId } from '@/shared/api/types';

/** One running panel. The same tab in another project or worktree is another one. */
export interface OpenPanel {
  key: string;
  tabId: PluginTabId;
  projectId?: string;
  worktreeId?: string;
}

export interface OpenPanels {
  /** In the order of opening: a page in an iframe loads again when its element is moved. */
  panels: OpenPanel[];
  /** Keys, the last shown one is at the end. */
  history: string[];
}

export const NO_OPEN_PANELS: OpenPanels = { panels: [], history: [] };

/** Each running panel is a page of its own, so only this many are kept while they are hidden behind other tabs. */
export const MAX_OPEN_PANELS = { desktop: 5, phone: 2 };

export function openPanelKey(tabId: PluginTabId, projectId?: string, worktreeId?: string): string {
  return [tabId, projectId ?? '', worktreeId ?? ''].join('|');
}

/** Opens what is shown now, and closes the hidden panels that are gone or were shown the longest time ago. */
export function updateOpenPanels(
  state: OpenPanels,
  shown: OpenPanel[],
  limit: number,
  exists: (tabId: PluginTabId) => boolean,
): OpenPanels {
  const shownKeys = new Set(shown.map((panel) => panel.key));
  const known = new Set(state.panels.map((panel) => panel.key));
  const all = [
    ...state.panels.filter((panel) => shownKeys.has(panel.key) || exists(panel.tabId)),
    ...shown.filter((panel) => !known.has(panel.key)),
  ];
  const history = [...state.history.filter((key) => !shownKeys.has(key)), ...shownKeys].filter((key) =>
    all.some((panel) => panel.key === key),
  );
  const kept = history.slice(-Math.max(limit, shownKeys.size));
  const panels = all.filter((panel) => kept.includes(panel.key));
  const same =
    panels.length === state.panels.length &&
    panels.every((panel, index) => panel === state.panels[index]) &&
    kept.join('\n') === state.history.join('\n');
  return same ? state : { panels, history: kept };
}
