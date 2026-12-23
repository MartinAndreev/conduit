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

export type BotTurnActivityState = Record<string, ActiveBotTurn[]>;

export type BotTurnActivityAction =
  | { type: 'started'; conversationId: string; botId: string; now: number }
  | { type: 'activity'; conversationId: string; botId: string; phase: BotTurnPhase; detail?: string; now: number }
  | { type: 'completed'; conversationId: string; botId: string }
  | { type: 'clear_all' };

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
      const existing = state[action.conversationId] ?? [];
      const nextList = [
        ...existing.filter((item) => item.botId !== action.botId),
        {
          conversationId: action.conversationId,
          botId: action.botId,
          phase: 'thinking' as const,
          startedAt: action.now,
        },
      ];
      return { ...state, [action.conversationId]: nextList };
    }
    case 'activity': {
      const existing = state[action.conversationId] ?? [];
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
      return { ...state, [action.conversationId]: nextList };
    }
    case 'completed': {
      const existing = state[action.conversationId];
      if (!existing || existing.length === 0) return state;
      const filtered = existing.filter((item) => item.botId !== action.botId);
      if (filtered.length === existing.length) return state;
      if (filtered.length === 0) {
        const rest = { ...state };
        delete rest[action.conversationId];
        return rest;
      }
      return { ...state, [action.conversationId]: filtered };
    }
    case 'clear_all':
      return {};
    default:
      return state;
  }
}

export function useBotTurnActivity() {
  const [byConversation, dispatch] = useReducer(botTurnActivityReducer, {});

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
      dispatch({ type: 'completed', conversationId, botId });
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
      return byConversation[conversationId] ?? [];
    },
    [byConversation],
  );

  return {
    byConversation,
    handleDaemonEvent,
    getActiveForConversation,
  };
}
