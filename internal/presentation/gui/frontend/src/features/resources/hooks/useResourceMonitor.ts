import { useEffect, useMemo, useReducer, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CleanupCandidateDTO,
  CleanupJobDTO,
  ResourceSnapshotDTO,
  StartCleanupPayload,
} from '@/shared/api/types';
import { pushToast } from '@/shared/ui/toast';
import { createResourcesQueries } from '../api/queries';
import { createResourcesCommands } from '../api/commands';

export type ResourceMonitorTab = 'resources' | 'ptys' | 'cleanup';

export interface ResourceMonitorState {
  open: boolean;
  activeTab: ResourceMonitorTab;
  collapsedIds: Record<string, boolean>;
  stoppingId: string | null;
  selectedCleanupKeys: Record<string, boolean>;
  deleteBranches: boolean;
  forceDirty: boolean;
  activeJobId: string | null;
  progressModalOpen: boolean;
}

export type ResourceMonitorAction =
  | { type: 'toggle_open' }
  | { type: 'set_open'; open: boolean }
  | { type: 'set_tab'; tab: ResourceMonitorTab }
  | { type: 'toggle_node'; id: string }
  | { type: 'set_stopping'; id: string | null }
  | { type: 'toggle_cleanup_key'; key: string }
  | { type: 'set_cleanup_selection'; keys: string[] }
  | { type: 'set_delete_branches'; value: boolean }
  | { type: 'set_force_dirty'; value: boolean }
  | { type: 'open_cleanup_job'; jobId: string }
  | { type: 'run_cleanup_in_background' }
  | { type: 'reopen_progress_modal' }
  | { type: 'close_progress_modal'; clearJob?: boolean };

export function cleanupCandidateKey(c: Pick<CleanupCandidateDTO, 'project_id' | 'worktree_id'>): string {
  return `${c.project_id}::${c.worktree_id}`;
}

