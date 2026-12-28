import { useCallback, useEffect, useReducer, useRef } from 'react';
import type { DaemonEnvelope } from '@/shared/api/types';

export type BotTurnPhase = 'thinking' | 'tool' | 'writing';

export type ActiveChatViewTarget =
  | { kind: 'bot'; botId: string }
  | { kind: 'thread'; projectId: string; threadId: string }
  | { kind: 'other' };

export interface ActiveBotTurn {
  conversationId: string;
  botId: string;
  phase: BotTurnPhase;
  detail?: string;
  startedAt: number;
  mode?: string;
  projectId?: string;
  baseThreadId?: string;
  dmBotId?: string;
}

export type ObservedBotTaskKind = 'subagent' | 'background_command' | 'watcher';
export type ObservedBotTaskStatus = 'running' | 'completed' | 'failed';

export interface ObservedBotTask {
  taskId: string;
  conversationId: string;
  botId: string;
  kind: ObservedBotTaskKind;
  title: string;
  detail?: string;
  status: ObservedBotTaskStatus;
  startedAt: number;
  completedAt?: number;
}

export interface BotTurnFailure {
  conversationId: string;
  botId: string;
  error: string;
  at: number;
}

export interface BotTurnActivityState {
  active: Record<string, ActiveBotTurn[]>;
  tasks: Record<string, ObservedBotTask[]>;
  lastError: Record<string, BotTurnFailure>;
  botUnreadCounts: Record<string, number>;
  botLastSnippet: Record<string, string>;
  threadUnreadCounts: Record<string, number>;
}

export type BotTurnActivityAction =
  | {
      type: 'started';
      conversationId: string;
      botId: string;
      now: number;
      mode?: string;
      projectId?: string;
      baseThreadId?: string;
      dmBotId?: string;
    }
  | { type: 'activity'; conversationId: string; botId: string; phase: BotTurnPhase; detail?: string; now: number }
  | {
      type: 'completed';
      conversationId: string;
      botId: string;
      failedError?: string;
      now?: number;
      unreadBotId?: string;
      botSnippet?: string;
      unreadThreadKey?: string;
    }
  | {
      type: 'task_updated';
      conversationId: string;
      botId: string;
      taskId: string;
      kind: ObservedBotTaskKind;
      title: string;
      detail?: string;
      status: ObservedBotTaskStatus;
      now: number;
    }
  | { type: 'clear_completed_tasks'; conversationId: string }
  | { type: 'clear_conversation'; conversationId: string }
  | { type: 'mark_bot_read'; botId: string }
  | { type: 'mark_thread_read'; threadKey: string }
  | { type: 'clear_error'; conversationId: string }
  | { type: 'clear_all' };

export const INITIAL_BOT_TURN_ACTIVITY_STATE: BotTurnActivityState = {
  active: {},
  tasks: {},
  lastError: {},
  botUnreadCounts: {},
  botLastSnippet: {},
  threadUnreadCounts: {},
};

export function makeThreadKey(projectId: string, threadId: string): string {
  return `${projectId}:${threadId}`;
}

function normalizePhase(raw: unknown): BotTurnPhase {
  if (raw === 'writing' || raw === 'tool' || raw === 'thinking') {
    return raw;
  }
  return 'thinking';
}

const MAX_TASKS = 16;

/** Drops the oldest finished tasks over the limit; a running task always stays. */
function boundTasks(tasks: ObservedBotTask[]): ObservedBotTask[] {
  let excess = tasks.length - MAX_TASKS;
  if (excess <= 0) return tasks;
  return tasks.filter((t) => t.status === 'running' || excess-- <= 0);
}

