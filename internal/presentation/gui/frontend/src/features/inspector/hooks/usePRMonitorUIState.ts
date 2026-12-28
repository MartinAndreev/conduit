import { useEffect, useReducer, useRef } from 'react';
import type {
  HumanMergeIntentDTO,
  PullRequestDetailDTO,
} from '@/shared/api/types';

export type MergeMethod = 'squash' | 'merge' | 'rebase';

export interface PRFormDraft {
  targetProjectId: string;
  targetThreadId?: string;
  targetWorktreeId?: string;
  number?: number;
  title: string;
  body: string;
  headBranch: string;
  baseBranch: string;
  draft: boolean;
}

export interface StagedMergeConfirmation {
  targetProjectId: string;
  targetThreadId?: string;
  targetWorktreeId?: string;
  provider: string;
  repo: string;
  number: number;
  headSha: string;
  method: MergeMethod;
  mergeToken: string;
}

export interface PRMonitorUIState {
  targetBotHandle: string;
  form: PRFormDraft | null;
  formSubmitting: boolean;
  formGenerating: boolean;
  expandedLogs: Record<string, boolean>;
  replyKey: string | null;
  replyTargetProjectId: string | null;
  replyDraft: string;
  replySubmitting: boolean;
  mergeMethodByKey: Record<string, MergeMethod>;
  preparingMergeKey: string | null;
  stagedMerge: StagedMergeConfirmation | null;
  mergingKey: string | null;
  actionError: string | null;
  actionNotice: string | null;
}

export type PRMonitorUIAction =
  | { type: 'reset_context' }
  | { type: 'set_target_bot'; handle: string }
  | { type: 'open_form'; draft: PRFormDraft }
  | { type: 'close_form' }
  | { type: 'update_form'; patch: Partial<Pick<PRFormDraft, 'title' | 'body' | 'headBranch' | 'baseBranch' | 'draft'>> }
  | { type: 'set_form_submitting'; submitting: boolean }
  | { type: 'set_form_generating'; generating: boolean }
  | { type: 'toggle_log'; key: string }
  | { type: 'open_reply'; key: string; targetProjectId: string }
  | { type: 'close_reply' }
  | { type: 'set_reply_draft'; body: string }
  | { type: 'set_reply_submitting'; submitting: boolean }
  | { type: 'set_merge_method'; key: string; method: MergeMethod }
  | { type: 'set_preparing_merge'; key: string | null }
  | { type: 'stage_merge'; staged: StagedMergeConfirmation }
  | { type: 'clear_merge' }
  | { type: 'set_merging'; key: string | null }
  | { type: 'set_feedback'; error: string | null; notice: string | null };

export function prIdentityKey(projectId: string, provider: string, repo: string, number: number): string {
  return `${projectId}|${provider}|${repo}|${number}`;
}

function initialState(defaultBotHandle: string): PRMonitorUIState {
  return {
    targetBotHandle: defaultBotHandle,
    form: null,
    formSubmitting: false,
    formGenerating: false,
    expandedLogs: {},
    replyKey: null,
    replyTargetProjectId: null,
    replyDraft: '',
    replySubmitting: false,
    mergeMethodByKey: {},
    preparingMergeKey: null,
    stagedMerge: null,
    mergingKey: null,
    actionError: null,
    actionNotice: null,
  };
}

export function prMonitorUIReducer(state: PRMonitorUIState, action: PRMonitorUIAction): PRMonitorUIState {
  switch (action.type) {
    case 'reset_context':
      return {
        ...initialState(state.targetBotHandle),
      };
    case 'set_target_bot':
      return { ...state, targetBotHandle: action.handle };
    case 'open_form':
      return { ...state, form: action.draft, actionError: null, actionNotice: null };
    case 'close_form':
      return { ...state, form: null, formSubmitting: false, formGenerating: false };
    case 'update_form':
      return state.form ? { ...state, form: { ...state.form, ...action.patch } } : state;
    case 'set_form_submitting':
      return { ...state, formSubmitting: action.submitting };
    case 'set_form_generating':
      return { ...state, formGenerating: action.generating };
    case 'toggle_log':
      return {
        ...state,
        expandedLogs: { ...state.expandedLogs, [action.key]: !state.expandedLogs[action.key] },
      };
    case 'open_reply':
      return {
        ...state,
        replyKey: state.replyKey === action.key ? null : action.key,
        replyTargetProjectId: action.targetProjectId,
        replyDraft: '',
        actionError: null,
      };
    case 'close_reply':
      return { ...state, replyKey: null, replyTargetProjectId: null, replyDraft: '', replySubmitting: false };
    case 'set_reply_draft':
      return { ...state, replyDraft: action.body };
    case 'set_reply_submitting':
      return { ...state, replySubmitting: action.submitting };
    case 'set_merge_method':
      return {
        ...state,
        mergeMethodByKey: { ...state.mergeMethodByKey, [action.key]: action.method },
        stagedMerge:
          state.stagedMerge &&
          prIdentityKey(
            state.stagedMerge.targetProjectId,
            state.stagedMerge.provider,
            state.stagedMerge.repo,
            state.stagedMerge.number,
          ) === action.key
            ? null
            : state.stagedMerge,
      };
    case 'set_preparing_merge':
      return { ...state, preparingMergeKey: action.key };
    case 'stage_merge':
      return { ...state, stagedMerge: action.staged, preparingMergeKey: null, actionError: null };
    case 'clear_merge':
      return { ...state, stagedMerge: null, preparingMergeKey: null, mergingKey: null };
    case 'set_merging':
      return { ...state, mergingKey: action.key };
    case 'set_feedback':
      return { ...state, actionError: action.error, actionNotice: action.notice };
    default:
      return state;
  }
}

export function buildStagedMerge(
  targetProjectId: string,
  targetThreadId: string | undefined,
  targetWorktreeId: string | undefined,
  detail: PullRequestDetailDTO,
  intent: HumanMergeIntentDTO,
): StagedMergeConfirmation {
  return {
    targetProjectId,
    targetThreadId,
    targetWorktreeId,
    provider: intent.provider || detail.provider,
    repo: intent.repo || detail.pr.repo,
    number: detail.pr.number,
    headSha: intent.head_sha || detail.pr.head_sha || '',
    method: intent.method,
    mergeToken: intent.merge_token,
  };
}

export function usePRMonitorUIState(contextKey: string, defaultBotHandle: string) {
  const [state, dispatch] = useReducer(prMonitorUIReducer, defaultBotHandle, initialState);
  const contextKeyRef = useRef(contextKey);
  const prevKeyRef = useRef(contextKey);

  useEffect(() => {
    contextKeyRef.current = contextKey;
    if (prevKeyRef.current !== contextKey) {
      prevKeyRef.current = contextKey;
      dispatch({ type: 'reset_context' });
    }
  }, [contextKey]);

  const isCurrentContext = (capturedKey: string) => contextKeyRef.current === capturedKey;

  return { state, dispatch, isCurrentContext };
}
