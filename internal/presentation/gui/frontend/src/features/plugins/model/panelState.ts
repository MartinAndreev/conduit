import type { PanelConfirmRequest } from '../lib/panelCommands';
import type { PanelProblem } from './panelMessages';
import type { PanelTree } from './panelTree';

export type PanelFailure =
  /** The daemon refused or did not answer. `message` is from the daemon. */
  | 'not_opened'
  /** The file for a renderer could not be read. */
  | 'no_input'
  /** The panel did not start in time. */
  | 'timeout'
  | 'unresponsive'
  | 'flood'
  /** The page in the frame went to another address. */
  | 'left_page'
  | 'crashed'
  | 'session_ended';

export type PanelPrompt =
  | ({ kind: 'confirm'; id: number } & PanelConfirmRequest)
  | { kind: 'link'; id: number; url: string };

export interface PanelState {
  phase: 'opening' | 'loading' | 'ready' | 'failed';
  frame: { sessionId: string; url: string; kind: 'components' | 'html' } | null;
  failure: ({ reason: PanelFailure } & Partial<PanelProblem>) | null;
  /** An error in a panel that still has something to show. */
  problem: PanelProblem | null;
  tree: PanelTree | null;
  /** The last tree was too big, so an older one is on screen. */
  tooBig: boolean;
  prompts: PanelPrompt[];
}

export type PanelAction =
  | { type: 'open' }
  | { type: 'opened'; frame: NonNullable<PanelState['frame']> }
  | { type: 'ready' }
  | { type: 'tree'; tree: PanelTree }
  | { type: 'too_big' }
  | { type: 'problem'; problem: PanelProblem }
  | { type: 'dismiss_problem' }
  | { type: 'fail'; reason: PanelFailure; message?: string; stack?: string }
  | { type: 'ask'; prompt: PanelPrompt }
  | { type: 'answered'; id: number };

export const initialPanelState: PanelState = {
  phase: 'opening',
  frame: null,
  failure: null,
  problem: null,
  tree: null,
  tooBig: false,
  prompts: [],
};

export function panelReducer(state: PanelState, action: PanelAction): PanelState {
  switch (action.type) {
    case 'open':
      return initialPanelState;
    case 'opened':
      return { ...initialPanelState, phase: 'loading', frame: action.frame };
    case 'ready':
      return state.phase === 'loading' ? { ...state, phase: 'ready' } : state;
    case 'tree':
      if (state.phase === 'failed') return state;
      return { ...state, phase: 'ready', tree: action.tree, tooBig: false };
    case 'too_big':
      return { ...state, tooBig: true };
    case 'problem':
      if (state.phase === 'failed') return state;
      // Without a tree there is nothing to show beside the error.
      if (state.frame?.kind === 'components' && !state.tree) {
        return panelReducer(state, { type: 'fail', reason: 'crashed', ...action.problem });
      }
      return { ...state, problem: action.problem };
    case 'dismiss_problem':
      return { ...state, problem: null };
    case 'fail':
      if (state.phase === 'failed') return state;
      return {
        ...initialPanelState,
        phase: 'failed',
        failure: { reason: action.reason, message: action.message, stack: action.stack },
      };
    case 'ask':
      return { ...state, prompts: [...state.prompts, action.prompt] };
    case 'answered':
      return { ...state, prompts: state.prompts.filter((prompt) => prompt.id !== action.id) };
  }
}
