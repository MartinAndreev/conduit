import { useCallback, useEffect, useMemo, useReducer, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import type { CreateTerminalPayload, TerminalFrameDTO, TerminalSessionDTO } from '@/shared/api/types';
import { daemonKeys } from '@/shared/api/keys';
import { createTerminalQueries } from '../api/queries';
import { createTerminalCommands } from '../api/commands';

export interface TerminalTabsUIState {
  activeTabId: string | null;
  renamingTabId: string | null;
  renameDraft: string;
  presetMenuOpen: boolean;
  connectionState: 'idle' | 'connecting' | 'live' | 'disconnected' | 'exited' | 'error';
  errorMessage: string | null;
  autoCreatedScopes: Record<string, boolean>;
}

export type TerminalTabsUIAction =
  | { type: 'select_tab'; id: string | null }
  | { type: 'start_rename'; id: string; currentName: string }
  | { type: 'set_rename_draft'; value: string }
  | { type: 'cancel_rename' }
  | { type: 'toggle_preset_menu' }
  | { type: 'close_preset_menu' }
  | { type: 'set_connection_state'; state: TerminalTabsUIState['connectionState']; error?: string | null }
  | { type: 'mark_scope_autocreated'; scopeKey: string };

export const initialTerminalTabsUIState: TerminalTabsUIState = {
  activeTabId: null,
  renamingTabId: null,
  renameDraft: '',
  presetMenuOpen: false,
  connectionState: 'idle',
  errorMessage: null,
  autoCreatedScopes: {},
};

export function terminalTabsReducer(
  state: TerminalTabsUIState,
  action: TerminalTabsUIAction,
): TerminalTabsUIState {
  switch (action.type) {
    case 'select_tab':
      return {
        ...state,
        activeTabId: action.id,
        renamingTabId: null,
        presetMenuOpen: false,
        errorMessage: null,
      };
    case 'start_rename':
      return {
        ...state,
        renamingTabId: action.id,
        renameDraft: action.currentName,
      };
    case 'set_rename_draft':
      return { ...state, renameDraft: action.value };
    case 'cancel_rename':
      return { ...state, renamingTabId: null, renameDraft: '' };
    case 'toggle_preset_menu':
      return { ...state, presetMenuOpen: !state.presetMenuOpen };
    case 'close_preset_menu':
      return { ...state, presetMenuOpen: false };
    case 'set_connection_state':
      return {
        ...state,
        connectionState: action.state,
        errorMessage: action.error !== undefined ? action.error : state.errorMessage,
      };
    case 'mark_scope_autocreated':
      return {
        ...state,
        autoCreatedScopes: { ...state.autoCreatedScopes, [action.scopeKey]: true },
      };
    default:
      return state;
  }
}

export interface TerminalStreamTransport {
  write: (data: string) => void;
  resize: (cols: number, rows: number) => void;
  close: () => void;
}

export function attachTerminalTransport(
  transport: DaemonTransport,
  terminalId: string,
  callbacks: {
    onFrame: (frame: TerminalFrameDTO) => void;
    onState: (state: TerminalTabsUIState['connectionState'], error?: string | null) => void;
  },
): TerminalStreamTransport {
  const cmds = createTerminalCommands(transport);
  const hasWailsTerminalBridge =
    typeof window !== 'undefined' &&
    Boolean(window.runtime?.EventsOn) &&
    Boolean(window.go?.main?.App?.AttachTerminal);

  if (hasWailsTerminalBridge && window.runtime?.EventsOn && window.go?.main?.App?.AttachTerminal) {
    callbacks.onState('connecting', null);
    let closed = false;
    const unsub = window.runtime.EventsOn('terminal:frame', (raw: unknown) => {
      if (closed || !raw || typeof raw !== 'object') return;
      const frame = raw as TerminalFrameDTO;
      if (frame.terminal_id !== terminalId) return;
      if (frame.type === 'exit') {
        callbacks.onState('exited', null);
      } else {
        callbacks.onState('live', null);
      }
      callbacks.onFrame(frame);
    });

    void window.go.main.App.AttachTerminal(terminalId).catch((err: unknown) => {
      if (!closed) {
        callbacks.onState('error', err instanceof Error ? err.message : 'Failed to attach terminal');
      }
    });

    return {
      write: (data: string) => {
        if (closed) return;
        const fn = window.go?.main?.App?.WriteTerminal;
        if (fn) {
          void fn(terminalId, data).catch(() => {
            void cmds.writeTerminalInput(terminalId, data);
          });
        } else {
          void cmds.writeTerminalInput(terminalId, data);
        }
      },
      resize: (cols: number, rows: number) => {
        if (closed) return;
        const fn = window.go?.main?.App?.ResizeTerminal;
        if (fn) {
          void fn(terminalId, cols, rows).catch(() => {
            void cmds.resizeTerminal(terminalId, cols, rows);
          });
        } else {
          void cmds.resizeTerminal(terminalId, cols, rows);
        }
      },
      close: () => {
        if (closed) return;
        closed = true;
        unsub?.();
        void window.go?.main?.App?.DetachTerminal?.(terminalId);
      },
    };
  }

  // Browser / --serve / Tailscale PWA direct bidirectional WebSocket transport.
  let ws: WebSocket | null = null;
  let closed = false;
  let receivedExit = false;
  callbacks.onState('connecting', null);

  void transport
    .issueWSTicket()
    .then(({ ticket }) => {
      if (closed) return;
      const rawBase = transport.wsBaseURL || transport.baseURL || window.location.origin;
      const wsBase = rawBase.replace(/^https:/, 'wss:').replace(/^http:/, 'ws:').replace(/\/+$/, '');
      const url = `${wsBase}/api/v1/terminals/${encodeURIComponent(terminalId)}/ws?ticket=${encodeURIComponent(ticket)}`;
      const sock = new WebSocket(url);
      ws = sock;
      sock.onopen = () => {
        if (!closed) callbacks.onState('live', null);
      };
      sock.onmessage = (ev) => {
        if (closed || typeof ev.data !== 'string') return;
        try {
          const frame = JSON.parse(ev.data) as TerminalFrameDTO;
          if (frame.type === 'exit') {
            receivedExit = true;
            callbacks.onState('exited', null);
          }
          callbacks.onFrame(frame);
        } catch {
          // ignore malformed frame
        }
      };
      sock.onerror = () => {
        if (!closed) callbacks.onState('error', 'Terminal WebSocket connection error');
      };
      sock.onclose = () => {
        if (!closed && !receivedExit) {
          callbacks.onState('disconnected', 'Terminal stream disconnected (PTY may still be running)');
        }
      };
    })
    .catch((err: unknown) => {
      if (!closed) {
        callbacks.onState('error', err instanceof Error ? err.message : 'Failed to issue WS ticket');
      }
    });

  return {
    write: (data: string) => {
      if (closed) return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }));
      } else {
        void cmds.writeTerminalInput(terminalId, data);
      }
    },
    resize: (cols: number, rows: number) => {
      if (closed) return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols, rows }));
      } else {
        void cmds.resizeTerminal(terminalId, cols, rows);
      }
    },
    close: () => {
      closed = true;
      if (ws) {
        ws.close();
        ws = null;
      }
    },
  };
}

