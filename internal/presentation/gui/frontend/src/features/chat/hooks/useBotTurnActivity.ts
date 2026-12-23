import { useCallback, useReducer } from 'react';
import type { DaemonEnvelope } from '@/shared/api/types';

export type BotTurnPhase = 'thinking' | 'tool' | 'writing';

export interface ActiveBotTurn {
  conversationId: string;
  botId: string;
  phase: BotTurnPhase;
  detail?: string;
  startedAt: number;
}

export interface BotTurnFailure {
  conversationId: string;
  botId: string;
  error: string;
  at: number;
}

export interface BotTurnActivityState {
  active: Record<string, ActiveBotTurn[]>;
  lastError: Record<string, BotTurnFailure>;
}

export type BotTurnActivityAction =
  | { type: 'started'; conversationId: string; botId: string; now: number }
  | { type: 'activity'; conversationId: string; botId: string; phase: BotTurnPhase; detail?: string; now: number }
  | { type: 'completed'; conversationId: string; botId: string; failedError?: string; now?: number }
  | { type: 'clear_error'; conversationId: string }
  | { type: 'clear_all' };

export const INITIAL_BOT_TURN_ACTIVITY_STATE: BotTurnActivityState = {
  active: {},
  lastError: {},
};

function normalizePhase(raw: unknown): BotTurnPhase {
  if (raw === 'writing' || raw === 'tool' || raw === 'thinking') {
    return raw;
  }
  return 'thinking';
}

export function botTurnActivityReducer(
  state: BotTurnActivityState,
  action: BotTurnActivityAction,
): BotTurnActivityState {
  switch (action.type) {
    case 'started': {
      const existing = state.active[action.conversationId] ?? [];
      const nextList = [
        ...existing.filter((item) => item.botId !== action.botId),
        {
          conversationId: action.conversationId,
          botId: action.botId,
          phase: 'thinking' as const,
          startedAt: action.now,
        },
      ];
      const nextErrors = { ...state.lastError };
      delete nextErrors[action.conversationId];
      return {
        active: { ...state.active, [action.conversationId]: nextList },
        lastError: nextErrors,
      };
    }
    case 'activity': {
      const existing = state.active[action.conversationId] ?? [];
      const prev = existing.find((item) => item.botId === action.botId);
      const updated: ActiveBotTurn = {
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
      if (nextActive === state.active && nextErrors === state.lastError) {
        return state;
      }
      return { active: nextActive, lastError: nextErrors };
    }
    case 'clear_error': {
      if (!state.lastError[action.conversationId]) return state;
      const nextErrors = { ...state.lastError };
      delete nextErrors[action.conversationId];
      return { ...state, lastError: nextErrors };
    }
    case 'clear_all':
      return INITIAL_BOT_TURN_ACTIVITY_STATE;
    default:
      return state;
  }
}

export function useBotTurnActivity() {
  const [state, dispatch] = useReducer(botTurnActivityReducer, INITIAL_BOT_TURN_ACTIVITY_STATE);

  const handleDaemonEvent = useCallback((env: DaemonEnvelope) => {
    if (env.kind === 'stream.resync_required') {
      dispatch({ type: 'clear_all' });
      return;
    }
    const payload = env.payload ?? {};
    const conversationId = typeof payload.conversation_id === 'string' ? payload.conversation_id : '';
    const botId = typeof payload.bot_id === 'string' ? payload.bot_id : '';

    if (env.kind === 'chat.bot_turn_started' && conversationId && botId) {
      dispatch({ type: 'started', conversationId, botId, now: Date.now() });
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
      const failedError =
        payload.status === 'failed' && typeof payload.error === 'string' && payload.error.trim()
          ? payload.error.trim()
          : undefined;
      dispatch({ type: 'completed', conversationId, botId, failedError, now: Date.now() });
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

  return {
    byConversation: state.active,
    handleDaemonEvent,
    getActiveForConversation,
    getErrorForConversation,
    clearErrorForConversation,
  };
}
