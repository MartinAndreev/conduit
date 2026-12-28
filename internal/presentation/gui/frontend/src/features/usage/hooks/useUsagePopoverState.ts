import { useEffect, useReducer } from 'react';
import type { HarnessQuotaSummaryDTO } from '@/shared/api/types';

export type UsageDisplayMode = 'used' | 'left';

export interface UsagePopoverState {
  open: boolean;
  selectedHarnessId: string | null;
  displayMode: UsageDisplayMode;
  filterOpen: boolean;
  hiddenHarnesses: string[];
}

export type UsagePopoverAction =
  | { type: 'toggle_open' }
  | { type: 'set_open'; open: boolean }
  | { type: 'select_harness'; harnessId: string | null }
  | { type: 'toggle_display_mode' }
  | { type: 'toggle_filter' }
  | { type: 'toggle_harness_visibility'; harnessId: string };

const HIDDEN_STORAGE_KEY = 'conduit.usage.hidden_harnesses';

function loadHiddenHarnesses(): string[] {
  try {
    const raw = window.localStorage.getItem(HIDDEN_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

export function usagePopoverReducer(state: UsagePopoverState, action: UsagePopoverAction): UsagePopoverState {
  switch (action.type) {
    case 'toggle_open':
      return { ...state, open: !state.open, selectedHarnessId: null, filterOpen: false };
    case 'set_open':
      return {
        ...state,
        open: action.open,
        selectedHarnessId: action.open ? state.selectedHarnessId : null,
        filterOpen: action.open ? state.filterOpen : false,
      };
    case 'select_harness':
      return { ...state, selectedHarnessId: action.harnessId };
    case 'toggle_display_mode':
      return { ...state, displayMode: state.displayMode === 'used' ? 'left' : 'used' };
    case 'toggle_filter':
      return { ...state, filterOpen: !state.filterOpen };
    case 'toggle_harness_visibility': {
      const exists = state.hiddenHarnesses.includes(action.harnessId);
      const hiddenHarnesses = exists
        ? state.hiddenHarnesses.filter((id) => id !== action.harnessId)
        : [...state.hiddenHarnesses, action.harnessId];
      return { ...state, hiddenHarnesses };
    }
    default:
      return state;
  }
}

export function formatResetCountdown(iso?: string, nowMs = Date.now()): string {
  if (!iso) return '';
  const target = Date.parse(iso);
  if (Number.isNaN(target)) return '';
  const diffSec = Math.max(0, Math.floor((target - nowMs) / 1000));
  if (diffSec < 60) return '<1m';
  const days = Math.floor(diffSec / 86400);
  const hours = Math.floor((diffSec % 86400) / 3600);
  const mins = Math.floor((diffSec % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${mins}m`;
  return `${mins}m`;
}

export function formatUpdatedAgo(iso?: string, nowMs = Date.now()): string {
  if (!iso) return 'just now';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return 'just now';
  const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000));
  if (diffSec < 45) return 'just now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}

export function useUsagePopoverState(summaries: HarnessQuotaSummaryDTO[]) {
  const [state, dispatch] = useReducer(usagePopoverReducer, undefined, () => ({
    open: false,
    selectedHarnessId: null,
    displayMode: 'used' as UsageDisplayMode,
    filterOpen: false,
    hiddenHarnesses: typeof window !== 'undefined' ? loadHiddenHarnesses() : [],
  }));

  useEffect(() => {
    try {
      window.localStorage.setItem(HIDDEN_STORAGE_KEY, JSON.stringify(state.hiddenHarnesses));
    } catch {
      // Ignore storage errors in sandboxed/test contexts.
    }
  }, [state.hiddenHarnesses]);

  // Secondary detail flyout is shown strictly on hover (or explicit selection), never forced open initially.
  const activeHarness = state.selectedHarnessId
    ? summaries.find((s) => s.harness_id === state.selectedHarnessId) ?? null
    : null;

  return { state, dispatch, activeHarness };
}