export function botTurnActivityReducer(
  state: BotTurnActivityState,
  action: BotTurnActivityAction,
): BotTurnActivityState {
  switch (action.type) {
    case 'started': {
      const existing = state.active[action.conversationId] ?? [];
      const nextList: ActiveBotTurn[] = [
        ...existing.filter((item) => item.botId !== action.botId),
        {
          conversationId: action.conversationId,
          botId: action.botId,
          phase: 'thinking',
          startedAt: action.now,
          mode: action.mode,
          projectId: action.projectId,
          baseThreadId: action.baseThreadId,
          dmBotId: action.dmBotId,
        },
      ];
      const nextErrors = { ...state.lastError };
      delete nextErrors[action.conversationId];
      return {
        ...state,
        active: { ...state.active, [action.conversationId]: nextList },
        lastError: nextErrors,
      };
    }
    case 'activity': {
      const existing = state.active[action.conversationId] ?? [];
      const prev = existing.find((item) => item.botId === action.botId);
      const updated: ActiveBotTurn = {
        ...prev,
        conversationId: action.conversationId,
        botId: action.botId,
        phase: action.phase,
        detail: action.detail || undefined,
        startedAt: prev?.startedAt ?? action.now,
      };
      const nextList = prev
        ? existing.map((item) => (item.botId === action.botId ? updated : item))
        : [...existing, updated];
      return {
        ...state,
        active: { ...state.active, [action.conversationId]: nextList },
      };
    }
    case 'completed': {
      const existing = state.active[action.conversationId];
      let nextActive = state.active;
      if (existing && existing.length > 0) {
        const filtered = existing.filter((item) => item.botId !== action.botId);
        if (filtered.length !== existing.length) {
          nextActive = { ...state.active };
          if (filtered.length === 0) {
            delete nextActive[action.conversationId];
          } else {
            nextActive[action.conversationId] = filtered;
          }
        }
      }
      let nextErrors = state.lastError;
      if (action.failedError) {
        nextErrors = {
          ...state.lastError,
          [action.conversationId]: {
            conversationId: action.conversationId,
            botId: action.botId,
            error: action.failedError,
            at: action.now ?? Date.now(),
          },
        };
      }
      let nextBotUnread = state.botUnreadCounts;
      if (action.unreadBotId) {
        nextBotUnread = {
          ...state.botUnreadCounts,
          [action.unreadBotId]: (state.botUnreadCounts[action.unreadBotId] ?? 0) + 1,
        };
      }
      let nextBotSnippets = state.botLastSnippet;
      if (action.botSnippet && (action.unreadBotId || action.botId)) {
        const key = action.unreadBotId || action.botId;
        nextBotSnippets = { ...state.botLastSnippet, [key]: action.botSnippet };
      }
      let nextThreadUnread = state.threadUnreadCounts;
      if (action.unreadThreadKey) {
        nextThreadUnread = {
          ...state.threadUnreadCounts,
          [action.unreadThreadKey]: (state.threadUnreadCounts[action.unreadThreadKey] ?? 0) + 1,
        };
      }
      if (
        nextActive === state.active &&
        nextErrors === state.lastError &&
        nextBotUnread === state.botUnreadCounts &&
        nextBotSnippets === state.botLastSnippet &&
        nextThreadUnread === state.threadUnreadCounts
      ) {
        return state;
      }
      // Close any lingering running tasks for this bot once its turn finishes.
      let nextTasks = state.tasks;
      const convTasks = state.tasks[action.conversationId];
      if (convTasks && convTasks.some((t) => t.botId === action.botId && t.status === 'running')) {
        const endNow = action.now ?? Date.now();
        const finalStatus: ObservedBotTaskStatus = action.failedError ? 'failed' : 'completed';
        nextTasks = {
          ...state.tasks,
          [action.conversationId]: convTasks.map((t) =>
            t.botId === action.botId && t.status === 'running'
              ? { ...t, status: finalStatus, completedAt: endNow }
              : t,
          ),
        };
      }
      return {
        ...state,
        active: nextActive,
        tasks: nextTasks,
        lastError: nextErrors,
        botUnreadCounts: nextBotUnread,
        botLastSnippet: nextBotSnippets,
        threadUnreadCounts: nextThreadUnread,
      };
    }
    case 'task_updated': {
      const existing = state.tasks[action.conversationId] ?? [];
      const prev = existing.find((t) => t.taskId === action.taskId);
      const nextItem: ObservedBotTask = {
        taskId: action.taskId,
        conversationId: action.conversationId,
        botId: action.botId,
        kind: action.kind,
        title: action.title || prev?.title || 'Task',
        detail: action.detail ?? prev?.detail,
        status: action.status,
        startedAt: prev?.startedAt ?? action.now,
        completedAt:
          action.status === 'running' ? undefined : (prev?.completedAt ?? action.now),
      };
      const merged = prev
        ? existing.map((t) => (t.taskId === action.taskId ? nextItem : t))
        : [...existing, nextItem];
      const bounded = boundTasks(merged);
      return {
        ...state,
        tasks: { ...state.tasks, [action.conversationId]: bounded },
      };
    }
    case 'clear_completed_tasks': {
      const existing = state.tasks[action.conversationId];
      if (!existing) return state;
      const remaining = existing.filter((t) => t.status === 'running');
      const nextTasks = { ...state.tasks };
      if (remaining.length === 0) {
        delete nextTasks[action.conversationId];
      } else {
        nextTasks[action.conversationId] = remaining;
      }
      return { ...state, tasks: nextTasks };
    }
    case 'clear_conversation': {
      if (!state.active[action.conversationId]) return state;
      const nextActive = { ...state.active };
      delete nextActive[action.conversationId];
      return { ...state, active: nextActive };
    }
    case 'mark_bot_read': {
      if (!state.botUnreadCounts[action.botId]) return state;
      const next = { ...state.botUnreadCounts };
      delete next[action.botId];
      return { ...state, botUnreadCounts: next };
    }
    case 'mark_thread_read': {
      if (!state.threadUnreadCounts[action.threadKey]) return state;
      const next = { ...state.threadUnreadCounts };
      delete next[action.threadKey];
      return { ...state, threadUnreadCounts: next };
    }
    case 'clear_error': {
      if (!state.lastError[action.conversationId]) return state;
      const nextErrors = { ...state.lastError };
      delete nextErrors[action.conversationId];
      return { ...state, lastError: nextErrors };
    }
    case 'clear_all':
      return { ...state, active: {}, tasks: {}, lastError: {} };
    default:
      return state;
  }
}

