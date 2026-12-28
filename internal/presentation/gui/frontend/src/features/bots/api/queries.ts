import type { DaemonTransport } from '@/shared/api/http';
import type {
  BotGroupDTO,
  BotMemoryDocument,
  BotMemoryRevision,
  ConversationDTO,
  EffectiveBotProfile,
  SkillDTO,
} from '@/shared/api/types';

export function createBotsQueries(transport: DaemonTransport) {
  return {
    listBots: (projectId?: string) => {
      const q = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
      return transport.request<{ bots: EffectiveBotProfile[] }>('GET', `/api/v1/bots${q}`);
    },
    listGroups: (projectId?: string) => {
      const q = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
      return transport.request<{ groups: BotGroupDTO[] }>('GET', `/api/v1/groups${q}`);
    },
    listSkills: (projectId?: string, botId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      if (botId) params.set('bot_id', botId);
      const q = params.toString();
      return transport.request<{ skills: SkillDTO[] }>('GET', `/api/v1/skills${q ? `?${q}` : ''}`);
    },
    readBotMemory: (botId: string, scope: 'global' | 'project', projectId?: string) => {
      const params = new URLSearchParams({ scope });
      if (projectId) params.set('project_id', projectId);
      return transport.request<BotMemoryDocument>('GET', `/api/v1/bots/${encodeURIComponent(botId)}/memory?${params}`);
    },
    listBotMemoryHistory: (botId: string, scope: 'global' | 'project', projectId?: string) => {
      const params = new URLSearchParams({ scope });
      if (projectId) params.set('project_id', projectId);
      return transport.request<{ revisions: BotMemoryRevision[] }>(
        'GET',
        `/api/v1/bots/${encodeURIComponent(botId)}/memory/history?${params}`,
      );
    },
    listGlobalHomeChats: () =>
      transport.request<{ conversations: ConversationDTO[] }>('GET', '/api/v1/bots/home-chats'),
  };
}
