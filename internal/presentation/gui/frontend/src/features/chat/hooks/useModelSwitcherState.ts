import { useReducer } from 'react';

export interface ModelSwitcherState {
  open: boolean;
  search: string;
  selectedHarnessId: string;
  draftVariant: string;
  draftSpeedMode: string;
  draftContextWindowTokens: number;
  refreshing: boolean;
}

export type ModelSwitcherAction =
  | { type: 'open'; harnessId: string; variant: string; speedMode: string; contextWindowTokens?: number }
  | { type: 'close' }
  | { type: 'toggle'; harnessId: string; variant: string; speedMode: string; contextWindowTokens?: number }
  | { type: 'set_search'; search: string }
  | {
      type: 'select_harness';
      harnessId: string;
      fallbackVariant?: string;
      fallbackSpeedMode?: string;
      fallbackContextWindowTokens?: number;
    }
  | { type: 'set_draft_variant'; variant: string }
  | { type: 'set_draft_speed_mode'; speedMode: string }
  | { type: 'set_draft_context_window'; tokens: number }
  | { type: 'set_refreshing'; refreshing: boolean };

export function modelSwitcherReducer(
  state: ModelSwitcherState,
  action: ModelSwitcherAction,
): ModelSwitcherState {
  switch (action.type) {
    case 'open':
      return {
        ...state,
        open: true,
        search: '',
        selectedHarnessId: action.harnessId || state.selectedHarnessId,
        draftVariant: action.variant,
        draftSpeedMode: action.speedMode,
        draftContextWindowTokens: action.contextWindowTokens ?? 0,
      };
    case 'close':
      return {
        ...state,
        open: false,
        search: '',
      };
    case 'toggle':
      if (state.open) {
        return { ...state, open: false, search: '' };
      }
      return {
        ...state,
        open: true,
        search: '',
        selectedHarnessId: action.harnessId || state.selectedHarnessId,
        draftVariant: action.variant,
        draftSpeedMode: action.speedMode,
        draftContextWindowTokens: action.contextWindowTokens ?? 0,
      };
    case 'set_search':
      return { ...state, search: action.search };
    case 'select_harness':
      return {
        ...state,
        selectedHarnessId: action.harnessId,
        draftVariant: action.fallbackVariant !== undefined ? action.fallbackVariant : state.draftVariant,
        draftSpeedMode:
          action.fallbackSpeedMode !== undefined ? action.fallbackSpeedMode : state.draftSpeedMode,
        draftContextWindowTokens:
          action.fallbackContextWindowTokens !== undefined
            ? action.fallbackContextWindowTokens
            : state.draftContextWindowTokens,
      };
    case 'set_draft_variant':
      return { ...state, draftVariant: action.variant };
    case 'set_draft_speed_mode':
      return { ...state, draftSpeedMode: action.speedMode };
    case 'set_draft_context_window':
      return { ...state, draftContextWindowTokens: action.tokens };
    case 'set_refreshing':
      return { ...state, refreshing: action.refreshing };
    default:
      return state;
  }
}

export function useModelSwitcherState(
  initialHarnessId: string,
  initialVariant: string,
  initialSpeedMode = '',
  initialContextWindowTokens = 0,
) {
  return useReducer(modelSwitcherReducer, {
    open: false,
    search: '',
    selectedHarnessId: initialHarnessId,
    draftVariant: initialVariant,
    draftSpeedMode: initialSpeedMode,
    draftContextWindowTokens: initialContextWindowTokens,
    refreshing: false,
  });
}