const UNREAD_STORAGE_KEY = 'conduit.unread.v1';

interface PersistedUnreadState {
  botUnreadCounts?: Record<string, number>;
  botLastSnippet?: Record<string, string>;
  threadUnreadCounts?: Record<string, number>;
}

function loadInitialBotTurnActivityState(): BotTurnActivityState {
  if (typeof window === 'undefined') return INITIAL_BOT_TURN_ACTIVITY_STATE;
  try {
    const raw = window.localStorage.getItem(UNREAD_STORAGE_KEY);
    if (!raw) return INITIAL_BOT_TURN_ACTIVITY_STATE;
    const parsed = JSON.parse(raw) as PersistedUnreadState;
    return {
      ...INITIAL_BOT_TURN_ACTIVITY_STATE,
      botUnreadCounts: parsed.botUnreadCounts && typeof parsed.botUnreadCounts === 'object' ? parsed.botUnreadCounts : {},
      botLastSnippet: parsed.botLastSnippet && typeof parsed.botLastSnippet === 'object' ? parsed.botLastSnippet : {},
      threadUnreadCounts:
        parsed.threadUnreadCounts && typeof parsed.threadUnreadCounts === 'object' ? parsed.threadUnreadCounts : {},
    };
  } catch {
    return INITIAL_BOT_TURN_ACTIVITY_STATE;
  }
}

