import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  KanbanBoardViewDTO,
  PMProviderStatusDTO,
  PMStoryDetailDTO,
} from './types';

export function createKanbanQueries(transport: DaemonTransport) {
  return {
    getBoard: (opts?: { projectId?: string; provider?: string; includeExternal?: boolean }) => {
      const qs = new URLSearchParams();
      if (opts?.projectId && opts.projectId !== 'all') {
        qs.set('project_id', opts.projectId);
      }
      if (opts?.provider && opts.provider !== 'all' && opts.provider !== 'local') {
        qs.set('provider', opts.provider);
      }
      if (opts?.includeExternal === false) {
        qs.set('include_external', 'false');
      }
      const suffix = qs.toString() ? `?${qs.toString()}` : '';
      return transport.request<KanbanBoardViewDTO>('GET', `/api/v1/kanban/board${suffix}`);
    },
  };
}

export function createPMQueries(transport: DaemonTransport) {
  return {
    listProviders: () =>
      transport.request<{ providers: PMProviderStatusDTO[] }>('GET', '/api/v1/pm/providers'),
    getStory: (opts: { provider: string; storyId: string; projectId?: string }) => {
      const qs = new URLSearchParams({
        provider: opts.provider,
        story_id: opts.storyId,
      });
      if (opts.projectId) {
        qs.set('project_id', opts.projectId);
      }
      return transport.request<PMStoryDetailDTO>('GET', `/api/v1/pm/story?${qs.toString()}`);
    },
  };
}

export function useKanbanBoard(
  transport: DaemonTransport | null | undefined,
  projectId: string = 'all',
) {
  return useQuery({
    queryKey: daemonKeys.kanbanBoard(projectId),
    queryFn: async () => {
      if (!transport) {
        return null;
      }
      return createKanbanQueries(transport).getBoard({
        projectId: projectId === 'all' ? undefined : projectId,
        includeExternal: true,
      });
    },
    enabled: Boolean(transport),
    staleTime: 10_000,
  });
}

export function usePMProviders(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.pmProviders(),
    queryFn: async () => {
      if (!transport) return [];
      const res = await createPMQueries(transport).listProviders();
      return res.providers ?? [];
    },
    enabled: Boolean(transport),
    staleTime: 20_000,
  });
}

export interface PMStoryTarget {
  provider: string;
  storyId: string;
  projectId?: string;
}

export function usePMStoryDetail(
  transport: DaemonTransport | null | undefined,
  target: PMStoryTarget | null,
) {
  const provider = target?.provider ?? '';
  const storyId = target?.storyId ?? '';
  const projectId = target?.projectId ?? '';
  const isPMProvider = Boolean(provider && provider !== 'local' && storyId);

  return useQuery({
    queryKey: daemonKeys.pmStory(provider, storyId, projectId),
    queryFn: async () => {
      if (!transport || !isPMProvider) return null;
      return createPMQueries(transport).getStory({
        provider,
        storyId,
        projectId: projectId || undefined,
      });
    },
    enabled: Boolean(transport) && isPMProvider,
    staleTime: 10_000,
  });
}
