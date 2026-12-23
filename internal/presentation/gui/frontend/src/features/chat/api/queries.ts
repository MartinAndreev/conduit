import type { DaemonTransport } from '@/shared/api/http';
import type { ChatMessageDTO, SlashCommandItem, ThreadSettingsDTO } from '@/shared/api/types';

export interface ChatMessagesPageDTO {
  messages: ChatMessageDTO[];
  has_more?: boolean;
  oldest_seq?: number;
}

export function createChatQueries(transport: DaemonTransport) {
  return {
    listMessages: (conversationId: string, limit = 150) =>
      transport.request<{ messages: ChatMessageDTO[] }>(
        'GET',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/messages?limit=${limit}`,
      ),
    listMessagesPage: (conversationId: string, opts?: { beforeSeq?: number; limit?: number }) => {
      const params = new URLSearchParams({ tail: '1', limit: String(opts?.limit ?? 40) });
      if (opts?.beforeSeq && opts.beforeSeq > 0) {
        params.set('before_seq', String(opts.beforeSeq));
      }
      return transport.request<ChatMessagesPageDTO>(
        'GET',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/messages?${params}`,
      );
    },
    getThreadChatSettings: (projectId: string, threadId: string) =>
      transport.request<ThreadSettingsDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/settings`,
      ),
    listSlashCommands: (mode: string, projectId?: string, prefix?: string) => {
      const params = new URLSearchParams();
      if (mode) params.set('mode', mode);
      if (projectId) params.set('project_id', projectId);
      if (prefix) params.set('prefix', prefix);
      return transport.request<{ commands: SlashCommandItem[] }>('GET', `/api/v1/chat/slash-commands?${params}`);
    },
  };
}
