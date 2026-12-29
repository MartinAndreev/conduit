import { useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { PluginAccessMode, PluginConnectionDTO, PluginConnectionsSpecDTO } from '@/shared/api/types';
import { createPluginsCommands } from '../api/commands';
import { createPluginsQueries } from '../api/queries';
import { connectionDialogReducer, connectionInput, connectionProblems } from '../model/connections';

/** The named connections of one plugin and the dialog that is open for them. */
export function usePluginConnections(transport: DaemonTransport, pluginId: string, spec: PluginConnectionsSpecDTO) {
  const queryClient = useQueryClient();
  const [dialog, dispatch] = useReducer(connectionDialogReducer, null);
  const queries = useMemo(() => createPluginsQueries(transport), [transport]);
  const commands = useMemo(() => createPluginsCommands(transport), [transport]);

  const query = useQuery({
    queryKey: daemonKeys.pluginConnections(pluginId),
    queryFn: () => queries.listConnections(pluginId),
  });
  const connections = query.data?.connections ?? [];
  const refresh = () => queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() });

  const problems =
    dialog?.kind === 'edit' ? connectionProblems(spec, dialog.draft, dialog.connection, connections) : {};

  const saveMutation = useMutation({
    meta: { suppressErrorToast: true },
    // The variables have secrets, so they must not stay in the cache.
    gcTime: 0,
    mutationFn: ({ id, input }: { id?: string; input: ReturnType<typeof connectionInput> }) =>
      id ? commands.updateConnection(pluginId, id, input) : commands.createConnection(pluginId, input),
    onSuccess: () => dispatch({ type: 'close' }),
    onSettled: refresh,
  });
  const accessMutation = useMutation({
    mutationFn: ({ id, access }: { id: string; access: PluginAccessMode }) =>
      commands.setConnectionAccess(pluginId, id, access),
    onSettled: refresh,
  });
  const deleteMutation = useMutation({
    mutationFn: (id: string) => commands.deleteConnection(pluginId, id),
    onSettled: refresh,
  });

  return {
    connections,
    loading: query.isPending,
    loadError: query.error,
    dialog,
    dispatch,
    problems: dialog?.kind === 'edit' && dialog.checked ? problems : {},
    saving: saveMutation.isPending,
    saveError: saveMutation.error,
    changingAccess: accessMutation.isPending,
    openEditor: (connection?: PluginConnectionDTO) => {
      saveMutation.reset();
      dispatch(connection ? { type: 'edit', spec, connection } : { type: 'add', spec });
    },
    close: () => {
      saveMutation.reset();
      dispatch({ type: 'close' });
    },
    save: () => {
      if (dialog?.kind !== 'edit' || saveMutation.isPending) return;
      dispatch({ type: 'check' });
      if (Object.keys(problems).length > 0) return;
      saveMutation.mutate({ id: dialog.connection?.id, input: connectionInput(spec, dialog.draft) });
    },
    setAccess: (id: string, access: PluginAccessMode) => accessMutation.mutateAsync({ id, access }),
    remove: (id: string) => deleteMutation.mutateAsync(id),
  };
}
