import type { AddressingMode, GroupChatDefaultsDTO } from '@/shared/api/types';

export interface AddressingChoice {
  mode: AddressingMode;
  botId: string;
}

export type AddressingDecisionKind = 'as_configured' | 'bot_missing' | 'bot_not_member';

export function addressingChoice(
  settings?: GroupChatDefaultsDTO | { default_addressing: string; default_bot_id?: string } | null,
): AddressingChoice {
  const mode = settings?.default_addressing;
  return {
    mode: mode === 'default_bot' || mode === 'explicit_only' ? mode : 'all',
    botId: settings?.default_bot_id ?? '',
  };
}

/**
 * Mirrors the daemon's DecideDefaultAddressing rule, to show a fallback to all.
 * An empty memberIds list means the chat does not restrict its members.
 */
export function decideAddressing(
  choice: AddressingChoice,
  availableBotIds: string[],
  memberIds: string[],
): AddressingDecisionKind {
  if (choice.mode !== 'default_bot') return 'as_configured';
  if (!availableBotIds.includes(choice.botId)) return 'bot_missing';
  if (memberIds.length > 0 && !memberIds.includes(choice.botId)) return 'bot_not_member';
  return 'as_configured';
}
