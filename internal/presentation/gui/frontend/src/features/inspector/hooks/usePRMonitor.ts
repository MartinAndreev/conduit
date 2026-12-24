import { useMemo } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CreateOrUpdatePRPayload,
  HumanMergePRPayload,
  ReplyPRCommentPayload,
} from '@/shared/api/types';
import { createInspectorQueries } from '../api/queries';
import { createInspectorCommands } from '../api/commands';

export function usePRMonitor(
  transport: DaemonTransport | null | undefined,
  projectId: string | undefined,
  threadId: string | undefined,
  worktreeId: string | undefined,
  enabled: boolean,
) {
  const queryClient = useQueryClient();
  const queries = useMemo(() => (transport ? createInspectorQueries(transport) : null), [transport]);
  const commands = useMemo(() => (transport ? createInspectorCommands(transport) : null), [transport]);

  const query = useQuery({
    queryKey: daemonKeys.prMonitor(projectId ?? '', threadId, worktreeId),
    queryFn: () => queries!.getPRMonitor(projectId!, threadId, worktreeId),
    enabled: Boolean(enabled && queries && projectId),
    staleTime: 15_000,
    refetchOnWindowFocus: false,
  });

  const invalidatePRs = () => {
    if (!projectId) return;
    void queryClient.invalidateQueries({ queryKey: daemonKeys.prMonitor(projectId, threadId, worktreeId) });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.projectPRs(projectId) });
  };

  const createOrUpdate = useMutation({
    mutationFn: (payload: CreateOrUpdatePRPayload) => commands!.createOrUpdatePR(projectId!, payload),
    onSuccess: invalidatePRs,
  });

  const replyComment = useMutation({
    mutationFn: ({ number, payload }: { number: number; payload: ReplyPRCommentPayload }) =>
      commands!.replyPRComment(projectId!, number, payload),
    onSuccess: invalidatePRs,
  });

  const mergePR = useMutation({
    mutationFn: ({ number, payload }: { number: number; payload: HumanMergePRPayload }) =>
      commands!.mergePRHuman(projectId!, number, payload),
    onSuccess: invalidatePRs,
  });

  return {
    monitor: query.data ?? null,
    loading: query.isLoading || query.isFetching,
    error: query.error instanceof Error ? query.error.message : null,
    refresh: () => void query.refetch(),
    createOrUpdate,
    replyComment,
    mergePR,
  };
}
