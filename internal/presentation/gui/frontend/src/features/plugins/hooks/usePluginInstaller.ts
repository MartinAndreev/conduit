import { useMemo, useReducer } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { Locale, PluginUpdateCheckDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { createPluginsCommands } from '../api/commands';
import { INITIAL_INSTALLER_STATE, installProblemOf, pluginInstallerReducer } from '../model/installer';

export type PluginInstallerController = ReturnType<typeof usePluginInstaller>;

/** Installs, updates and removes plugins, and links the folder of an author. */
export function usePluginInstaller({ transport, locale }: { transport: DaemonTransport | null; locale: Locale }) {
  const queryClient = useQueryClient();
  const [state, dispatch] = useReducer(pluginInstallerReducer, INITIAL_INSTALLER_STATE);
  const commands = useMemo(() => (transport ? createPluginsCommands(transport) : null), [transport]);
  const text = (key: string, values?: Record<string, string | number>) => t(locale, `plugins.${key}`, values);

  // One action at a time, so one mutation runs them all and `variables` says which one it is.
  const { mutate, mutateAsync, isPending, variables } = useMutation({
    // The panel shows the problem in the words of the user.
    meta: { suppressErrorToast: true },
    mutationFn: ({ run }: { name: string; pluginId?: string; run: () => Promise<void> }) => run(),
    onMutate: () => dispatch({ type: 'started' }),
    onError: (error) => dispatch({ type: 'failed', problem: installProblemOf(locale, error) }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() }),
  });

  const checkNotice = (checks: PluginUpdateCheckDTO[]) => {
    if (checks.length === 0) return text('updates.noneFromGit');
    const found = checks.filter(({ state: result }) => result === 'available' || result === 'waiting').length;
    const failed = checks.filter(({ state: result }) => result === 'failed').length;
    const parts = [found > 0 && text('updates.found', { count: found }), failed > 0 && text('updates.failed', { count: failed })];
    return parts.filter(Boolean).join('. ') || text('updates.none');
  };

  return {
    state,
    dispatch,
    ready: Boolean(commands),
    busy: isPending,
    isRunning: (name: string, pluginId?: string) =>
      isPending && variables?.name === name && variables.pluginId === pluginId,
    preview: () =>
      commands &&
      mutate({
        name: 'preview',
        run: async () => {
          const staged = await commands.previewInstall(state.address.trim(), state.version.trim());
          dispatch({ type: 'staged', staged });
        },
      }),
    install: () => {
      const { staged } = state;
      if (!commands || !staged) return;
      mutate({
        name: 'install',
        run: async () => {
          const { id, name, version } = await commands.installPlugin(staged);
          dispatch({ type: 'done', pluginId: id, notice: text('install.done', { name, version }) });
        },
      });
    },
    cancelInstall: () => {
      const { staged } = state;
      dispatch({ type: 'close_staged' });
      // Without this the daemon deletes the files by itself, only later.
      if (staged) void commands?.cancelInstall(staged.install_id).catch(() => {});
    },
    checkUpdates: () =>
      commands &&
      mutate({
        name: 'check',
        run: async () => {
          const checks = (await commands.checkPluginUpdates()).updates ?? [];
          dispatch({ type: 'checked', checks, notice: checkNotice(checks) });
        },
      }),
    update: (pluginId: string) =>
      commands &&
      mutate({
        name: 'update',
        pluginId,
        run: async () => {
          const { state: result, plugin } = await commands.updatePlugin(pluginId);
          const { name, version } = plugin;
          dispatch({
            type: 'done',
            pluginId,
            notice: result === 'waiting' ? null : text('updates.done', { name, version }),
          });
          if (result === 'waiting') dispatch({ type: 'review_update', plugin });
        },
      }),
    approveUpdate: () => {
      const { reviewing } = state;
      if (!commands || !reviewing) return;
      const pluginId = reviewing.plugin.id;
      mutate({
        name: 'approve_update',
        run: async () => {
          const { name, version } = await commands.approvePluginUpdate(pluginId, reviewing.preview.content_hash);
          dispatch({ type: 'done', pluginId, notice: text('updates.done', { name, version }) });
        },
      });
    },
    dropUpdate: (pluginId: string) =>
      commands &&
      mutate({
        name: 'drop_update',
        pluginId,
        run: async () => {
          const { name, version } = await commands.dropPluginUpdate(pluginId);
          dispatch({ type: 'done', pluginId, notice: text('updates.discarded', { name, version }) });
        },
      }),
    link: () =>
      commands &&
      mutate({
        name: 'link',
        run: async () => {
          const { id, name } = await commands.linkPluginFolder(state.folder.trim());
          dispatch({ type: 'done', pluginId: id, notice: text('dev.linked', { name }) });
        },
      }),
    remove: async () => {
      const { removing, deleteData } = state;
      if (!commands || !removing) return;
      const { id, name } = removing;
      const run = async () => {
        await commands.removePlugin(id, deleteData);
        dispatch({ type: 'done', pluginId: id, notice: text('remove.done', { name }) });
      };
      // The problem is already in the state, and the dialog would cover it.
      await mutateAsync({ name: 'remove', run }).catch(() => {});
    },
  };
}
