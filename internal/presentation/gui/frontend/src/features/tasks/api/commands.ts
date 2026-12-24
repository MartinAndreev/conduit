import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CreateKanbanCardInput,
  KanbanBoardViewDTO,
  KanbanCardDTO,
  MoveKanbanCardInput,
  OpenKanbanCardThreadInput,
  OpenKanbanCardThreadResponse,
  UpdateKanbanCardInput,
} from './types';

export function createKanbanCommands(transport: DaemonTransport) {
  return {
    createCard: (input: CreateKanbanCardInput) =>
      transport.request<KanbanCardDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(input.projectId)}/kanban/cards`,
        {
          key: input.key,
          title: input.title,
          description: input.description,
          status: input.status,
          priority: input.priority,
          labels: input.labels,
          assignee: input.assignee,
          external_provider: input.external_provider,
          external_id: input.external_id,
          external_url: input.external_url,
        },
      ),
    updateCard: (input: UpdateKanbanCardInput) =>
      transport.request<KanbanCardDTO>(
        'PATCH',
        `/api/v1/projects/${encodeURIComponent(input.projectId)}/kanban/cards/${encodeURIComponent(input.cardId)}`,
        {
          title: input.title,
          description: input.description,
          status: input.status,
          priority: input.priority,
          position: input.position,
          labels: input.labels,
          has_labels: input.has_labels,
          assignee: input.assignee,
          external_provider: input.external_provider,
          external_id: input.external_id,
          external_url: input.external_url,
          expected_version: input.expected_version,
        },
      ),
    moveCard: (input: MoveKanbanCardInput) =>
      transport.request<KanbanCardDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(input.projectId)}/kanban/cards/${encodeURIComponent(input.cardId)}/move`,
        {
          status: input.status,
          position: input.position ?? 0,
          expected_version: input.expected_version ?? 0,
        },
      ),
    deleteCard: (projectId: string, cardId: string) =>
      transport.request<{ deleted: boolean; id: string }>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/kanban/cards/${encodeURIComponent(cardId)}`,
      ),
    openThread: (input: OpenKanbanCardThreadInput) =>
      transport.request<OpenKanbanCardThreadResponse>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(input.projectId)}/kanban/cards/${encodeURIComponent(input.cardId)}/open-thread`,
        {
          title: input.title,
          external_provider: input.external_provider,
          external_id: input.external_id,
        },
      ),
  };
}

export function useKanbanMutations(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();

  const invalidateKanban = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
  };

  const createCard = useMutation({
    mutationFn: async (input: CreateKanbanCardInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createKanbanCommands(transport).createCard(input);
    },
    onSuccess: invalidateKanban,
  });

  const updateCard = useMutation({
    mutationFn: async (input: UpdateKanbanCardInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createKanbanCommands(transport).updateCard(input);
    },
    onSuccess: invalidateKanban,
  });

  const moveCard = useMutation({
    mutationFn: async (input: MoveKanbanCardInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createKanbanCommands(transport).moveCard(input);
    },
    onMutate: async (input) => {
      await queryClient.cancelQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
      const previous = queryClient.getQueriesData<KanbanBoardViewDTO | null>({
        queryKey: [...daemonKeys.all, 'kanban'],
      });
      for (const [key, data] of previous) {
        if (!data) continue;
        queryClient.setQueryData<KanbanBoardViewDTO>(key, {
          ...data,
          cards: data.cards.map((c) =>
            c.id === input.cardId && c.project_id === input.projectId
              ? { ...c, status: input.status, position: input.position ?? c.position }
              : c,
          ),
        });
      }
      return { previous };
    },
    onError: (_err, _vars, ctx) => {
      if (ctx?.previous) {
        for (const [key, data] of ctx.previous) {
          queryClient.setQueryData(key, data);
        }
      }
    },
    onSettled: invalidateKanban,
  });

  const deleteCard = useMutation({
    mutationFn: async ({ projectId, cardId }: { projectId: string; cardId: string }) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createKanbanCommands(transport).deleteCard(projectId, cardId);
    },
    onSuccess: invalidateKanban,
  });

  const openThread = useMutation({
    mutationFn: async (input: OpenKanbanCardThreadInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createKanbanCommands(transport).openThread(input);
    },
    onSuccess: () => {
      invalidateKanban();
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'threads'] });
    },
  });

  return {
    createCard,
    updateCard,
    moveCard,
    deleteCard,
    openThread,
  };
}
