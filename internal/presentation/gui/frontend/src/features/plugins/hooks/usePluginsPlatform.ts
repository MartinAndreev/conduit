import { useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CredentialDescriptorDTO,
  PluginRuntimeSnapshotDTO,
} from '@/shared/api/types';
import { createPluginsQueries } from '../api/queries';
import { createPluginsCommands } from '../api/commands';

export interface PluginsPlatformUIState {
  selectedPluginId: string | null;
  editingProvider: string | null;
  accountDraft: string;
  secretDraft: string;
  feedbackBanner: { kind: 'success' | 'error'; message: string } | null;
}

export type PluginsPlatformAction =
  | { type: 'select_plugin'; pluginId: string | null }
  | { type: 'open_credential_editor'; provider: string; account?: string }
  | { type: 'close_credential_editor' }
  | { type: 'set_account_draft'; value: string }
  | { type: 'set_secret_draft'; value: string }
  | { type: 'set_feedback'; feedback: { kind: 'success' | 'error'; message: string } | null };

export const INITIAL_PLUGINS_UI_STATE: PluginsPlatformUIState = {
  selectedPluginId: null,
  editingProvider: null,
  accountDraft: '',
  secretDraft: '',
  feedbackBanner: null,
};

export function pluginsPlatformReducer(
  state: PluginsPlatformUIState,
  action: PluginsPlatformAction,
): PluginsPlatformUIState {
  switch (action.type) {
    case 'select_plugin':
      return {
        ...state,
        selectedPluginId: state.selectedPluginId === action.pluginId ? null : action.pluginId,
      };
    case 'open_credential_editor':
      return {
        ...state,
        editingProvider: action.provider,
        accountDraft: action.account ?? '',
        secretDraft: '',
        feedbackBanner: null,
      };
    case 'close_credential_editor':
      return {
        ...state,
        editingProvider: null,
        accountDraft: '',
        secretDraft: '',
      };
    case 'set_account_draft':
      return { ...state, accountDraft: action.value };
    case 'set_secret_draft':
      return { ...state, secretDraft: action.value };
    case 'set_feedback':
      return { ...state, feedbackBanner: action.feedback };
    default:
      return state;
  }
}

export interface UsePluginsPlatformOptions {
  transport: DaemonTransport | null;
  workspaceRoot?: string;
  initialPlugins?: PluginRuntimeSnapshotDTO[];
  initialCredentials?: CredentialDescriptorDTO[];
  initialBackend?: string;
}

export function usePluginsPlatform({
  transport,
  workspaceRoot,
  initialPlugins,
  initialCredentials,
  initialBackend = 'macOS Keychain',
}: UsePluginsPlatformOptions) {
  const queryClient = useQueryClient();
  const [state, dispatch] = useReducer(pluginsPlatformReducer, INITIAL_PLUGINS_UI_STATE);

  const api = useMemo(
    () =>
      transport
        ? {
            queries: createPluginsQueries(transport),
            commands: createPluginsCommands(transport),
          }
        : null,
    [transport],
  );

  const pluginsQuery = useQuery({
    queryKey: daemonKeys.plugins(),
    queryFn: () => api!.queries.listPlugins(),
    enabled: Boolean(api),
    staleTime: 10_000,
  });

  const credentialsQuery = useQuery({
    queryKey: daemonKeys.credentials(),
    queryFn: () => api!.queries.listCredentials(),
    enabled: Boolean(api),
    staleTime: 10_000,
  });

  const invalidateAll = () => {
    void queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.credentials() });
  };

  const reloadMutation = useMutation({
    mutationFn: () => api!.commands.reloadPlugins(workspaceRoot),
    onSuccess: (res) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: {
          kind: 'success',
          message: `Discovered ${res.plugins.length} plugin(s)${res.warnings?.length ? ` (${res.warnings.length} warning)` : ''}`,
        },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const toggleMutation = useMutation({
    mutationFn: ({ pluginId, enabled }: { pluginId: string; enabled: boolean }) =>
      api!.commands.setPluginEnabled(pluginId, enabled),
    onSuccess: (snap) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: { kind: 'success', message: `${snap.name} is now ${snap.enabled ? 'enabled' : 'disabled'}` },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const trustMutation = useMutation({
    mutationFn: (pluginId: string) => api!.commands.trustPlugin(pluginId),
    onSuccess: (snap) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: { kind: 'success', message: `Trusted workspace plugin ${snap.name}. You can now enable it.` },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const restartMutation = useMutation({
    mutationFn: (pluginId: string) => api!.commands.restartPlugin(pluginId),
    onSuccess: (snap) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: { kind: 'success', message: `Restarted ${snap.name} (${snap.state})` },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const healthMutation = useMutation({
    mutationFn: (pluginId: string) => api!.commands.healthCheckPlugin(pluginId),
    onSuccess: (snap) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: {
          kind: 'success',
          message: `${snap.name} health OK (${snap.last_health_ms ?? 0}ms)`,
        },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const saveCredentialMutation = useMutation({
    mutationFn: ({ provider, account, secret }: { provider: string; account: string; secret: string }) =>
      api!.commands.saveCredential(provider, account, secret),
    onSuccess: (desc) => {
      invalidateAll();
      dispatch({ type: 'close_credential_editor' });
      dispatch({
        type: 'set_feedback',
        feedback: {
          kind: 'success',
          message: `Saved ${desc.label} token securely in ${desc.backend} (${desc.masked_hint})`,
        },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const deleteCredentialMutation = useMutation({
    mutationFn: (provider: string) => api!.commands.deleteCredential(provider),
    onSuccess: (desc) => {
      invalidateAll();
      dispatch({
        type: 'set_feedback',
        feedback: {
          kind: 'success',
          message:
            desc.source === 'cli_session'
              ? `Removed Keychain token for ${desc.label} (reusing ${desc.cli_tool} CLI session)`
              : `Removed Keychain token for ${desc.label}`,
        },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const plugins = pluginsQuery.data?.plugins ?? initialPlugins ?? [];
  const warnings = pluginsQuery.data?.warnings ?? [];
  const credentials = credentialsQuery.data?.credentials ?? initialCredentials ?? [];
  const keychainBackend = credentialsQuery.data?.backend ?? initialBackend;

  const busy =
    reloadMutation.isPending ||
    toggleMutation.isPending ||
    trustMutation.isPending ||
    restartMutation.isPending ||
    healthMutation.isPending ||
    saveCredentialMutation.isPending ||
    deleteCredentialMutation.isPending;

  return {
    state,
    dispatch,
    plugins,
    warnings,
    credentials,
    keychainBackend,
    isLoading: pluginsQuery.isLoading || credentialsQuery.isLoading,
    busy,
    hasDaemon: Boolean(api),
    reloadPlugins: () => api && reloadMutation.mutate(),
    togglePlugin: (pluginId: string, enabled: boolean) => api && toggleMutation.mutate({ pluginId, enabled }),
    trustPlugin: (pluginId: string) => api && trustMutation.mutate(pluginId),
    restartPlugin: (pluginId: string) => api && restartMutation.mutate(pluginId),
    healthCheckPlugin: (pluginId: string) => api && healthMutation.mutate(pluginId),
    saveCredential: (provider: string, account: string, secret: string) =>
      api && saveCredentialMutation.mutate({ provider, account, secret }),
    deleteCredential: (provider: string) => api && deleteCredentialMutation.mutate(provider),
  };
}