export function resourceMonitorReducer(
  state: ResourceMonitorState,
  action: ResourceMonitorAction,
): ResourceMonitorState {
  switch (action.type) {
    case 'toggle_open':
      return { ...state, open: !state.open };
    case 'set_open':
      return state.open === action.open ? state : { ...state, open: action.open };
    case 'set_tab':
      return { ...state, activeTab: action.tab };
    case 'toggle_node':
      return {
        ...state,
        collapsedIds: {
          ...state.collapsedIds,
          [action.id]: !state.collapsedIds[action.id],
        },
      };
    case 'set_stopping':
      return { ...state, stoppingId: action.id };
    case 'toggle_cleanup_key': {
      const next = { ...state.selectedCleanupKeys };
      if (next[action.key]) {
        delete next[action.key];
      } else {
        next[action.key] = true;
      }
      return { ...state, selectedCleanupKeys: next };
    }
    case 'set_cleanup_selection': {
      const next: Record<string, boolean> = {};
      for (const k of action.keys) next[k] = true;
      return { ...state, selectedCleanupKeys: next };
    }
    case 'set_delete_branches':
      return { ...state, deleteBranches: action.value };
    case 'set_force_dirty':
      return { ...state, forceDirty: action.value };
    case 'open_cleanup_job':
      return {
        ...state,
        open: false,
        activeJobId: action.jobId,
        progressModalOpen: true,
        selectedCleanupKeys: {},
      };
    case 'run_cleanup_in_background':
      return { ...state, progressModalOpen: false };
    case 'reopen_progress_modal':
      return { ...state, open: false, progressModalOpen: true };
    case 'close_progress_modal':
      return {
        ...state,
        progressModalOpen: false,
        activeJobId: action.clearJob ? null : state.activeJobId,
      };
    default:
      return state;
  }
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(0)} KB`;
  const mb = kb / 1024;
  if (mb < 1024) return `${mb >= 100 ? mb.toFixed(0) : mb.toFixed(1)} MB`;
  const gb = mb / 1024;
  return `${gb.toFixed(2)} GB`;
}

export function formatAgeDays(ageDays: number): string {
  if (!Number.isFinite(ageDays) || ageDays <= 0) return 'today';
  if (ageDays === 1) return '1d ago';
  return `${ageDays}d ago`;
}

export interface UseResourceMonitorOptions {
  transport?: DaemonTransport | null;
  mockSnapshot?: ResourceSnapshotDTO | null;
  mockCandidates?: CleanupCandidateDTO[] | null;
  mockActiveJob?: CleanupJobDTO | null;
  initialOpen?: boolean;
  initialTab?: ResourceMonitorTab;
}

export function useResourceMonitor({
  transport,
  mockSnapshot,
  mockCandidates,
  mockActiveJob,
  initialOpen = false,
  initialTab = 'resources',
}: UseResourceMonitorOptions) {
  const [state, dispatch] = useReducer(resourceMonitorReducer, {
    open: initialOpen,
    activeTab: initialTab,
    collapsedIds: {},
    stoppingId: null,
    selectedCleanupKeys: {},
    deleteBranches: true,
    forceDirty: false,
    activeJobId: mockActiveJob?.id ?? null,
    progressModalOpen: false,
  });
  const queryClient = useQueryClient();
  const notifiedJobRef = useRef<string | null>(null);

  const api = useMemo(
    () =>
      transport
        ? { queries: createResourcesQueries(transport), commands: createResourcesCommands(transport) }
        : null,
    [transport],
  );

  // Strictly on-demand: only queries & refreshes while the popover is open.
  const snapshotQuery = useQuery<ResourceSnapshotDTO>({
    queryKey: daemonKeys.systemResources(),
    enabled: Boolean(api && state.open && !mockSnapshot),
    queryFn: () => api!.queries.getSnapshot(),
    refetchInterval: state.open ? 4000 : false,
    staleTime: 2000,
  });

  // Strictly on-demand: scans cleanup candidates only when Cleanup tab is open.
  const candidatesQuery = useQuery<CleanupCandidateDTO[]>({
    queryKey: daemonKeys.cleanupCandidates(),
    enabled: Boolean(api && state.open && state.activeTab === 'cleanup' && !mockCandidates),
    queryFn: async () => (await api!.queries.listCleanupCandidates()).candidates ?? [],
    staleTime: 5000,
  });

  // Active cleanup job tracking (WS pushes updates immediately; 1s fallback poll only while running).
  const activeJobQuery = useQuery<CleanupJobDTO>({
    queryKey: daemonKeys.cleanupJob(state.activeJobId ?? ''),
    enabled: Boolean(api && state.activeJobId && !mockActiveJob),
    queryFn: () => api!.queries.getCleanupJob(state.activeJobId!),
    refetchInterval: (q) => (q.state.data?.status === 'running' ? 1000 : false),
    staleTime: 500,
  });

  const snapshot = mockSnapshot ?? snapshotQuery.data ?? null;
  const candidates = mockCandidates ?? candidatesQuery.data ?? [];
  const activeJob = mockActiveJob ?? activeJobQuery.data ?? null;

  // Notify once when a background cleanup job completes while modal is closed.
  useEffect(() => {
    if (!activeJob || activeJob.status === 'running') return;
    if (notifiedJobRef.current === activeJob.id) return;
    notifiedJobRef.current = activeJob.id;

    void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.cleanupCandidates() });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'worktrees'] });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });

    if (!state.progressModalOpen) {
      if (activeJob.failed > 0) {
        pushToast({
          title: `Cleanup finished (${activeJob.deleted}/${activeJob.total} deleted, ${activeJob.failed} failed)`,
          variant: 'error',
          durationMs: 4500,
        });
      } else {
        pushToast({
          title: `Cleaned up ${activeJob.deleted} workspace${activeJob.deleted === 1 ? '' : 's'}`,
          variant: 'info',
          durationMs: 3500,
        });
      }
    }
  }, [activeJob, queryClient, state.progressModalOpen]);

  const closePTYMutation = useMutation({
    mutationFn: async (terminalId: string) => {
      if (!api) return;
      dispatch({ type: 'set_stopping', id: `pty:${terminalId}` });
      await api.commands.closeTerminal(terminalId);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
      void queryClient.invalidateQueries({ queryKey: ['daemon', 'terminals'] });
      pushToast({ title: 'Terminal closed', variant: 'info', durationMs: 2000 });
    },
    onError: (err) => {
      pushToast({
        title: 'Failed to close terminal',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    },
    onSettled: () => dispatch({ type: 'set_stopping', id: null }),
  });

  const evictSessionMutation = useMutation({
    mutationFn: async (input: { nodeId: string; conversationId: string; botId: string }) => {
      if (!api) return;
      dispatch({ type: 'set_stopping', id: input.nodeId });
      await api.commands.evictSession(input.conversationId, input.botId);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.systemResources() });
      pushToast({ title: 'Agent session stopped', variant: 'info', durationMs: 2000 });
    },
    onError: (err) => {
      pushToast({
        title: 'Failed to stop agent session',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    },
    onSettled: () => dispatch({ type: 'set_stopping', id: null }),
  });

  const startCleanupMutation = useMutation({
    mutationFn: async (payload: StartCleanupPayload) => {
      if (!api) throw new Error('Daemon unavailable');
      return api.commands.startBulkCleanup(payload);
    },
    onSuccess: (job) => {
      notifiedJobRef.current = null;
      queryClient.setQueryData(daemonKeys.cleanupJob(job.id), job);
      dispatch({ type: 'open_cleanup_job', jobId: job.id });
    },
    onError: (err) => {
      pushToast({
        title: 'Failed to start workspace cleanup',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    },
  });

  return {
    state,
    dispatch,
    snapshot,
    candidates,
    activeJob,
    isLoading: snapshotQuery.isLoading,
    isFetching: snapshotQuery.isFetching || candidatesQuery.isFetching,
    isLoadingCandidates: candidatesQuery.isLoading,
    isStartingCleanup: startCleanupMutation.isPending,
    error: snapshotQuery.error instanceof Error ? snapshotQuery.error.message : null,
    refresh: () => {
      void snapshotQuery.refetch();
      if (state.activeTab === 'cleanup') void candidatesQuery.refetch();
    },
    closePTY: (terminalId: string) => closePTYMutation.mutate(terminalId),
    evictSession: (nodeId: string, conversationId: string, botId: string) =>
      evictSessionMutation.mutate({ nodeId, conversationId, botId }),
    startCleanup: (payload: StartCleanupPayload) => startCleanupMutation.mutate(payload),
  };
}
