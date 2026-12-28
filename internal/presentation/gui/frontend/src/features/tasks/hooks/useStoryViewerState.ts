import { useEffect, useReducer, useRef } from 'react';

export interface StoryFeedbackBanner {
  kind: 'success' | 'error';
  text: string;
}

export interface StoryViewerState {
  storyIdentity: string;
  commentDraft: string;
  submittingComment: boolean;
  transitioningStatus: boolean;
  togglingTaskIndex: number | null;
  banner: StoryFeedbackBanner | null;
}

export type StoryViewerAction =
  | { type: 'reset_context'; storyIdentity: string }
  | { type: 'set_comment_draft'; draft: string }
  | { type: 'set_submitting_comment'; active: boolean }
  | { type: 'set_transitioning_status'; active: boolean }
  | { type: 'set_toggling_task'; index: number | null }
  | { type: 'set_banner'; banner: StoryFeedbackBanner | null }
  | { type: 'comment_succeeded'; message: string };

export function storyViewerReducer(state: StoryViewerState, action: StoryViewerAction): StoryViewerState {
  switch (action.type) {
    case 'reset_context':
      return {
        storyIdentity: action.storyIdentity,
        commentDraft: '',
        submittingComment: false,
        transitioningStatus: false,
        togglingTaskIndex: null,
        banner: null,
      };
    case 'set_comment_draft':
      return { ...state, commentDraft: action.draft };
    case 'set_submitting_comment':
      return { ...state, submittingComment: action.active };
    case 'set_transitioning_status':
      return { ...state, transitioningStatus: action.active };
    case 'set_toggling_task':
      return { ...state, togglingTaskIndex: action.index };
    case 'set_banner':
      return { ...state, banner: action.banner };
    case 'comment_succeeded':
      return {
        ...state,
        commentDraft: '',
        submittingComment: false,
        banner: { kind: 'success', text: action.message },
      };
    default:
      return state;
  }
}

export function useStoryViewerState(storyIdentity: string) {
  const [state, dispatch] = useReducer(storyViewerReducer, {
    storyIdentity,
    commentDraft: '',
    submittingComment: false,
    transitioningStatus: false,
    togglingTaskIndex: null,
    banner: null,
  });

  const activeIdentityRef = useRef(storyIdentity);

  useEffect(() => {
    activeIdentityRef.current = storyIdentity;
    dispatch({ type: 'reset_context', storyIdentity });
  }, [storyIdentity]);

  const isCurrentIdentity = (identity: string) => activeIdentityRef.current === identity;

  return { state, dispatch, isCurrentIdentity };
}
