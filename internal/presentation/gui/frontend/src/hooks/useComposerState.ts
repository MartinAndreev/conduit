import { useReducer } from 'react';

export interface ComposerState {
  text: string;
  activeIndex: number;
  popoverDismissed: boolean;
}

export type ComposerAction =
  | { type: 'set_text'; text: string }
  | { type: 'append_mention_trigger' }
  | { type: 'set_slash_trigger' }
  | { type: 'move_selection'; delta: number; count: number }
  | { type: 'set_active_index'; index: number }
  | { type: 'dismiss_popover' }
  | { type: 'clear' };

export function composerReducer(state: ComposerState, action: ComposerAction): ComposerState {
  switch (action.type) {
    case 'set_text':
      return { text: action.text, activeIndex: 0, popoverDismissed: false };
    case 'append_mention_trigger': {
      const next = state.text && !state.text.endsWith(' ') ? `${state.text} @` : `${state.text}@`;
      return { text: next, activeIndex: 0, popoverDismissed: false };
    }
    case 'set_slash_trigger':
      return { text: '/', activeIndex: 0, popoverDismissed: false };
    case 'move_selection': {
      if (action.count <= 0) return state;
      const nextIdx = (state.activeIndex + action.delta + action.count) % action.count;
      return { ...state, activeIndex: nextIdx };
    }
    case 'set_active_index':
      return { ...state, activeIndex: action.index };
    case 'dismiss_popover':
      return { ...state, popoverDismissed: true };
    case 'clear':
      return { text: '', activeIndex: 0, popoverDismissed: false };
    default:
      return state;
  }
}

export function useComposerState(initialValue: string) {
  return useReducer(composerReducer, {
    text: initialValue,
    activeIndex: 0,
    popoverDismissed: false,
  });
}