export function useBotTurnActivity(activeView?: ActiveChatViewTarget) {
  const [state, dispatch] = useReducer(
    botTurnActivityReducer,
    undefined,
    loadInitialBotTurnActivityState,
  );
  const activeViewRef = useRef<ActiveChatViewTarget>(activeView ?? { kind: 'other' });
  activeViewRef.current = activeView ?? { kind: 'other' };

  useEffect(() => {
    if (typeof window === 'undefined') return;
    try {
      const payload: PersistedUnreadState = {
        botUnreadCounts: state.botUnreadCounts,
        botLastSnippet: state.botLastSnippet,
        threadUnreadCounts: state.threadUnreadCounts,
      };
      window.localStorage.setItem(UNREAD_STORAGE_KEY, JSON.stringify(payload));
    } catch {
      // ignore storage quota errors
    }
  }, [state.botUnreadCounts, state.botLastSnippet, state.threadUnreadCounts]);

  // Auto-clear unread indicator whenever the user navigates to a bot or thread.
  useEffect(() => {
    if (!activeView) return;
    if (activeView.kind === 'bot' && activeView.botId) {
      dispatch({ type: 'mark_bot_read', botId: activeView.botId });
    } else if (activeView.kind === 'thread' && activeView.projectId && activeView.threadId) {
      dispatch({ type: 'mark_thread_read', threadKey: makeThreadKey(activeView.projectId, activeView.threadId) });
    }
  }, [activeView]);

  const handleDaemonEvent = useCallback((env: DaemonEnvelope) => {
    if (env.kind === 'stream.resync_required') {
      dispatch({ type: 'clear_all' });
      return;
    }
    const payload = env.payload ?? {};
    const conversationId = typeof payload.conversation_id === 'string' ? payload.conversation_id : '';
    const botId = typeof payload.bot_id === 'string' ? payload.bot_id : '';
    const mode = typeof payload.mode === 'string' ? payload.mode : '';
    const projectId = typeof payload.project_id === 'string' ? payload.project_id : '';
    const rawThreadId = typeof payload.thread_id === 'string' ? payload.thread_id : '';
    const baseThreadId =
      typeof payload.base_thread_id === 'string' && payload.base_thread_id
        ? payload.base_thread_id
        : rawThreadId.split('__sub__')[0] ?? rawThreadId;
    const dmBotId = typeof payload.dm_bot_id === 'string' ? payload.dm_bot_id : '';

    if (env.kind === 'chat.bot_turn_started' && conversationId && botId) {
      dispatch({
        type: 'started',
        conversationId,
        botId,
        now: Date.now(),
        mode,
        projectId,
        baseThreadId,
        dmBotId,
      });
      return;
    }
    if (env.kind === 'chat.bot_task_updated' && conversationId && botId) {
      const taskId = typeof payload.task_id === 'string' ? payload.task_id : '';
      const rawKind = typeof payload.kind === 'string' ? payload.kind : '';
      const kind: ObservedBotTaskKind =
        rawKind === 'subagent' || rawKind === 'watcher' ? rawKind : 'background_command';
      const rawStatus = typeof payload.status === 'string' ? payload.status : 'running';
      const status: ObservedBotTaskStatus =
        rawStatus === 'completed' || rawStatus === 'failed' ? rawStatus : 'running';
      if (taskId) {
        dispatch({
          type: 'task_updated',
          conversationId,
          botId,
          taskId,
          kind,
          title: typeof payload.title === 'string' ? payload.title : 'Task',
          detail: typeof payload.detail === 'string' ? payload.detail : undefined,
          status,
          now: Date.now(),
        });
      }
      return;
    }
    if (env.kind === 'chat.bot_turn_activity' && conversationId && botId) {
      dispatch({
        type: 'activity',
        conversationId,
        botId,
        phase: normalizePhase(payload.phase),
        detail: typeof payload.detail === 'string' ? payload.detail : undefined,
        now: Date.now(),
      });
      return;
    }
    if (env.kind === 'chat.bot_turn_completed' && conversationId && botId) {
      const status = typeof payload.status === 'string' ? payload.status : '';
      const failedError =
        status === 'failed' && typeof payload.error === 'string' && payload.error.trim()
          ? payload.error.trim()
          : undefined;
      const snippet = typeof payload.snippet === 'string' && payload.snippet.trim() ? payload.snippet.trim() : undefined;

      const view = activeViewRef.current;
      let unreadBotId: string | undefined;
      let unreadThreadKey: string | undefined;
      if (status === 'completed') {
        if (mode === 'global_home') {
          const targetBot = dmBotId || botId;
          if (targetBot && !(view.kind === 'bot' && view.botId === targetBot)) {
            unreadBotId = targetBot;
          }
        } else if ((mode === 'group' || mode === 'thread_dm') && projectId && baseThreadId) {
          if (!(view.kind === 'thread' && view.projectId === projectId && view.threadId === baseThreadId)) {
            unreadThreadKey = makeThreadKey(projectId, baseThreadId);
          }
        }
      }

      dispatch({
        type: 'completed',
        conversationId,
        botId,
        failedError,
        now: Date.now(),
        unreadBotId,
        botSnippet: mode === 'global_home' ? snippet : undefined,
        unreadThreadKey,
      });
      return;
    }
    if (
      env.kind === 'chat.message_created' &&
      conversationId &&
      payload.author_kind === 'bot' &&
      typeof payload.author_id === 'string' &&
      payload.author_id
    ) {
      dispatch({ type: 'completed', conversationId, botId: payload.author_id });
    }
  }, []);

  const getActiveForConversation = useCallback(
    (conversationId?: string): ActiveBotTurn[] => {
      if (!conversationId) return [];
      return state.active[conversationId] ?? [];
    },
    [state.active],
  );

  const getTasksForConversation = useCallback(
    (conversationId?: string): ObservedBotTask[] => {
      if (!conversationId) return [];
      return state.tasks[conversationId] ?? [];
    },
    [state.tasks],
  );

  const clearCompletedTasks = useCallback((conversationId?: string) => {
    if (!conversationId) return;
    dispatch({ type: 'clear_completed_tasks', conversationId });
  }, []);

  const getErrorForConversation = useCallback(
    (conversationId?: string): string | null => {
      if (!conversationId) return null;
      const failure = state.lastError[conversationId];
      if (!failure) return null;
      return `@${failure.botId}: ${failure.error}`;
    },
    [state.lastError],
  );

  const clearErrorForConversation = useCallback((conversationId?: string) => {
    if (!conversationId) return;
    dispatch({ type: 'clear_error', conversationId });
  }, []);

  const clearActiveForConversation = useCallback((conversationId?: string) => {
    if (!conversationId) return;
    dispatch({ type: 'clear_conversation', conversationId });
  }, []);

  // Derive active working maps for sidebar indicators.
  const botWorkingIds: Record<string, boolean> = {};
  const threadWorkingKeys: Record<string, boolean> = {};
  for (const turns of Object.values(state.active)) {
    for (const turn of turns) {
      if (turn.mode === 'global_home') {
        const key = turn.dmBotId || turn.botId;
        if (key) botWorkingIds[key] = true;
      } else if (turn.projectId && turn.baseThreadId) {
        threadWorkingKeys[makeThreadKey(turn.projectId, turn.baseThreadId)] = true;
      }
    }
  }

  return {
    byConversation: state.active,
    tasksByConversation: state.tasks,
    botUnreadCounts: state.botUnreadCounts,
    botLastSnippet: state.botLastSnippet,
    threadUnreadCounts: state.threadUnreadCounts,
    botWorkingIds,
    threadWorkingKeys,
    handleDaemonEvent,
    getActiveForConversation,
    getTasksForConversation,
    clearCompletedTasks,
    getErrorForConversation,
    clearErrorForConversation,
    clearActiveForConversation,
  };
}
