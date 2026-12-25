import { useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { ResourceSnapshotDTO } from '@/shared/api/types';
import { pushToast } from '@/shared/ui/toast';
import { createResourcesQueries } from '../api/queries';
import { createResourcesCommands } from '../api/commands';

export type ResourceMonitorTab = 'resources' | 'ptys' | 'cleanup';

export interface ResourceMonitorState {
  open: boolean;
  activeTab: ResourceMonitorTab;
  collapsedIds: Record<string, boolean>;
  stoppingId: string | null;
}

export type ResourceMonitorAction =
  | { type: 'toggle_open' }
  | { type: 'set_open'; open: boolean }
  | { type: 'set_tab'; tab: ResourceMonitorTab }
  | { type: 'toggle_node'; id: string }
  | { type: 'set_stopping'; id: string | null };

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

export interface UseResourceMonitorOptions {
  transport?: DaemonTransport | null;
  mockSnapshot?: ResourceSnapshotDTO | null;
  initialOpen?: boolean;
  initialTab?: ResourceMonitorTab;
}

export function useResourceMonitor({
  transport,
  mockSnapshot,
  initialOpen = false,
  initialTab = 'resources',
}: UseResourceMonitorOptions) {
  const [state, dispatch] = useReducer(resourceMonitorReducer, {
    open: initialOpen,
    activeTab: initialTab,
    collapsedIds: {},
    stoppingId: null,
  });
  const queryClient = useQueryClient();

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

  const snapshot = mockSnapshot ?? snapshotQuery.data ?? null;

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

  return {
    state,
    dispatch,
    snapshot,
    isLoading: snapshotQuery.isLoading,
    isFetching: snapshotQuery.isFetching,
    error: snapshotQuery.error instanceof Error ? snapshotQuery.error.message : null,
    refresh: () => void snapshotQuery.refetch(),
    closePTY: (terminalId: string) => closePTYMutation.mutate(terminalId),
    evictSession: (nodeId: string, conversationId: string, botId: string) =>
      evictSessionMutation.mutate({ nodeId, conversationId, botId }),
  };
}
