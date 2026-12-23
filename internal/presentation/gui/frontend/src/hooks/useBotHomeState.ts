import { useEffect, useReducer } from 'react';
import type { BotMemoryDocument, EffectiveBotProfile } from '@/lib/types';

export type BotHomeSubTab = 'home_chat' | 'settings' | 'profile';

export interface BotHomeState {
  subTab: BotHomeSubTab;
  soulDraft: string;
  memoryDraft: string;
}

export type BotHomeAction =
  | { type: 'set_sub_tab'; tab: BotHomeSubTab }
  | { type: 'set_soul_draft'; value: string }
  | { type: 'set_memory_draft'; value: string };

export function botHomeReducer(state: BotHomeState, action: BotHomeAction): BotHomeState {
  switch (action.type) {
    case 'set_sub_tab':
      return { ...state, subTab: action.tab };
    case 'set_soul_draft':
      return { ...state, soulDraft: action.value };
    case 'set_memory_draft':
      return { ...state, memoryDraft: action.value };
    default:
      return state;
  }
}

export function useBotHomeState(
  bot: EffectiveBotProfile,
  memoryDoc: BotMemoryDocument | null,
  initialSubTab: BotHomeSubTab,
) {
  const [state, dispatch] = useReducer(botHomeReducer, {
    subTab: initialSubTab,
    soulDraft: bot.soul,
    memoryDraft: memoryDoc?.content ?? '',
  });

  useEffect(() => {
    dispatch({ type: 'set_sub_tab', tab: initialSubTab });
  }, [initialSubTab]);

  useEffect(() => {
    dispatch({ type: 'set_soul_draft', value: bot.soul });
  }, [bot.id, bot.soul]);

  useEffect(() => {
    dispatch({ type: 'set_memory_draft', value: memoryDoc?.content ?? '' });
  }, [memoryDoc?.bot_id, memoryDoc?.scope, memoryDoc?.version, memoryDoc?.content]);

  return { state, dispatch };
}
