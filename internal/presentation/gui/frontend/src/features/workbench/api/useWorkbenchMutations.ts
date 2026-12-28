import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { WorkbenchClient } from './client';
import type {
  AutoApproveRuleDTO,
  EffectiveBotProfile,
  ModelSelectionDTO,
  NoteDTO,
  RegisterProjectPayload,
  TodoDTO,
  UpdateProjectSettingsPayload,
  UpsertBotPayload,
} from '@/shared/api/types';
import { daemonKeys } from '@/shared/api/keys';

export function useWorkbenchMutations(client: WorkbenchClient | null) {
  const queryClient = useQueryClient();

  const invalidateCore = () => {
    void queryClient.invalidateQueries({ queryKey: daemonKeys.bots() });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.projects() });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'threads'] });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.approvals() });
    void queryClient.invalidateQueries({ queryKey: daemonKeys.notifications() });
  };

  const invalidateThread = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
  };

  const invalidateBotHome = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'bot-home'] });
  };

  const setBotEnabled = useMutation({
    mutationFn: ({ botId, enabled }: { botId: string; enabled: boolean }) =>
      client!.commands.setBotEnabled(botId, enabled),
    onSuccess: invalidateCore,
  });

  const setAllBuiltinsEnabled = useMutation({
    mutationFn: ({ bots, enabled }: { bots: EffectiveBotProfile[]; enabled: boolean }) => {
      const builtins = bots.filter((b) => b.is_builtin ?? b.primary_source === 'builtin');
      return Promise.all(builtins.map((b) => client!.commands.setBotEnabled(b.id, enabled)));
    },
    onSuccess: invalidateCore,
  });

  const upsertBot = useMutation({
    mutationFn: ({ botId, payload }: { botId: string; payload: UpsertBotPayload }) =>
      client!.commands.upsertBot(botId, payload),
    onSuccess: invalidateCore,
  });

  const deleteBot = useMutation({
    mutationFn: (botId: string) => client!.commands.deleteBot(botId),
    onSuccess: invalidateCore,
  });

  const registerProject = useMutation({
    mutationFn: async (payload: RegisterProjectPayload) => {
      const outcome = await client!.commands.registerProject(payload);
      if (outcome.kind === 'rejected') {
        throw new Error(outcome.reason || outcome.directory?.cause || 'Project registration rejected');
      }
      return outcome;
    },
    onSuccess: invalidateCore,
  });

  const updateProjectSettings = useMutation({
    mutationFn: ({ projectId, payload }: { projectId: string; payload: UpdateProjectSettingsPayload }) =>
      client!.commands.updateProjectSettings(projectId, payload),
    onSuccess: () => {
      invalidateCore();
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'kanban'] });
    },
  });

  const addAutoApproveRule = useMutation({
    mutationFn: ({ projectId, rule }: { projectId: string; rule: AutoApproveRuleDTO }) =>
      client!.commands.addAutoApproveRule(projectId, rule),
    onSuccess: () => {
      invalidateCore();
    },
  });

  const createThread = useMutation({
    mutationFn: async ({
      projectId,
      title,
      activeBots,
      defaultAddressing,
      defaultBotId,
    }: {
      projectId: string;
      title: string;
      activeBots?: string[];
      defaultAddressing?: import('@/shared/api/types').AddressingMode;
      defaultBotId?: string;
    }) => {
      const created = await client!.commands.createThread(projectId, { title, kind: 'free' });
      const threadId = created?.thread?.id;
      if (threadId && ((activeBots && activeBots.length > 0) || defaultAddressing)) {
        await client!.commands.updateThreadSettings(projectId, threadId, {
          active_bots: activeBots,
          replace_active_bots: Boolean(activeBots && activeBots.length > 0),
          // Left out, the thread keeps the global setting.
          ...(defaultAddressing && {
            default_addressing: defaultAddressing,
            default_bot_id: defaultAddressing === 'default_bot' ? defaultBotId : '',
          }),
        });
      }
      return created;
    },
    onSuccess: invalidateCore,
  });

  const archiveThread = useMutation({
    mutationFn: ({ projectId, threadId }: { projectId: string; threadId: string }) =>
      client!.commands.archiveThread(projectId, threadId),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: daemonKeys.all }),
    meta: { errorTitle: 'Could not archive the thread' },
  });

  const sendMessage = useMutation({
    mutationFn: ({
      conversationId,
      content,
      attachmentIds,
    }: {
      conversationId: string;
      content: string;
      attachmentIds?: string[];
    }) => client!.commands.sendMessage(conversationId, { content, attachment_ids: attachmentIds }),
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.chatMessages(variables.conversationId) });
      invalidateThread();
      invalidateBotHome();
    },
  });

  const stopConversation = useMutation({
    mutationFn: (conversationId: string) => client!.commands.stopConversation(conversationId),
  });

  const setConversationModel = useMutation({
    mutationFn: ({
      conversationId,
      selection,
    }: {
      conversationId: string;
      selection: ModelSelectionDTO;
    }) => client!.commands.setConversationModel(conversationId, selection),
    onSuccess: (data, variables) => {
      queryClient.setQueryData(daemonKeys.conversationModel(variables.conversationId), data);
      void queryClient.invalidateQueries({ queryKey: daemonKeys.conversationContext(variables.conversationId) });
      void queryClient.invalidateQueries({ queryKey: daemonKeys.chatMessages(variables.conversationId) });
    },
  });

  const resetConversationModel = useMutation({
    mutationFn: (conversationId: string) => client!.commands.resetConversationModel(conversationId),
    onSuccess: (data, conversationId) => {
      queryClient.setQueryData(daemonKeys.conversationModel(conversationId), data);
      void queryClient.invalidateQueries({ queryKey: daemonKeys.conversationContext(conversationId) });
      void queryClient.invalidateQueries({ queryKey: daemonKeys.chatMessages(conversationId) });
    },
  });

  const compactConversation = useMutation({
    mutationFn: ({
      conversationId,
      botId,
    }: {
      conversationId: string;
      botId?: string;
    }) =>
      client!.commands.compactConversation(conversationId, {
        ...(botId ? { bot_id: botId } : {}),
        announce: true,
      }),
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({
        queryKey: daemonKeys.conversationContext(variables.conversationId),
      });
      void queryClient.invalidateQueries({
        queryKey: daemonKeys.chatMessages(variables.conversationId),
      });
    },
  });

  const uploadAttachment = useMutation({
    mutationFn: ({
      conversationId,
      fileName,
      mediaType,
      dataBase64,
    }: {
      conversationId: string;
      fileName: string;
      mediaType: string;
      dataBase64: string;
    }) =>
      client!.commands.uploadAttachment(conversationId, {
        file_name: fileName,
        media_type: mediaType,
        data_base64: dataBase64,
      }),
  });

  const pauseThread = useMutation({
    mutationFn: ({ projectId, threadId }: { projectId: string; threadId: string }) =>
      client!.commands.pauseThreadChat(projectId, threadId),
    onSuccess: invalidateThread,
  });

  const resumeThread = useMutation({
    mutationFn: ({ projectId, threadId }: { projectId: string; threadId: string }) =>
      client!.commands.resumeThreadChat(projectId, threadId),
    onSuccess: invalidateThread,
  });

  const updateThreadSettings = useMutation({
    mutationFn: ({
      projectId,
      threadId,
      payload,
    }: {
      projectId: string;
      threadId: string;
      payload: import('@/shared/api/types').UpdateThreadSettingsPayload;
    }) => client!.commands.updateThreadSettings(projectId, threadId, payload),
    onSuccess: invalidateThread,
  });

  const approveCard = useMutation({
    mutationFn: (id: string) => client!.commands.approveCard(id),
    onSuccess: invalidateCore,
  });

  const dismissCard = useMutation({
    mutationFn: (id: string) => client!.commands.dismissCard(id),
    onSuccess: invalidateCore,
  });

  const markNotificationRead = useMutation({
    mutationFn: (id: string) => client!.commands.markNotificationRead(id),
    onSuccess: invalidateCore,
  });

  const dismissNotification = useMutation({
    mutationFn: (id: string) => client!.commands.dismissNotification(id),
    onSuccess: invalidateCore,
  });

  const updateBotSoul = useMutation({
    mutationFn: ({ botId, content }: { botId: string; content: string }) =>
      client!.commands.updateBotSoul(botId, content),
    onSuccess: invalidateCore,
  });

  const updateBotMemory = useMutation({
    mutationFn: ({
      botId,
      scope,
      projectId,
      content,
      summary,
    }: {
      botId: string;
      scope: 'global' | 'project';
      projectId?: string;
      content: string;
      summary: string;
    }) =>
      client!.commands.updateBotMemory(botId, {
        scope,
        project_id: scope === 'project' ? projectId : undefined,
        content,
        summary,
      }),
    onSuccess: invalidateBotHome,
  });

  const rollbackBotMemory = useMutation({
    mutationFn: ({
      botId,
      scope,
      projectId,
      version,
    }: {
      botId: string;
      scope: 'global' | 'project';
      projectId?: string;
      version: number;
    }) =>
      client!.commands.rollbackBotMemory(botId, {
        scope,
        project_id: scope === 'project' ? projectId : undefined,
        target_version: version,
      }),
    onSuccess: invalidateBotHome,
  });

  const createTodo = useMutation({
    mutationFn: ({ projectId, threadId, title }: { projectId: string; threadId: string; title: string }) =>
      client!.commands.createTodo(projectId, threadId, { title }),
    onSuccess: invalidateThread,
  });

  const toggleTodo = useMutation({
    mutationFn: ({ projectId, threadId, todo }: { projectId: string; threadId: string; todo: TodoDTO }) =>
      client!.commands.updateTodo(projectId, threadId, todo.ID, {
        status: todo.Status === 'done' ? 'pending' : 'done',
        expected_version: todo.Version,
      }),
    onSuccess: invalidateThread,
  });

  const deleteTodo = useMutation({
    mutationFn: ({ projectId, threadId, todoId }: { projectId: string; threadId: string; todoId: string }) =>
      client!.commands.deleteTodo(projectId, threadId, todoId),
    onSuccess: invalidateThread,
  });

  const createNote = useMutation({
    mutationFn: ({
      projectId,
      threadId,
      title,
      content,
    }: {
      projectId: string;
      threadId: string;
      title: string;
      content: string;
    }) => client!.commands.createNote(projectId, { thread_id: threadId, title, content }),
    onSuccess: invalidateThread,
  });

  const updateNote = useMutation({
    mutationFn: ({
      projectId,
      note,
      title,
      content,
    }: {
      projectId: string;
      note: NoteDTO;
      title: string;
      content: string;
    }) =>
      client!.commands.updateNote(projectId, note.ID, {
        title,
        content,
        pinned: note.Pinned,
        expected_version: note.Version,
      }),
    onSuccess: invalidateThread,
  });

  return {
    setBotEnabled,
    setAllBuiltinsEnabled,
    upsertBot,
    deleteBot,
    registerProject,
    updateProjectSettings,
    addAutoApproveRule,
    createThread,
    archiveThread,
    sendMessage,
    stopConversation,
    setConversationModel,
    resetConversationModel,
    compactConversation,
    uploadAttachment,
    pauseThread,
    resumeThread,
    updateThreadSettings,
    approveCard,
    dismissCard,
    markNotificationRead,
    dismissNotification,
    updateBotSoul,
    updateBotMemory,
    rollbackBotMemory,
    createTodo,
    toggleTodo,
    deleteTodo,
    createNote,
    updateNote,
  };
}
