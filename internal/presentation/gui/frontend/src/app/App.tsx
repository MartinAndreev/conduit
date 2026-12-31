import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { pushErrorToast, pushToast } from '@/shared/ui/toast';
import { daemonKeys } from '@/shared/api/keys';
import {
  clearLastWorkbenchSelection,
  createWorkbenchClient,
  loadLastWorkbenchSelection,
  pickSmartInitialSelection,
  saveLastWorkbenchSelection,
  useBotHomeContextQuery,
  useCoreSnapshotQuery,
  useThreadContextQuery,
  useWorkbenchMutations,
  useWorkbenchNavigation,
  WorkbenchShell,
  keptWorktreesNotice,
} from '@/features/workbench';
import { t } from '@/shared/lib/i18n';
import { useBotTurnActivity, useChatDefaults } from '@/features/chat';
import { usePluginEditorSupport } from '@/features/plugins';
import { useRemoteVoicePlayback } from '@/features/voice';
import { RemotePairingGate } from '@/features/remote';
import { useDaemonBootstrap, useDaemonEventSync } from '@/shared/api/useDaemonClient';
import { deliverPluginPanelMessage, readPluginNotification } from '@/shared/lib/pluginMessages';
import {
  allowDesktopNotifications,
  classifyDaemonNotification,
  CONDUIT_PREFS_CHANGED_EVENT,
  dispatchDesktopNotification,
  isAppWindowFocused,
  loadDesktopNotificationPrefs,
  shouldDispatchDesktopNotification,
  type DesktopNotificationCategory,
  type DesktopNotificationPrefs,
} from '@/shared/lib/desktopNotifications';
import type { DaemonEnvelope } from '@/shared/api/types';

