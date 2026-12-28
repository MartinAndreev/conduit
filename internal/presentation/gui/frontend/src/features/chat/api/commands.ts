import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  GroupChatDefaultsDTO,
  AttachmentDTO,
  ChatMessageDTO,
  ConversationDTO,
  ConversationModelViewDTO,
  ModelSelectionDTO,
  SuggestNextPromptDTO,
  ThreadSettingsDTO,
  UpdateThreadSettingsPayload,
} from '@/shared/api/types';

export function createChatCommands(transport: DaemonTransport) {
  return {
    openGroupChat: (projectId: string, threadId: string) =>
      transport.request<ConversationDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat`,
      ),
    openThreadDM: (projectId: string, threadId: string, botId: string) =>
      transport.request<ConversationDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/dm/${encodeURIComponent(botId)}`,
      ),
    sendMessage: (
      conversationId: string,
      payload: { content: string; attachment_ids?: string[]; author_id?: string; async?: boolean },
    ) =>
      transport.request<{ message: ChatMessageDTO }>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/messages`,
        { async: true, ...payload },
      ),
    stopConversation: (conversationId: string) =>
      transport.request<{ conversation_id: string; canceled_turns: number }>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/stop`,
      ),
    uploadAttachment: (
      conversationId: string,
      payload: { file_name: string; media_type: string; data_base64: string },
    ) =>
      transport.request<AttachmentDTO>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/attachments`,
        payload,
      ),
    pauseThreadChat: (projectId: string, threadId: string, reason = 'user_paused') =>
      transport.request<unknown>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/pause`,
        { reason },
      ),
    resumeThreadChat: (projectId: string, threadId: string) =>
      transport.request<ThreadSettingsDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/resume`,
      ),
    updateThreadSettings: (projectId: string, threadId: string, payload: UpdateThreadSettingsPayload) =>
      transport.request<ThreadSettingsDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/settings`,
        payload,
      ),
    setConversationModel: (conversationId: string, selection: ModelSelectionDTO) =>
      transport.request<ConversationModelViewDTO>(
        'PUT',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/model`,
        selection,
      ),
    resetConversationModel: (conversationId: string) =>
      transport.request<ConversationModelViewDTO>(
        'DELETE',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/model`,
      ),
    compactConversation: (
      conversationId: string,
      payload?: { bot_id?: string; keep_recent?: number; announce?: boolean },
    ) =>
      transport.request<unknown>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/compact`,
        payload ?? {},
      ),
    suggestNextPrompt: (conversationId: string) =>
      transport.request<SuggestNextPromptDTO>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/suggest-prompt`,
        {},
      ),
  };
}

export function useUpdateChatDefaults(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: GroupChatDefaultsDTO) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<GroupChatDefaultsDTO>('PUT', '/api/v1/chat/defaults', payload);
    },
    onSuccess: (data) => {
      queryClient.setQueryData(daemonKeys.chatDefaults(), data);
    },
  });
}
