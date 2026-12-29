import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  GroupChatDefaultsDTO,
  ChatMessageDTO,
  ConversationContextViewDTO,
  ConversationModelViewDTO,
  SlashCommandItem,
  ThreadSettingsDTO,
} from '@/shared/api/types';

export interface ChatMessagesPageDTO {
  messages: ChatMessageDTO[];
  has_more?: boolean;
  oldest_seq?: number;
}

export type InlineVisualKind = 'html' | 'chart' | 'diagram' | 'gallery' | 'table' | 'mockup';

export interface InlineVisualDTO {
  id: string;
  revision: string;
  project_id?: string;
  thread_id?: string;
  bot_id?: string;
  title: string;
  kind: InlineVisualKind;
  html: string;
  has_local_images: boolean;
  static_links?: string[];
  size_bytes: number;
  created_at: string;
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
    getVisual: (visualId: string) =>
      transport.request<InlineVisualDTO>('GET', `/api/v1/visuals/${encodeURIComponent(visualId)}`),
    getConversationModel: (conversationId: string) =>
      transport.request<ConversationModelViewDTO>(
        'GET',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/model`,
      ),
    getConversationContext: (conversationId: string) =>
      transport.request<ConversationContextViewDTO>(
        'GET',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/context`,
      ),
  };
}

export function useChatDefaults(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.chatDefaults(),
    enabled: Boolean(transport),
    queryFn: () => transport!.request<GroupChatDefaultsDTO>('GET', '/api/v1/chat/defaults'),
  });
}