export function App() {
  const queryClient = useQueryClient();
  const [nav, dispatch] = useWorkbenchNavigation();
  const { bootstrap, transport, bootError, refetchBootstrap } = useDaemonBootstrap();
  const client = useMemo(() => (transport ? createWorkbenchClient(transport) : null), [transport]);
  const chatDefaults = useChatDefaults(transport).data;
  // The phone app has no editor, and may not read plugins or update Conduit.
  const localTransport = bootstrap?.mode === 'remote' ? null : transport;
  usePluginEditorSupport(localTransport);

  // Sync locale from daemon bootstrap once available.
  useEffect(() => {
    if (bootstrap?.locale === 'bg' || bootstrap?.locale === 'en') {
      dispatch({ type: 'set_locale', locale: bootstrap.locale });
    }
  }, [bootstrap?.locale, dispatch]);

  const handleWSState = useCallback(
    (wsState: typeof nav.wsState) => dispatch({ type: 'set_ws_state', wsState }),
    [dispatch],
  );
  const handleWSCursor = useCallback(
    (cursor: number) => dispatch({ type: 'set_ws_cursor', cursor }),
    [dispatch],
  );

  const [isMobileViewport, setIsMobileViewport] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.innerWidth < 640 : false,
  );

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onResize = () => setIsMobileViewport(window.innerWidth < 640);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  const activeChatView = useMemo(
    () =>
      nav.railSection !== 'workspace' || (isMobileViewport && nav.mobilePane !== 'chat')
        ? ({ kind: 'other' } as const)
        : nav.activeSelection.kind === 'bot'
          ? ({ kind: 'bot', botId: nav.activeSelection.botId } as const)
          : nav.activeSelection.kind === 'thread' && nav.activeSelection.projectId && nav.activeSelection.threadId
            ? ({
                kind: 'thread',
                projectId: nav.activeSelection.projectId,
                threadId: nav.activeSelection.threadId,
              } as const)
            : ({ kind: 'other' } as const),
    [isMobileViewport, nav.mobilePane, nav.railSection, nav.activeSelection],
  );
  const botActivity = useBotTurnActivity(activeChatView);
  const { handleVoiceEvent } = useRemoteVoicePlayback(transport, bootstrap?.mode === 'remote');
  const notifyPrefsRef = useRef<DesktopNotificationPrefs>(loadDesktopNotificationPrefs());
  const recentNotifyKeysRef = useRef<Map<string, number>>(new Map());
  const botNamesRef = useRef<Record<string, string>>({});

  useEffect(() => {
    const syncPrefs = () => {
      notifyPrefsRef.current = loadDesktopNotificationPrefs();
    };
    window.addEventListener(CONDUIT_PREFS_CHANGED_EVENT, syncPrefs);
    window.addEventListener('storage', syncPrefs);
    return () => {
      window.removeEventListener(CONDUIT_PREFS_CHANGED_EVENT, syncPrefs);
      window.removeEventListener('storage', syncPrefs);
    };
  }, []);

  // Ask at the start, so that the first notification is not lost behind the question.
  useEffect(() => {
    if (!window.go?.main?.App || notifyPrefsRef.current.notifyWhen === 'never') return;
    allowDesktopNotifications().catch((err: unknown) => console.warn('Desktop notifications are off:', err));
  }, []);

  const maybeNotify = useCallback(
    (
      category: DesktopNotificationCategory,
      dedupeKey: string,
      title: string,
      subtitle: string,
      body: string,
    ) => {
      const prefs = notifyPrefsRef.current;
      if (!shouldDispatchDesktopNotification(prefs, category, isAppWindowFocused())) {
        return;
      }
      const now = Date.now();
      const prev = recentNotifyKeysRef.current.get(dedupeKey);
      if (prev && now - prev < 3000) {
        return;
      }
      recentNotifyKeysRef.current.set(dedupeKey, now);
      if (recentNotifyKeysRef.current.size > 64) {
        for (const [k, ts] of recentNotifyKeysRef.current.entries()) {
          if (now - ts > 15000) recentNotifyKeysRef.current.delete(k);
        }
      }
      dispatchDesktopNotification({
        title,
        subtitle,
        body,
        playSound: prefs.notifySound,
      }).catch((err: unknown) => console.warn('Desktop notification was not shown:', err));
    },
    [],
  );

  const handleLiveDaemonEvent = useCallback(
    (env: DaemonEnvelope) => {
      botActivity.handleDaemonEvent(env);
      handleVoiceEvent(env);
      deliverPluginPanelMessage(env);
      const notification = readPluginNotification(env);
      // Always in the window too: a plugin has no other place where the user could find it.
      if (notification && notifyPrefsRef.current.notifyPlugins) {
        pushToast({
          title: `${notification.plugin_name}: ${notification.title}`,
          description: notification.text,
          variant: notification.level === 'warning' ? 'error' : 'info',
        });
      }
      const classified = classifyDaemonNotification(env.kind, env.payload, botNamesRef.current);
      if (classified) {
        maybeNotify(
          classified.category,
          classified.dedupeKey,
          classified.title,
          classified.subtitle,
          classified.body,
        );
      }
    },
    [botActivity, handleVoiceEvent, maybeNotify],
  );

  const { reconnect } = useDaemonEventSync(
    transport,
    handleWSState,
    handleWSCursor,
    handleLiveDaemonEvent,
  );

  const core = useCoreSnapshotQuery(client, nav.quotaWindow);
  botNamesRef.current = useMemo(
    () => Object.fromEntries(core.bots.map((b) => [b.id, b.name])),
    [core.bots],
  );
  const threadCtx = useThreadContextQuery(
    client,
    nav.activeSelection,
    nav.chatMode,
    nav.activeDMBotId,
    nav.selectedFilePath,
    nav.selectedDiffPath,
    nav.activeSubChatId,
    Boolean(localTransport),
  );
  const botHome = useBotHomeContextQuery(
    client,
    nav.activeSelection,
    nav.botMemoryScope,
    core.projects[0]?.project.id,
  );
  const mutations = useWorkbenchMutations(client);

  // Restore last opened chat/bot once threads & bots have loaded, or pick the most
  // recently active thread on desktop. On mobile (<640px) with no valid saved chat,
  // stay unselected so tapping Chat shows a clean picker instead of forcing projects[0].
  useEffect(() => {
    if (!core.coreLoaded) return;
    if (nav.activeSelection.kind !== 'thread' || (nav.activeSelection.projectId && nav.activeSelection.threadId)) {
      return;
    }
    const persisted = loadLastWorkbenchSelection();
    // Never discard a persisted selection or fall back prematurely when a thread query errored.
    if (persisted && core.coreHasThreadErrors) return;

    const picked = pickSmartInitialSelection({
      projects: core.projects,
      threadsByProject: core.threadsByProject,
      bots: core.bots,
      persisted,
      isMobile: isMobileViewport,
    });
    if (!picked) {
      if (persisted && !core.coreHasThreadErrors) {
        clearLastWorkbenchSelection();
      }
      return;
    }
    if (picked.kind === 'bot') {
      dispatch({ type: 'select_initial_bot', botId: picked.botId });
    } else {
      dispatch({
        type: 'select_initial_thread',
        projectId: picked.projectId,
        threadId: picked.threadId,
        worktreeId: picked.worktreeId,
        chatMode: picked.chatMode,
        activeDMBotId: picked.activeDMBotId,
        activeSubChatId: picked.activeSubChatId,
      });
    }
  }, [
    core.bots,
    core.coreHasThreadErrors,
    core.coreLoaded,
    core.projects,
    core.threadsByProject,
    dispatch,
    isMobileViewport,
    nav.activeSelection,
  ]);

  if (bootstrap?.mode === 'remote' && !bootstrap.remote_authenticated) {
    return (
      <RemotePairingGate
        machineName={bootstrap.machine_name}
        onPaired={() => {
          void refetchBootstrap();
        }}
      />
    );
  }

  if (bootError) {
    return (
      <div className="flex h-screen w-screen items-center justify-center bg-background text-foreground p-6">
        <div className="max-w-md rounded-lg border border-destructive/40 bg-card p-5 space-y-2">
          <h1 className="text-sm font-semibold text-destructive">Conduit Daemon Unreachable</h1>
          <p className="text-xs text-muted-foreground">{bootError}</p>
        </div>
      </div>
    );
  }

  const activeThreadSelection = nav.activeSelection.kind === 'thread' ? nav.activeSelection : null;
  const activeBotSelection = nav.activeSelection.kind === 'bot' ? nav.activeSelection : null;
  const effectiveChatThreadId = activeThreadSelection
    ? nav.chatMode === 'group' && nav.activeSubChatId
      ? `${activeThreadSelection.threadId}__sub__${nav.activeSubChatId}`
      : activeThreadSelection.threadId
    : '';
  const sendMutationError =
    mutations.sendMessage.error instanceof Error ? mutations.sendMessage.error.message : null;
  const modelSwitchError =
    mutations.setConversationModel.error instanceof Error
      ? mutations.setConversationModel.error.message
      : mutations.resetConversationModel.error instanceof Error
        ? mutations.resetConversationModel.error.message
        : mutations.compactConversation.error instanceof Error
          ? mutations.compactConversation.error.message
          : null;
  const compactingTarget = mutations.compactConversation.isPending
    ? (mutations.compactConversation.variables?.botId ?? '__all__')
    : null;
  const threadChatError =
    botActivity.getErrorForConversation(threadCtx.conversation?.id) ??
    (activeThreadSelection ? (sendMutationError ?? modelSwitchError) : null);
  const botHomeChatError =
    botActivity.getErrorForConversation(botHome.botHomeConv?.id) ??
    (activeBotSelection ? (sendMutationError ?? modelSwitchError) : null);

  return (
    <TooltipProvider delayDuration={200}>
      <WorkbenchShell
        daemonTransport={transport}
        updatesTransport={localTransport}
        chatDefaults={chatDefaults}
        machineName={bootstrap?.machine_name}
        locale={nav.locale}
        onChangeLocale={(locale) => dispatch({ type: 'set_locale', locale })}
        wsState={nav.wsState}
        wsCursor={nav.wsCursor}
        onReconnectWS={reconnect}
        health={core.health}
        startup={core.startup}
        railSection={nav.railSection}
        onSelectRailSection={(section) => dispatch({ type: 'set_rail_section', section })}
        mobilePane={nav.mobilePane}
        onChangeMobilePane={(pane) => dispatch({ type: 'set_mobile_pane', pane })}
        projects={core.projects}
        threadsByProject={core.threadsByProject}
        worktreesByProject={core.worktreesByProject}
        prsByProject={core.prsByProject}
        bots={core.bots}
        botUnreadCounts={botActivity.botUnreadCounts}
        botLastSnippet={botActivity.botLastSnippet}
        botWorkingIds={botActivity.botWorkingIds}
        threadUnreadCounts={botActivity.threadUnreadCounts}
        threadWorkingKeys={botActivity.threadWorkingKeys}
        groups={core.groups}
        skills={
          activeBotSelection && botHome.botSkills.length > 0
            ? botHome.botSkills
            : core.skills
        }
        harnessesCatalog={core.harnessesCatalog}
        onRefreshHarnesses={() => void core.refetchHarnessesCatalog()}
        conversationModel={threadCtx.conversationModel}
        botHomeModel={botHome.botHomeModel}
        switchingModel={
          mutations.setConversationModel.isPending || mutations.resetConversationModel.isPending
        }
        onSelectConversationModel={(selection) => {
          const convId = threadCtx.conversation?.id;
          if (!client || !convId) return;
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          return mutations.setConversationModel.mutateAsync({ conversationId: convId, selection });
        }}
        onResetConversationModel={() => {
          const convId = threadCtx.conversation?.id;
          if (!client || !convId) return;
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          return mutations.resetConversationModel.mutateAsync(convId);
        }}
        onSelectBotHomeModel={(selection) => {
          const convId = botHome.botHomeConv?.id;
          if (!client || !convId) return;
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          return mutations.setConversationModel.mutateAsync({ conversationId: convId, selection });
        }}
        onResetBotHomeModel={() => {
          const convId = botHome.botHomeConv?.id;
          if (!client || !convId) return;
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          return mutations.resetConversationModel.mutateAsync(convId);
        }}
        conversationContext={threadCtx.conversationContext}
        botHomeContext={botHome.botHomeContext}
        compactingTarget={compactingTarget}
        onCompactConversation={(botId) => {
          const convId = threadCtx.conversation?.id;
          if (!client || !convId) return;
          mutations.compactConversation.reset();
          return mutations.compactConversation.mutateAsync({ conversationId: convId, botId });
        }}
        onCompactBotHome={(botId) => {
          const convId = botHome.botHomeConv?.id;
          if (!client || !convId) return;
          mutations.compactConversation.reset();
          return mutations.compactConversation.mutateAsync({ conversationId: convId, botId });
        }}
        activeSelection={nav.activeSelection}
        initialBotSubTab={nav.botSubTab}
        onSelectThread={(projectId, threadId, worktreeId) => {
          if (projectId && threadId) {
            saveLastWorkbenchSelection({ kind: 'thread', projectId, threadId, worktreeId, chatMode: 'group' });
          }
          dispatch({ type: 'select_thread', projectId, threadId, worktreeId });
        }}
        onSelectBot={(botId, initialTab) => {
          if (botId) {
            saveLastWorkbenchSelection({ kind: 'bot', botId });
          }
          dispatch({ type: 'select_bot', botId, initialTab });
        }}
        onOpenBotsDirectory={() => dispatch({ type: 'open_bots_directory' })}
        onToggleBotEnabled={(botId, enabled) => {
          if (client) mutations.setBotEnabled.mutate({ botId, enabled });
        }}
        onToggleAllBuiltins={(enabled) => {
          if (client) mutations.setAllBuiltinsEnabled.mutate({ bots: core.bots, enabled });
        }}
        onSaveBotProfile={async (botId, payload) => {
          if (!client) return;
          const updated = await mutations.upsertBot.mutateAsync({ botId, payload });
          if (updated?.id && updated.id !== botId) {
            dispatch({ type: 'select_bot', botId: updated.id, initialTab: 'settings' });
          }
        }}
        onCreateBot={(botId, payload) => {
          if (!client) return;
          mutations.upsertBot.mutate(
            { botId, payload },
            { onSuccess: () => dispatch({ type: 'select_bot', botId, initialTab: 'settings' }) },
          );
        }}
        onDeleteOrResetBot={(botId) => {
          if (!client) return;
          mutations.deleteBot.mutate(botId, {
            onSuccess: () => dispatch({ type: 'open_bots_directory' }),
          });
        }}
        onCreateProject={async ({
          path,
          name,
          selectedBotIds,
          initialThreadTitle,
          defaultAddressing,
          defaultBotId,
          createIfMissing,
          initGit,
        }) => {
          if (!client) return;
          const outcome = await mutations.registerProject.mutateAsync({
            path,
            name,
            create_if_missing: createIfMissing,
            init_git: initGit,
          });
          const projectId = outcome.project.id;
          const projectName = outcome.project.name;

          // Sync project membership for all enabled bots.
          const enabledBots = core.bots.filter((b) => b.enabled);
          const membershipUpdates: Array<Promise<unknown>> = [];
          for (const bot of enabledBots) {
            const shouldInclude = selectedBotIds.includes(bot.id);
            const currentExcluded = bot.excluded_projects ?? [];
            const isCurrentlyExcluded = currentExcluded.includes(projectId);
            if (!shouldInclude && !isCurrentlyExcluded) {
              membershipUpdates.push(
                mutations.upsertBot.mutateAsync({
                  botId: bot.id,
                  payload: { excluded_projects: Array.from(new Set([...currentExcluded, projectId])) },
                }),
              );
            } else if (shouldInclude) {
              const resetScope =
                bot.project_scope && bot.project_scope !== 'all' && bot.project_scope !== projectId ? '' : undefined;
              if (isCurrentlyExcluded || resetScope !== undefined) {
                membershipUpdates.push(
                  mutations.upsertBot.mutateAsync({
                    botId: bot.id,
                    payload: {
                      excluded_projects: currentExcluded.filter((id) => id !== projectId),
                      ...(resetScope !== undefined ? { project_scope: resetScope } : {}),
                    },
                  }),
                );
              }
            }
          }
          if (membershipUpdates.length > 0) {
            await Promise.all(membershipUpdates);
          }

          if (initialThreadTitle?.trim()) {
            const created = await mutations.createThread.mutateAsync({
              projectId,
              title: initialThreadTitle.trim(),
              activeBots: selectedBotIds,
              defaultAddressing,
              defaultBotId,
            });
            if (created?.thread?.id) {
              dispatch({
                type: 'select_thread',
                projectId,
                threadId: created.thread.id,
                worktreeId: created.thread.integration_worktree_id || undefined,
              });
              dispatch({ type: 'select_chat_mode', mode: 'group' });
            }
          }

          return { projectName };
        }}
        onLoadProjectSettings={async (projectId) => {
          if (!client) return { project_id: projectId };
          const res = await client.queries.getProjectSettings(projectId);
          return res.settings ?? { project_id: projectId };
        }}
        onSaveProjectSettings={async ({
          projectId,
          displayName,
          defaultBaseBranch,
          setupCommand,
          pmMappings,
          autoApproveRules,
          selectedBotIds,
        }) => {
          if (!client) return;
          await mutations.updateProjectSettings.mutateAsync({
            projectId,
            payload: {
              display_name: displayName || undefined,
              default_base_branch: defaultBaseBranch || undefined,
              setup_command: setupCommand || undefined,
              pm_mappings: pmMappings,
              auto_approve_rules: autoApproveRules,
            },
          });

          const enabledBots = core.bots.filter((b) => b.enabled);
          const membershipUpdates: Array<Promise<unknown>> = [];
          for (const bot of enabledBots) {
            const shouldInclude = selectedBotIds.includes(bot.id);
            const currentExcluded = bot.excluded_projects ?? [];
            const isCurrentlyExcluded = currentExcluded.includes(projectId);
            if (!shouldInclude && !isCurrentlyExcluded) {
              membershipUpdates.push(
                mutations.upsertBot.mutateAsync({
                  botId: bot.id,
                  payload: { excluded_projects: Array.from(new Set([...currentExcluded, projectId])) },
                }),
              );
            } else if (shouldInclude) {
              const resetScope =
                bot.project_scope && bot.project_scope !== 'all' && bot.project_scope !== projectId ? '' : undefined;
              if (isCurrentlyExcluded || resetScope !== undefined) {
                membershipUpdates.push(
                  mutations.upsertBot.mutateAsync({
                    botId: bot.id,
                    payload: {
                      excluded_projects: currentExcluded.filter((id) => id !== projectId),
                      ...(resetScope !== undefined ? { project_scope: resetScope } : {}),
                    },
                  }),
                );
              }
            }
          }
          if (membershipUpdates.length > 0) {
            await Promise.all(membershipUpdates);
          }
        }}
        onUnregisterProject={async (projectId) => {
          if (!client) return;
          await client.commands.unregisterProject(projectId);
          await queryClient.invalidateQueries({ queryKey: daemonKeys.all });
          if (nav.activeSelection.kind === 'thread' && nav.activeSelection.projectId === projectId) {
            clearLastWorkbenchSelection();
            dispatch(isMobileViewport ? { type: 'clear_selection' } : { type: 'open_bots_directory' });
          }
          pushToast({ title: 'Project removed from Conduit', variant: 'success' });
        }}
        onArchiveThread={async (projectId, threadId) => {
          if (!client) return;
          const archived = await mutations.archiveThread.mutateAsync({ projectId, threadId });
          if (
            nav.activeSelection.kind === 'thread' &&
            nav.activeSelection.projectId === projectId &&
            nav.activeSelection.threadId === threadId
          ) {
            clearLastWorkbenchSelection();
            dispatch(isMobileViewport ? { type: 'clear_selection' } : { type: 'open_bots_directory' });
          }
          const notice = keptWorktreesNotice(archived.kept_worktrees, nav.locale);
          if (notice) pushToast({ ...notice, variant: 'info', durationMs: 20_000 });
          else pushToast({ title: t(nav.locale, 'archive.done'), variant: 'success' });
        }}
        onCreateThread={(projectId) => {
          if (!client) return;
          const title = window.prompt('New thread title:');
          if (title?.trim()) mutations.createThread.mutate({ projectId, title: title.trim() });
        }}
        onCreateChatRoom={async ({ projectId, title, activeBots, defaultAddressing, defaultBotId }) => {
          if (!client) return;
          const created = await mutations.createThread.mutateAsync({
            projectId,
            title,
            activeBots,
            defaultAddressing,
            defaultBotId,
          });
          if (created?.thread?.id) {
            saveLastWorkbenchSelection({
              kind: 'thread',
              projectId,
              threadId: created.thread.id,
              chatMode: 'group',
            });
            dispatch({ type: 'select_thread', projectId, threadId: created.thread.id });
            dispatch({ type: 'select_chat_mode', mode: 'group' });
          }
        }}
        chatMode={nav.chatMode}
        activeDMBotId={nav.activeDMBotId}
        activeSubChatId={nav.activeSubChatId}
        onSelectChatMode={(mode, botId, subChatId) => {
          if (
            nav.activeSelection.kind === 'thread' &&
            nav.activeSelection.projectId &&
            nav.activeSelection.threadId
          ) {
            saveLastWorkbenchSelection({
              kind: 'thread',
              projectId: nav.activeSelection.projectId,
              threadId: nav.activeSelection.threadId,
              worktreeId: nav.activeSelection.worktreeId,
              chatMode: mode,
              activeDMBotId: mode === 'thread_dm' ? botId : undefined,
              activeSubChatId: mode === 'group' ? subChatId : undefined,
            });
          }
          dispatch({ type: 'select_chat_mode', mode, botId, subChatId });
        }}
        onCreateSubChat={
          client && activeThreadSelection?.projectId && activeThreadSelection?.threadId
            ? async (title, botIds) => {
                const subId = `c_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 6)}`;
                const scopedThreadId = `${activeThreadSelection.threadId}__sub__${subId}`;
                await client.commands.openGroupChat(activeThreadSelection.projectId, scopedThreadId);
                await mutations.updateThreadSettings.mutateAsync({
                  projectId: activeThreadSelection.projectId,
                  threadId: scopedThreadId,
                  payload: {
                    active_bots: botIds,
                    replace_active_bots: true,
                  },
                });
                dispatch({ type: 'select_chat_mode', mode: 'group', subChatId: subId });
                return { id: subId, title, botIds };
              }
            : undefined
        }
        messages={threadCtx.messages}
        activeBots={botActivity.getActiveForConversation(threadCtx.conversation?.id)}
        activeTasks={botActivity.getTasksForConversation(threadCtx.conversation?.id)}
        onClearCompletedTasks={() => botActivity.clearCompletedTasks(threadCtx.conversation?.id)}
        chatError={threadChatError}
        onDismissChatError={() => {
          botActivity.clearErrorForConversation(threadCtx.conversation?.id);
          mutations.sendMessage.reset();
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          mutations.compactConversation.reset();
        }}
        hasMoreMessages={threadCtx.hasMoreMessages}
        loadingOlderMessages={threadCtx.loadingOlderMessages}
        onLoadOlderMessages={threadCtx.loadOlderMessages}
        botHomeMessages={botHome.botHomeMessages}
        botHomeActiveBots={botActivity.getActiveForConversation(botHome.botHomeConv?.id)}
        botHomeActiveTasks={botActivity.getTasksForConversation(botHome.botHomeConv?.id)}
        onClearBotHomeCompletedTasks={() => botActivity.clearCompletedTasks(botHome.botHomeConv?.id)}
        botHomeChatError={botHomeChatError}
        onDismissBotHomeChatError={() => {
          botActivity.clearErrorForConversation(botHome.botHomeConv?.id);
          mutations.sendMessage.reset();
          mutations.setConversationModel.reset();
          mutations.resetConversationModel.reset();
          mutations.compactConversation.reset();
        }}
        botHomeHasMoreMessages={botHome.botHomeHasMoreMessages}
        botHomeLoadingOlderMessages={botHome.botHomeLoadingOlderMessages}
        onLoadOlderBotHomeMessages={botHome.loadOlderBotHomeMessages}
        slashCommands={activeBotSelection ? botHome.botSlashCommands : threadCtx.slashCommands}
        threadSettings={threadCtx.threadSettings}
        pendingAttachments={nav.pendingAttachments}
        onAttachFile={(file) => {
          const convId = activeBotSelection ? botHome.botHomeConv?.id : threadCtx.conversation?.id;
          if (!client || !convId) return;
          const reader = new FileReader();
          reader.onload = () => {
            const raw = typeof reader.result === 'string' ? reader.result : '';
            const dataBase64 = raw.includes(',') ? raw.split(',')[1] : raw;
            const mediaType = file.type || 'application/octet-stream';
            mutations.uploadAttachment.mutate(
              {
                conversationId: convId,
                fileName: file.name,
                mediaType,
                dataBase64,
              },
              {
                onSuccess: (att) =>
                  dispatch({
                    type: 'add_attachment',
                    attachment: {
                      id: att.id,
                      fileName: att.file_name,
                      mediaType: att.media_type,
                      sizeBytes: att.size_bytes,
                      previewUrl: mediaType.startsWith('image/') ? raw : undefined,
                    },
                  }),
              },
            );
          };
          reader.readAsDataURL(file);
        }}
        onRemoveAttachment={(id) => dispatch({ type: 'remove_attachment', id })}
        onSendMessage={(content) => {
          if (!client || !threadCtx.conversation) return;
          botActivity.clearErrorForConversation(threadCtx.conversation.id);
          mutations.sendMessage.reset();
          const attachmentIds = nav.pendingAttachments.map((a) => a.id);
          dispatch({ type: 'clear_attachments' });
          mutations.sendMessage.mutate({
            conversationId: threadCtx.conversation.id,
            content,
            attachmentIds,
          });
        }}
        onStopGeneration={() => {
          const convId = threadCtx.conversation?.id;
          if (!client || !convId) return;
          botActivity.clearActiveForConversation(convId);
          mutations.stopConversation.mutate(convId);
        }}
        onStopBotHomeGeneration={() => {
          const convId = botHome.botHomeConv?.id;
          if (!client || !convId) return;
          botActivity.clearActiveForConversation(convId);
          mutations.stopConversation.mutate(convId);
        }}
        stoppingGeneration={mutations.stopConversation.isPending}
        onSendBrowserContext={
          client && threadCtx.conversation
            ? async ({ content, screenshotBase64, fileName }) => {
                if (!client || !threadCtx.conversation) {
                  throw new Error('Open a thread first to send browser context to Thread Chat.');
                }
                const convId = threadCtx.conversation.id;
                const attachmentIds: string[] = [];
                if (screenshotBase64) {
                  const att = await mutations.uploadAttachment.mutateAsync({
                    conversationId: convId,
                    fileName: fileName || `browser-annotation-${Date.now()}.png`,
                    mediaType: 'image/png',
                    dataBase64: screenshotBase64,
                  });
                  attachmentIds.push(att.id);
                }
                await mutations.sendMessage.mutateAsync({
                  conversationId: convId,
                  content,
                  attachmentIds,
                });
              }
            : undefined
        }
        onSendBotHomeMessage={(content) => {
          if (!client || !botHome.botHomeConv) return;
          botActivity.clearErrorForConversation(botHome.botHomeConv.id);
          mutations.sendMessage.reset();
          const attachmentIds = nav.pendingAttachments.map((a) => a.id);
          dispatch({ type: 'clear_attachments' });
          mutations.sendMessage.mutate({
            conversationId: botHome.botHomeConv.id,
            content,
            attachmentIds,
          });
        }}
        onPauseThread={() => {
          if (client && activeThreadSelection && effectiveChatThreadId) {
            mutations.pauseThread.mutate({
              projectId: activeThreadSelection.projectId,
              threadId: effectiveChatThreadId,
            });
          }
        }}
        onResumeThread={() => {
          if (client && activeThreadSelection && effectiveChatThreadId) {
            mutations.resumeThread.mutate({
              projectId: activeThreadSelection.projectId,
              threadId: effectiveChatThreadId,
            });
          }
        }}
        onUpdateThreadSettings={async (payload) => {
          if (!client || !activeThreadSelection || !effectiveChatThreadId) return;
          await mutations.updateThreadSettings.mutateAsync({
            projectId: activeThreadSelection.projectId,
            threadId: effectiveChatThreadId,
            payload,
          });
        }}
        onToggleBotInProject={async (bot, projectId, include) => {
          if (!client) return;
          const current = bot.excluded_projects ?? [];
          const nextExcluded = include
            ? current.filter((id) => id !== projectId)
            : Array.from(new Set([...current, projectId]));
          const resetScope =
            include && bot.project_scope && bot.project_scope !== 'all' && bot.project_scope !== projectId
              ? ''
              : undefined;
          await mutations.upsertBot.mutateAsync({
            botId: bot.id,
            payload: {
              excluded_projects: nextExcluded,
              ...(resetScope !== undefined ? { project_scope: resetScope } : {}),
            },
          });
        }}
        approvals={core.approvals}
        notifications={core.notifications}
        onApproveCard={(id) => {
          if (client) mutations.approveCard.mutate(id);
        }}
        onDismissCard={(id) => {
          if (client) mutations.dismissCard.mutate(id);
        }}
        onAlwaysAllowCard={async (card, rule) => {
          if (!client || !card.project_id) return;
          try {
            await mutations.addAutoApproveRule.mutateAsync({
              projectId: card.project_id,
              rule,
            });
            mutations.approveCard.mutate(card.id);
            pushToast({
              title: 'Auto-approve rule saved',
              description: `${rule.kind}: ${rule.pattern}${rule.bot_id ? ` (@${rule.bot_id})` : ' (project)'}`,
              variant: 'success',
            });
          } catch (err) {
            pushErrorToast(err, 'Failed to save auto-approve rule');
          }
        }}
        onMarkNotificationRead={(id) => {
          if (client) mutations.markNotificationRead.mutate(id);
        }}
        onDismissNotification={(id) => {
          if (client) mutations.dismissNotification.mutate(id);
        }}
        botMemoryDoc={botHome.botMemoryDoc}
        botMemoryRevisions={botHome.botMemoryRevisions}
        botMemoryScope={nav.botMemoryScope}
        onChangeBotMemoryScope={(scope) => dispatch({ type: 'set_bot_memory_scope', scope })}
        onSaveBotSoul={async (content) => {
          if (!client || !activeBotSelection) return;
          await mutations.updateBotSoul.mutateAsync({ botId: activeBotSelection.botId, content });
        }}
        onSaveBotMemory={async (content, summary) => {
          if (!client || !activeBotSelection) return;
          await mutations.updateBotMemory.mutateAsync({
            botId: activeBotSelection.botId,
            scope: nav.botMemoryScope,
            projectId: core.projects[0]?.project.id,
            content,
            summary,
          });
        }}
        onRollbackBotMemory={async (version) => {
          if (!client || !activeBotSelection) return;
          await mutations.rollbackBotMemory.mutateAsync({
            botId: activeBotSelection.botId,
            scope: nav.botMemoryScope,
            projectId: core.projects[0]?.project.id,
            version,
          });
        }}
        fileTree={threadCtx.fileTree}
        selectedFilePath={nav.selectedFilePath}
        openFileTabs={nav.openFileTabs}
        fileContent={threadCtx.fileContent}
        onSelectFile={(path) => dispatch({ type: 'select_file', path })}
        onCloseFileTab={(path) => dispatch({ type: 'close_file_tab', path })}
        onCloseOtherTabs={(keepPath) => dispatch({ type: 'close_other_tabs', keepPath })}
        changes={threadCtx.changes}
        selectedDiffPath={threadCtx.effectiveDiffPath}
        fileDiff={threadCtx.fileDiff}
        onSelectDiffFile={(path) => dispatch({ type: 'select_diff', path })}
        onRefreshFiles={() => threadCtx.refetchThreadContext()}
        onPathRenamed={(from, to) => dispatch({ type: 'path_renamed', from, to })}
        editorViewMode={nav.editorViewMode}
        onChangeEditorViewMode={(mode) => dispatch({ type: 'set_editor_mode', mode })}
        todos={threadCtx.todos}
        handovers={threadCtx.handovers}
        memoryRecords={threadCtx.memoryRecords}
        onCreateTodo={(title) => {
          if (client && activeThreadSelection) {
            mutations.createTodo.mutate({
              projectId: activeThreadSelection.projectId,
              threadId: activeThreadSelection.threadId,
              title,
            });
          }
        }}
        onToggleTodo={(todo) => {
          if (client && activeThreadSelection) {
            mutations.toggleTodo.mutate({
              projectId: activeThreadSelection.projectId,
              threadId: activeThreadSelection.threadId,
              todo,
            });
          }
        }}
        onDeleteTodo={(todoId) => {
          if (client && activeThreadSelection) {
            mutations.deleteTodo.mutate({
              projectId: activeThreadSelection.projectId,
              threadId: activeThreadSelection.threadId,
              todoId,
            });
          }
        }}
        notes={threadCtx.notes}
        onCreateNote={async (title, content) => {
          if (!client || !activeThreadSelection) return;
          await mutations.createNote.mutateAsync({
            projectId: activeThreadSelection.projectId,
            threadId: activeThreadSelection.threadId,
            title,
            content,
          });
        }}
        onUpdateNote={async (note, title, content) => {
          if (!client || !activeThreadSelection) return;
          await mutations.updateNote.mutateAsync({
            projectId: activeThreadSelection.projectId,
            note,
            title,
            content,
          });
        }}
        verifications={threadCtx.verifications}
        crossLinks={threadCtx.crossLinks}
        quota={core.quota}
        quotaWindow={nav.quotaWindow}
        onChangeQuotaWindow={(window) => dispatch({ type: 'set_quota_window', window })}
        onRefreshQuota={core.refetchQuota}
      />
    </TooltipProvider>
  );
}
