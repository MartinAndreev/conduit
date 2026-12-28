import { useMemo } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CreateOrUpdatePRPayload,
  GeneratePRDraftPayload,
  HumanMergePRPayload,
  MergeIntentPayload,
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

  const invalidateForProject = (targetProjectId: string) => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'pr-monitor', targetProjectId] });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.projectPRs(targetProjectId) });
  };

  // Every mutation captures its target projectId explicitly in variables so a
  // project switch can never retarget an in-flight or staged mutation.
  const createOrUpdate = useMutation({
    mutationFn: ({ targetProjectId, payload }: { targetProjectId: string; payload: CreateOrUpdatePRPayload }) =>
      commands!.createOrUpdatePR(targetProjectId, payload),
    onSuccess: (_data, vars) => invalidateForProject(vars.targetProjectId),
  });

  const generateDraft = useMutation({
    mutationFn: ({ targetProjectId, payload }: { targetProjectId: string; payload: GeneratePRDraftPayload }) =>
      commands!.generatePRDraft(targetProjectId, payload),
  });

  const replyComment = useMutation({
    mutationFn: ({
      targetProjectId,
      number,
      payload,
    }: {
      targetProjectId: string;
      number: number;
      payload: ReplyPRCommentPayload;
    }) => commands!.replyPRComment(targetProjectId, number, payload),
    onSuccess: (_data, vars) => invalidateForProject(vars.targetProjectId),
  });

  const prepareMergeIntent = useMutation({
    mutationFn: ({
      targetProjectId,
      number,
      payload,
    }: {
      targetProjectId: string;
      number: number;
      payload: MergeIntentPayload;
    }) => commands!.prepareMergeIntent(targetProjectId, number, payload),
  });

  const mergePR = useMutation({
    mutationFn: ({
      targetProjectId,
      number,
      payload,
    }: {
      targetProjectId: string;
      number: number;
      payload: HumanMergePRPayload;
    }) => commands!.mergePRHuman(targetProjectId, number, payload),
    onSuccess: (_data, vars) => invalidateForProject(vars.targetProjectId),
  });

  return {
    monitor: query.data ?? null,
    loading: query.isLoading || query.isFetching,
    error: query.error instanceof Error ? query.error.message : null,
    refresh: () => void query.refetch(),
    createOrUpdate,
    generateDraft,
    replyComment,
    prepareMergeIntent,
    mergePR,
  };
}
