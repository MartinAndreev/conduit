import { movedPath } from '@/shared/lib/movedPath';
import { useReducer } from 'react';
import type { PendingAttachment } from '@/features/chat';
import {
  GLOBAL_GROUP_PROJECT_ID,
  type CatalogEntryDTO,
  type EffectiveBotProfile,
  type Locale,
  type RailSection,
  type ThreadDTO,
  type WSConnectionState,
} from '@/shared/api/types';

export type ActiveWorkbenchSelection =
  | { kind: 'thread'; projectId: string; threadId: string; worktreeId?: string }
  | { kind: 'bot'; botId: string }
  | { kind: 'bots_directory' };

export type PersistedChatSelection =
  | {
      kind: 'thread';
      projectId: string;
      threadId: string;
      worktreeId?: string;
      chatMode?: 'group' | 'thread_dm';
      activeDMBotId?: string;
      activeSubChatId?: string;
    }
  | { kind: 'bot'; botId: string };

export const LAST_SELECTION_STORAGE_KEY = 'conduit:last-selection:v1';

export function isActiveThread(thread: Pick<ThreadDTO, 'status'> | null | undefined): boolean {
  if (!thread) return false;
  return (thread.status || '').toLowerCase() !== 'archived';
}

export function loadLastWorkbenchSelection(): PersistedChatSelection | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.localStorage.getItem(LAST_SELECTION_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<PersistedChatSelection> | null;
    if (!parsed || typeof parsed !== 'object') return null;
    if (
      parsed.kind === 'thread' &&
      typeof parsed.projectId === 'string' &&
      parsed.projectId.length > 0 &&
      typeof parsed.threadId === 'string' &&
      parsed.threadId.length > 0
    ) {
      return {
        kind: 'thread',
        projectId: parsed.projectId,
        threadId: parsed.threadId,
        worktreeId: typeof parsed.worktreeId === 'string' ? parsed.worktreeId : undefined,
        chatMode: parsed.chatMode === 'thread_dm' ? 'thread_dm' : 'group',
        activeDMBotId: typeof parsed.activeDMBotId === 'string' ? parsed.activeDMBotId : undefined,
        activeSubChatId: typeof parsed.activeSubChatId === 'string' ? parsed.activeSubChatId : undefined,
      };
    }
    if (parsed.kind === 'bot' && typeof parsed.botId === 'string' && parsed.botId.length > 0) {
      return { kind: 'bot', botId: parsed.botId };
    }
    return null;
  } catch {
    return null;
  }
}

export function saveLastWorkbenchSelection(selection: PersistedChatSelection): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(LAST_SELECTION_STORAGE_KEY, JSON.stringify(selection));
  } catch {
    // ignore private-mode / storage quota errors
  }
}

export function clearLastWorkbenchSelection(): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.removeItem(LAST_SELECTION_STORAGE_KEY);
  } catch {
    // ignore private-mode / storage quota errors
  }
}

/**
 * Resolves the initial chat target once projects/threads/bots load:
 * 1. Restores the user's last explicitly opened thread or bot if it still exists.
 * 2. On mobile (<640px) with no persisted target, returns null so we never
 *    blindly force projects[0]'s first thread when the user taps Chat.
 * 3. On desktop with no persisted target, picks the most recently updated thread
 *    across all projects (including Global Group Chat) instead of blindly project 0.
 */
export function pickSmartInitialSelection(params: {
  projects: CatalogEntryDTO[];
  threadsByProject: Record<string, ThreadDTO[]>;
  bots: EffectiveBotProfile[];
  persisted: PersistedChatSelection | null;
  isMobile: boolean;
}): PersistedChatSelection | null {
  const { projects, threadsByProject, bots, persisted, isMobile } = params;

  if (persisted?.kind === 'bot') {
    if (bots.some((b) => b.id === persisted.botId)) {
      return { kind: 'bot', botId: persisted.botId };
    }
  } else if (persisted?.kind === 'thread') {
    const projectThreads = (threadsByProject[persisted.projectId] ?? []).filter(isActiveThread);
    const found = projectThreads.find((th) => th.id === persisted.threadId);
    if (found) {
      return {
        kind: 'thread',
        projectId: persisted.projectId,
        threadId: found.id,
        worktreeId: found.integration_worktree_id || persisted.worktreeId || undefined,
        chatMode: persisted.chatMode,
        activeDMBotId: persisted.activeDMBotId,
        activeSubChatId: persisted.activeSubChatId,
      };
    }
  }

  if (isMobile) {
    return null;
  }

  let best: { selection: PersistedChatSelection; updatedMs: number } | null = null;
  const candidateProjectIds = [GLOBAL_GROUP_PROJECT_ID, ...projects.map((p) => p.project.id)];
  for (const projectId of candidateProjectIds) {
    const threads = (threadsByProject[projectId] ?? []).filter(isActiveThread);
    for (const thread of threads) {
      const updatedMs = Date.parse(thread.updated_at || thread.created_at || '') || 0;
      if (!best || updatedMs > best.updatedMs) {
        best = {
          updatedMs,
          selection: {
            kind: 'thread',
            projectId,
            threadId: thread.id,
            worktreeId: thread.integration_worktree_id || undefined,
          },
        };
      }
    }
  }
  return best?.selection ?? null;
}

