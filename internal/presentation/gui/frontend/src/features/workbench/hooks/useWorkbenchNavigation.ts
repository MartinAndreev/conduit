import { useReducer } from 'react';
import type { PendingAttachment } from '@/features/chat';
import type { Locale, RailSection, WSConnectionState } from '@/shared/api/types';

export type ActiveWorkbenchSelection =
  | { kind: 'thread'; projectId: string; threadId: string; worktreeId?: string }
  | { kind: 'bot'; botId: string }
  | { kind: 'bots_directory' };

export interface WorkbenchNavState {
  locale: Locale;
  wsState: WSConnectionState;
  wsCursor: number;
  railSection: RailSection;
  quotaWindow: 'day' | 'month';
  activeSelection: ActiveWorkbenchSelection;
  botSubTab: 'home_chat' | 'settings' | 'profile';
  chatMode: 'group' | 'thread_dm';
  activeDMBotId?: string;
  activeSubChatId?: string;
  pendingAttachments: PendingAttachment[];
  botMemoryScope: 'global' | 'project';
  selectedFilePath?: string;
  openFileTabs: string[];
  selectedDiffPath?: string;
  editorViewMode: 'file' | 'diff';
}

export type WorkbenchNavAction =
  | { type: 'set_locale'; locale: Locale }
  | { type: 'set_ws_state'; wsState: WSConnectionState }
  | { type: 'set_ws_cursor'; cursor: number }
  | { type: 'set_rail_section'; section: RailSection }
  | { type: 'set_quota_window'; window: 'day' | 'month' }
  | { type: 'select_thread'; projectId: string; threadId: string; worktreeId?: string }
  | { type: 'select_initial_thread'; projectId: string; threadId: string; worktreeId?: string }
  | { type: 'select_bot'; botId: string; initialTab?: 'home_chat' | 'settings' | 'profile' }
  | { type: 'open_bots_directory' }
  | { type: 'select_chat_mode'; mode: 'group' | 'thread_dm'; botId?: string; subChatId?: string }
  | { type: 'add_attachment'; attachment: PendingAttachment }
  | { type: 'remove_attachment'; id: string }
  | { type: 'clear_attachments' }
  | { type: 'set_bot_memory_scope'; scope: 'global' | 'project' }
  | { type: 'select_file'; path: string }
  | { type: 'close_file_tab'; path: string }
  | { type: 'close_other_tabs'; keepPath: string }
  | { type: 'select_diff'; path: string }
  | { type: 'set_editor_mode'; mode: 'file' | 'diff' };

export const initialWorkbenchNavState: WorkbenchNavState = {
  locale: 'en',
  wsState: 'connecting',
  wsCursor: 0,
  railSection: 'workspace',
  quotaWindow: 'month',
  activeSelection: { kind: 'thread', projectId: '', threadId: '' },
  botSubTab: 'home_chat',
  chatMode: 'group',
  activeDMBotId: undefined,
  activeSubChatId: undefined,
  pendingAttachments: [],
  botMemoryScope: 'global',
  selectedFilePath: undefined,
  openFileTabs: [],
  selectedDiffPath: undefined,
  editorViewMode: 'diff',
};

export function workbenchNavReducer(state: WorkbenchNavState, action: WorkbenchNavAction): WorkbenchNavState {
  switch (action.type) {
    case 'set_locale':
      return { ...state, locale: action.locale };
    case 'set_ws_state':
      return { ...state, wsState: action.wsState };
    case 'set_ws_cursor':
      return action.cursor > 0 ? { ...state, wsCursor: action.cursor } : state;
    case 'set_rail_section':
      return { ...state, railSection: action.section };
    case 'set_quota_window':
      return { ...state, quotaWindow: action.window };
    case 'select_thread':
      return {
        ...state,
        railSection: 'workspace',
        chatMode: 'group',
        activeDMBotId: undefined,
        activeSubChatId: undefined,
        pendingAttachments: [],
        selectedFilePath: undefined,
        openFileTabs: [],
        selectedDiffPath: undefined,
        activeSelection: {
          kind: 'thread',
          projectId: action.projectId,
          threadId: action.threadId,
          worktreeId: action.worktreeId,
        },
      };
    case 'select_initial_thread': {
      if (
        state.activeSelection.kind !== 'thread' ||
        (state.activeSelection.projectId && state.activeSelection.threadId)
      ) {
        return state;
      }
      return {
        ...state,
        pendingAttachments: [],
        activeSelection: {
          kind: 'thread',
          projectId: action.projectId,
          threadId: action.threadId,
          worktreeId: action.worktreeId,
        },
      };
    }
    case 'select_bot':
      return {
        ...state,
        railSection: 'workspace',
        pendingAttachments: [],
        botSubTab: action.initialTab ?? 'home_chat',
        activeSelection: { kind: 'bot', botId: action.botId },
      };
    case 'open_bots_directory':
      return {
        ...state,
        railSection: 'workspace',
        pendingAttachments: [],
        activeSelection: { kind: 'bots_directory' },
      };
    case 'select_chat_mode':
      return {
        ...state,
        pendingAttachments: [],
        chatMode: action.mode,
        activeDMBotId: action.mode === 'thread_dm' ? action.botId : undefined,
        activeSubChatId: action.mode === 'group' ? action.subChatId : undefined,
      };
    case 'add_attachment':
      return { ...state, pendingAttachments: [...state.pendingAttachments, action.attachment] };
    case 'remove_attachment':
      return {
        ...state,
        pendingAttachments: state.pendingAttachments.filter((a) => a.id !== action.id),
      };
    case 'clear_attachments':
      return { ...state, pendingAttachments: [] };
    case 'set_bot_memory_scope':
      return { ...state, botMemoryScope: action.scope };
    case 'select_file': {
      const nextTabs = state.openFileTabs.includes(action.path)
        ? state.openFileTabs
        : [...state.openFileTabs, action.path];
      return { ...state, selectedFilePath: action.path, openFileTabs: nextTabs };
    }
    case 'close_file_tab': {
      const idx = state.openFileTabs.indexOf(action.path);
      if (idx < 0) return state;
      const nextTabs = state.openFileTabs.filter((p) => p !== action.path);
      const nextSelected =
        state.selectedFilePath === action.path
          ? nextTabs[Math.min(idx, nextTabs.length - 1)]
          : state.selectedFilePath;
      return { ...state, openFileTabs: nextTabs, selectedFilePath: nextSelected };
    }
    case 'close_other_tabs': {
      if (!action.keepPath) return state;
      return { ...state, openFileTabs: [action.keepPath], selectedFilePath: action.keepPath };
    }
    case 'select_diff':
      return { ...state, selectedDiffPath: action.path };
    case 'set_editor_mode':
      return { ...state, editorViewMode: action.mode };
    default:
      return state;
  }
}

export function useWorkbenchNavigation() {
  return useReducer(workbenchNavReducer, initialWorkbenchNavState);
}
