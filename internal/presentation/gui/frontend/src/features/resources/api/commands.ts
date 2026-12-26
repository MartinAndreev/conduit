import type { DaemonTransport } from '@/shared/api/http';
import type {
  AwakeStatusDTO,
  CleanupJobDTO,
  StartCleanupPayload,
  UpdateAwakePayload,
} from '@/shared/api/types';

export function createResourcesCommands(transport: DaemonTransport) {
  return {
    evictSession: (conversationId: string, botId: string) =>
      transport.request<{ evicted: number }>('POST', '/api/v1/system/resources/evict-session', {
        conversation_id: conversationId,
        bot_id: botId,
      }),
    closeTerminal: (terminalId: string) =>
      transport.request<{ closed: boolean }>(
        'DELETE',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}`,
      ),
    startBulkCleanup: (payload: StartCleanupPayload) =>
      transport.request<CleanupJobDTO>('POST', '/api/v1/worktrees/cleanup', payload),
    updateAwake: (payload: UpdateAwakePayload) =>
      transport.request<AwakeStatusDTO>('PUT', '/api/v1/system/awake', payload),
  };
}