export interface WorkbenchNavState {
  locale: Locale;
  wsState: WSConnectionState;
  wsCursor: number;
  railSection: RailSection;
  mobilePane: 'feed' | 'chat';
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
  | { type: 'set_mobile_pane'; pane: 'feed' | 'chat' }
  | { type: 'set_quota_window'; window: 'day' | 'month' }
  | { type: 'select_thread'; projectId: string; threadId: string; worktreeId?: string }
  | {
      type: 'select_initial_thread';
      projectId: string;
      threadId: string;
      worktreeId?: string;
      chatMode?: 'group' | 'thread_dm';
      activeDMBotId?: string;
      activeSubChatId?: string;
    }
  | { type: 'select_initial_bot'; botId: string }
  | { type: 'select_bot'; botId: string; initialTab?: 'home_chat' | 'settings' | 'profile' }
  | { type: 'open_bots_directory' }
  | { type: 'clear_selection' }
  | { type: 'select_chat_mode'; mode: 'group' | 'thread_dm'; botId?: string; subChatId?: string }
  | { type: 'add_attachment'; attachment: PendingAttachment }
  | { type: 'remove_attachment'; id: string }
  | { type: 'clear_attachments' }
  | { type: 'set_bot_memory_scope'; scope: 'global' | 'project' }
  | { type: 'select_file'; path: string }
  | { type: 'close_file_tab'; path: string }
  | { type: 'path_renamed'; from: string; to: string }
  | { type: 'close_other_tabs'; keepPath: string }
  | { type: 'select_diff'; path: string }
  | { type: 'set_editor_mode'; mode: 'file' | 'diff' };

export const initialWorkbenchNavState: WorkbenchNavState = {
  locale: 'en',
  wsState: 'connecting',
  wsCursor: 0,
  railSection: 'workspace',
  mobilePane: 'feed',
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
    case 'set_mobile_pane':
      return { ...state, mobilePane: action.pane };
    case 'set_quota_window':
      return { ...state, quotaWindow: action.window };
    case 'select_thread':
      return {
        ...state,
        railSection: 'workspace',
        mobilePane: 'chat',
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
        chatMode: action.chatMode ?? 'group',
        activeDMBotId: action.chatMode === 'thread_dm' ? action.activeDMBotId : undefined,
        activeSubChatId: action.chatMode !== 'thread_dm' ? action.activeSubChatId : undefined,
        pendingAttachments: [],
        activeSelection: {
          kind: 'thread',
          projectId: action.projectId,
          threadId: action.threadId,
          worktreeId: action.worktreeId,
        },
      };
    }
    case 'select_initial_bot': {
      if (
        state.activeSelection.kind !== 'thread' ||
        (state.activeSelection.projectId && state.activeSelection.threadId)
      ) {
        return state;
      }
      return {
        ...state,
        pendingAttachments: [],
        botSubTab: 'home_chat',
        activeSelection: { kind: 'bot', botId: action.botId },
      };
    }
    case 'select_bot':
      return {
        ...state,
        railSection: 'workspace',
        mobilePane: 'chat',
        pendingAttachments: [],
        botSubTab: action.initialTab ?? 'home_chat',
        activeSelection: { kind: 'bot', botId: action.botId },
      };
    case 'open_bots_directory':
      return {
        ...state,
        railSection: 'workspace',
        mobilePane: 'chat',
        pendingAttachments: [],
        activeSelection: { kind: 'bots_directory' },
      };
    case 'clear_selection':
      return {
        ...state,
        railSection: 'workspace',
        mobilePane: 'feed',
        pendingAttachments: [],
        activeSelection: { kind: 'thread', projectId: '', threadId: '' },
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
    case 'path_renamed': {
      const whereIs = (path: string) => movedPath(path, action.from, action.to);
      return {
        ...state,
        openFileTabs: state.openFileTabs.map(whereIs),
        selectedFilePath: state.selectedFilePath && whereIs(state.selectedFilePath),
      };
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