export interface UseTerminalTabsOptions {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  mockTabs?: TerminalSessionDTO[];
}

export function useTerminalTabs({
  transport,
  projectId,
  threadId,
  worktreeId,
  mockTabs,
}: UseTerminalTabsOptions) {
  const [state, dispatch] = useReducer(terminalTabsReducer, initialTerminalTabsUIState);
  const queryClient = useQueryClient();
  const api = useMemo(
    () =>
      transport
        ? { queries: createTerminalQueries(transport), commands: createTerminalCommands(transport) }
        : null,
    [transport],
  );
  const scopeKey = `${projectId ?? ''}:${threadId ?? ''}:${worktreeId ?? ''}`;
  const tabsKey = daemonKeys.terminals(projectId ?? '', threadId, worktreeId);

  const listQuery = useQuery({
    queryKey: tabsKey,
    enabled: Boolean(api && projectId),
    queryFn: async () => {
      const resp = await api!.queries.listTerminals(projectId!, threadId, worktreeId);
      return resp.terminals ?? [];
    },
    staleTime: 3_000,
  });

  const tabs: TerminalSessionDTO[] = api && projectId ? (listQuery.data ?? []) : (mockTabs ?? []);

  // Keep activeTabId pointed at an existing tab when tabs change.
  const activeTab = tabs.find((t) => t.id === state.activeTabId) ?? tabs[0] ?? null;

  useEffect(() => {
    if (activeTab && activeTab.id !== state.activeTabId) {
      dispatch({ type: 'select_tab', id: activeTab.id });
    } else if (!activeTab && state.activeTabId !== null) {
      dispatch({ type: 'select_tab', id: null });
    }
  }, [activeTab, state.activeTabId]);

  const createMutation = useMutation({
    mutationFn: async (payload: Partial<CreateTerminalPayload>) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      const resp = await api.commands.createTerminal(projectId, {
        thread_id: threadId,
        worktree_id: worktreeId,
        ...payload,
      });
      return resp.terminal;
    },
    onSuccess: (created) => {
      queryClient.setQueryData<TerminalSessionDTO[]>(tabsKey, (prev) => {
        const list = prev ?? [];
        return list.some((t) => t.id === created.id) ? list : [...list, created];
      });
      dispatch({ type: 'select_tab', id: created.id });
    },
    onError: (err) => {
      dispatch({
        type: 'set_connection_state',
        state: 'error',
        error: err instanceof Error ? err.message : 'Failed to create terminal tab',
      });
    },
  });

  const closeMutation = useMutation({
    mutationFn: async (terminalId: string) => {
      if (!api) return;
      await api.commands.closeTerminal(terminalId);
    },
    onSuccess: (_data, terminalId) => {
      queryClient.setQueryData<TerminalSessionDTO[]>(tabsKey, (prev) =>
        (prev ?? []).filter((t) => t.id !== terminalId),
      );
    },
  });

  const updateMutation = useMutation({
    mutationFn: async (args: { id: string; name?: string; shared_with_bots?: boolean }) => {
      if (!api) throw new Error('Daemon unavailable');
      const resp = await api.commands.updateTerminal(args.id, {
        name: args.name,
        shared_with_bots: args.shared_with_bots,
      });
      return resp.terminal;
    },
    onSuccess: (updated) => {
      queryClient.setQueryData<TerminalSessionDTO[]>(tabsKey, (prev) =>
        (prev ?? []).map((t) => (t.id === updated.id ? updated : t)),
      );
      dispatch({ type: 'cancel_rename' });
    },
  });

  // Auto-open one initial shell tab the first time the user visits Terminal for a scope.
  const creatingInitialRef = useRef(false);
  useEffect(() => {
    if (!api || !projectId || !listQuery.isFetched || listQuery.isFetching) return;
    if (tabs.length > 0 || state.autoCreatedScopes[scopeKey] || creatingInitialRef.current) return;
    creatingInitialRef.current = true;
    dispatch({ type: 'mark_scope_autocreated', scopeKey });
    createMutation.mutate(
      { name: 'shell', shared_with_bots: true },
      {
        onSettled: () => {
          creatingInitialRef.current = false;
        },
      },
    );
  }, [api, createMutation, listQuery.isFetched, listQuery.isFetching, projectId, scopeKey, state.autoCreatedScopes, tabs.length]);

  const handleCreateTab = useCallback(
    (name?: string) => {
      dispatch({ type: 'close_preset_menu' });
      createMutation.mutate({ name, shared_with_bots: true });
    },
    [createMutation],
  );

  const handleCloseTab = useCallback(
    (id: string) => {
      closeMutation.mutate(id);
    },
    [closeMutation],
  );

  const handleToggleShared = useCallback(
    (tab: TerminalSessionDTO) => {
      updateMutation.mutate({ id: tab.id, shared_with_bots: !tab.shared_with_bots });
    },
    [updateMutation],
  );

  const handleCommitRename = useCallback(() => {
    if (!state.renamingTabId) return;
    const clean = state.renameDraft.trim();
    if (!clean) {
      dispatch({ type: 'cancel_rename' });
      return;
    }
    updateMutation.mutate({ id: state.renamingTabId, name: clean });
  }, [state.renameDraft, state.renamingTabId, updateMutation]);

  return {
    state,
    dispatch,
    tabs,
    activeTab,
    isLoading: listQuery.isLoading,
    isCreating: createMutation.isPending,
    handleCreateTab,
    handleCloseTab,
    handleToggleShared,
    handleCommitRename,
  };
}
