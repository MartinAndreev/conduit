import type { DaemonTransport } from '@/shared/api/http';
import type { ConversationDTO, EffectiveBotProfile, UpsertBotPayload } from '@/shared/api/types';

export function createBotsCommands(transport: DaemonTransport) {
  return {
    openGlobalHomeChat: (botId: string) =>
      transport.request<ConversationDTO>('POST', `/api/v1/bots/${encodeURIComponent(botId)}/home-chat`),
    updateBotSoul: (botId: string, content: string) =>
      transport.request<unknown>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}/soul`, { content }),
    upsertBot: (botId: string, payload: UpsertBotPayload) =>
      transport.request<EffectiveBotProfile>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}`, payload),
    setBotEnabled: (botId: string, enabled: boolean) =>
      transport.request<EffectiveBotProfile>('PATCH', `/api/v1/bots/${encodeURIComponent(botId)}/enabled`, { enabled }),
    deleteBot: (botId: string) =>
      transport.request<{ deleted: boolean }>('DELETE', `/api/v1/bots/${encodeURIComponent(botId)}`),
    updateBotMemory: (
      botId: string,
      payload: { scope: 'global' | 'project'; project_id?: string; content: string; summary?: string },
    ) => transport.request<unknown>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}/memory`, payload),
    rollbackBotMemory: (
      botId: string,
      payload: { scope: 'global' | 'project'; project_id?: string; target_version: number },
    ) => transport.request<unknown>('POST', `/api/v1/bots/${encodeURIComponent(botId)}/memory/rollback`, payload),
  };
}
