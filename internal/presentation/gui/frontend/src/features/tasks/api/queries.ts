import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { KanbanBoardViewDTO } from './types';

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
