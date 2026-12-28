import { useEffect, useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CredentialDescriptorDTO,
  OAuthSessionViewDTO,
  PluginRuntimeSnapshotDTO,
} from '@/shared/api/types';
import { createPluginsQueries } from '../api/queries';
import { createPluginsCommands, type StartOAuthOptions } from '../api/commands';

export interface PluginsPlatformUIState {
  selectedPluginId: string | null;
  editingProvider: string | null;
  accountDraft: string;
  secretDraft: string;
  oauthPromptProvider: string | null;
  oauthClientIdDraft: string;
  oauthResourceUrlDraft: string;
  activeOAuthFlow: OAuthSessionViewDTO | null;
  copiedCodeFlowId: string | null;
  customOAuthOpen: boolean;
  customProviderDraft: string;
  customResourceUrlDraft: string;
  feedbackBanner: { kind: 'success' | 'error'; message: string } | null;
}

export type PluginsPlatformAction =
  | { type: 'select_plugin'; pluginId: string | null }
  | { type: 'open_credential_editor'; provider: string; account?: string }
  | { type: 'close_credential_editor' }
  | { type: 'set_account_draft'; value: string }
  | { type: 'set_secret_draft'; value: string }
  | { type: 'open_oauth_prompt'; provider: string; resourceUrl?: string }
  | { type: 'close_oauth_prompt' }
  | { type: 'set_oauth_client_id'; value: string }
  | { type: 'set_oauth_resource_url'; value: string }
  | { type: 'set_active_oauth_flow'; flow: OAuthSessionViewDTO | null }
  | { type: 'set_copied_code'; flowId: string | null }
  | { type: 'toggle_custom_oauth' }
  | { type: 'set_custom_provider'; value: string }
  | { type: 'set_custom_resource_url'; value: string }
  | { type: 'set_feedback'; feedback: { kind: 'success' | 'error'; message: string } | null };

export const INITIAL_PLUGINS_UI_STATE: PluginsPlatformUIState = {
  selectedPluginId: null,
  editingProvider: null,
  accountDraft: '',
  secretDraft: '',
  oauthPromptProvider: null,
  oauthClientIdDraft: '',
  oauthResourceUrlDraft: '',
  activeOAuthFlow: null,
  copiedCodeFlowId: null,
  customOAuthOpen: false,
  customProviderDraft: '',
  customResourceUrlDraft: '',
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
        oauthPromptProvider: null,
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
    case 'open_oauth_prompt':
      return {
        ...state,
        oauthPromptProvider: action.provider,
        editingProvider: null,
        oauthClientIdDraft: '',
        oauthResourceUrlDraft: action.resourceUrl ?? '',
        feedbackBanner: null,
      };
    case 'close_oauth_prompt':
      return {
        ...state,
        oauthPromptProvider: null,
        oauthClientIdDraft: '',
        oauthResourceUrlDraft: '',
      };
    case 'set_oauth_client_id':
      return { ...state, oauthClientIdDraft: action.value };
    case 'set_oauth_resource_url':
      return { ...state, oauthResourceUrlDraft: action.value };
    case 'set_active_oauth_flow':
      return {
        ...state,
        activeOAuthFlow: action.flow,
        oauthPromptProvider: action.flow ? null : state.oauthPromptProvider,
        customOAuthOpen: action.flow ? false : state.customOAuthOpen,
      };
    case 'set_copied_code':
      return { ...state, copiedCodeFlowId: action.flowId };
    case 'toggle_custom_oauth':
      return {
        ...state,
        customOAuthOpen: !state.customOAuthOpen,
        feedbackBanner: null,
      };
    case 'set_custom_provider':
      return { ...state, customProviderDraft: action.value };
    case 'set_custom_resource_url':
      return { ...state, customResourceUrlDraft: action.value };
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
    void queryClient.invalidateQueries({ queryKey: daemonKeys.pmProviders() });
    void queryClient.invalidateQueries({ queryKey: ['daemon', 'kanban'] });
  };

  // Poll pending browser OAuth flow status until completed, cancelled, or failed.
  const pendingFlowId =
    state.activeOAuthFlow?.status === 'pending' ? state.activeOAuthFlow.flow_id : null;

  useEffect(() => {
    if (!api || !pendingFlowId) return;
    let cancelled = false;
    const poll = async () => {
      try {
        const view = await api.queries.getOAuthStatus(pendingFlowId);
        if (cancelled) return;
        if (view.status === 'completed') {
          dispatch({ type: 'set_active_oauth_flow', flow: null });
          invalidateAll();
          const label = view.descriptor?.label || view.provider;
          const acc = view.descriptor?.account ? ` (${view.descriptor.account})` : '';
          dispatch({
            type: 'set_feedback',
            feedback: {
              kind: 'success',
              message: `Connected ${label}${acc} via Browser OAuth — stored securely in OS Keychain`,
            },
          });
        } else if (view.status === 'failed') {
          dispatch({ type: 'set_active_oauth_flow', flow: null });
          dispatch({
            type: 'set_feedback',
            feedback: {
              kind: 'error',
              message: view.error || `Browser sign-in failed for ${view.provider}`,
            },
          });
        } else if (view.status === 'cancelled') {
          dispatch({ type: 'set_active_oauth_flow', flow: null });
        }
      } catch {
        // Ignore transient poll errors while waiting for callback.
      }
    };
    const timer = window.setInterval(() => void poll(), 1200);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [api, pendingFlowId]);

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
              ? `Disconnected ${desc.label} Keychain token (reusing ${desc.cli_tool} CLI session)`
              : `Disconnected ${desc.label} from OS Keychain`,
        },
      });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const startOAuthMutation = useMutation({
    mutationFn: ({ provider, opts }: { provider: string; opts?: StartOAuthOptions }) =>
      api!.commands.startOAuth(provider, { open_browser: true, ...opts }),
    onSuccess: (flow) => {
      dispatch({ type: 'set_feedback', feedback: null });
      dispatch({ type: 'set_active_oauth_flow', flow });
    },
    onError: (err: Error) => {
      dispatch({ type: 'set_feedback', feedback: { kind: 'error', message: err.message } });
    },
  });

  const cancelOAuthMutation = useMutation({
    mutationFn: (flowId: string) => api!.commands.cancelOAuth(flowId),
    onSuccess: () => {
      dispatch({ type: 'set_active_oauth_flow', flow: null });
      dispatch({
        type: 'set_feedback',
        feedback: { kind: 'success', message: 'Cancelled pending browser sign-in.' },
      });
    },
    onError: () => {
      dispatch({ type: 'set_active_oauth_flow', flow: null });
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
    deleteCredentialMutation.isPending ||
    startOAuthMutation.isPending ||
    cancelOAuthMutation.isPending;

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
    startOAuth: (provider: string, opts?: StartOAuthOptions) =>
      api && startOAuthMutation.mutate({ provider, opts }),
    cancelOAuth: (flowId: string) => api && cancelOAuthMutation.mutate(flowId),
  };
}
