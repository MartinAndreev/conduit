import { useReducer } from 'react';

export interface ModelSwitcherState {
  open: boolean;
  search: string;
  selectedHarnessId: string;
  draftVariant: string;
  draftSpeedMode: string;
  refreshing: boolean;
}

export type ModelSwitcherAction =
  | { type: 'open'; harnessId: string; variant: string; speedMode: string }
  | { type: 'close' }
  | { type: 'toggle'; harnessId: string; variant: string; speedMode: string }
  | { type: 'set_search'; search: string }
  | { type: 'select_harness'; harnessId: string; fallbackVariant?: string; fallbackSpeedMode?: string }
  | { type: 'set_draft_variant'; variant: string }
  | { type: 'set_draft_speed_mode'; speedMode: string }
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
      };
    case 'set_draft_variant':
      return { ...state, draftVariant: action.variant };
    case 'set_draft_speed_mode':
      return { ...state, draftSpeedMode: action.speedMode };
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
) {
  return useReducer(modelSwitcherReducer, {
    open: false,
    search: '',
    selectedHarnessId: initialHarnessId,
    draftVariant: initialVariant,
    draftSpeedMode: initialSpeedMode,
    refreshing: false,
  });
}
