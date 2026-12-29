import { useMemo, useCallback } from 'react';
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { useChatMessages } from '@/features/chat';
import type { WorkbenchClient } from './client';
import type { ActiveWorkbenchSelection } from '../hooks/useWorkbenchNavigation';
import {
  GLOBAL_GROUP_PROJECT_ID,
  type PullRequestDTO,
  type ThreadDTO,
  type WorktreeViewDTO,
} from '@/shared/api/types';
import { daemonKeys } from '@/shared/api/keys';

export function useCoreSnapshotQuery(client: WorkbenchClient | null, quotaWindow: 'day' | 'month') {
  const enabled = Boolean(client);

  const healthQuery = useQuery({
    queryKey: daemonKeys.health(),
    queryFn: () => client!.queries.health(),
    enabled,
  });

  const startupQuery = useQuery({
    queryKey: daemonKeys.startup(),
    queryFn: () => client!.queries.startup(),
    enabled,
  });

  const projectsQuery = useQuery({
    queryKey: daemonKeys.projects(),
    queryFn: async () => (await client!.queries.listProjects()).entries ?? [],
    enabled,
  });

  const botsQuery = useQuery({
    queryKey: daemonKeys.bots(),
    queryFn: async () => (await client!.queries.listBots()).bots ?? [],
    enabled,
  });

  const groupsQuery = useQuery({
    queryKey: daemonKeys.groups(),
    queryFn: async () => (await client!.queries.listGroups()).groups ?? [],
    enabled,
  });

  const skillsQuery = useQuery({
    queryKey: daemonKeys.skills(),
    queryFn: async () => (await client!.queries.listSkills()).skills ?? [],
    enabled,
  });

  const approvalsQuery = useQuery({
    queryKey: daemonKeys.approvals(),
    queryFn: async () => (await client!.queries.listApprovals()).approvals ?? [],
    enabled,
  });

  const notificationsQuery = useQuery({
    queryKey: daemonKeys.notifications(),
    queryFn: async () => (await client!.queries.listNotifications()).notifications ?? [],
    enabled,
  });

  const queryClient = useQueryClient();
  const quotaQuery = useQuery({
    queryKey: daemonKeys.quota(quotaWindow),
    queryFn: () => client!.queries.summarizeQuota(quotaWindow),
    enabled,
  });

  const refetchQuota = useCallback(async () => {
    if (!client) return;
    const fresh = await client.queries.summarizeQuota(quotaWindow, undefined, true);
    queryClient.setQueryData(daemonKeys.quota(quotaWindow), fresh);
  }, [client, quotaWindow, queryClient]);

  const harnessesCatalogQuery = useQuery({
    queryKey: daemonKeys.harnessesCatalog(),
    queryFn: async () => (await client!.queries.listHarnessesCatalog()).harnesses ?? [],
    enabled,
    staleTime: 60_000,
  });

  const projects = projectsQuery.data ?? [];

  const globalGroupChatsQuery = useQuery({
    queryKey: daemonKeys.projectThreads(GLOBAL_GROUP_PROJECT_ID),
    queryFn: async () => (await client!.queries.listThreads(GLOBAL_GROUP_PROJECT_ID)).threads ?? [],
    enabled,
  });

  const threadQueries = useQueries({
    queries: projects.map((entry) => ({
      queryKey: daemonKeys.projectThreads(entry.project.id),
      queryFn: async () => (await client!.queries.listThreads(entry.project.id)).threads ?? [],
      enabled,
    })),
  });

  const worktreeQueries = useQueries({
    queries: projects.map((entry) => ({
      queryKey: daemonKeys.projectWorktrees(entry.project.id),
      queryFn: async () => (await client!.queries.listProjectWorktrees(entry.project.id)).worktrees ?? [],
      enabled,
    })),
  });

  const prQueries = useQueries({
    queries: projects.map((entry) => ({
      queryKey: daemonKeys.projectPRs(entry.project.id),
      queryFn: async () => (await client!.queries.listPullRequests(entry.project.id)).pull_requests ?? [],
      enabled,
    })),
  });

  const threadsByProject = useMemo(() => {
    const map: Record<string, ThreadDTO[]> = {
      [GLOBAL_GROUP_PROJECT_ID]: globalGroupChatsQuery.data ?? [],
    };
    projects.forEach((entry, idx) => {
      map[entry.project.id] = threadQueries[idx]?.data ?? [];
    });
    return map;
  }, [projects, threadQueries, globalGroupChatsQuery.data]);

  const worktreesByProject = useMemo(() => {
    const map: Record<string, WorktreeViewDTO[]> = {};
    projects.forEach((entry, idx) => {
      map[entry.project.id] = worktreeQueries[idx]?.data ?? [];
    });
    return map;
  }, [projects, worktreeQueries]);

  const prsByProject = useMemo(() => {
    const map: Record<string, PullRequestDTO[]> = {};
    projects.forEach((entry, idx) => {
      map[entry.project.id] = prQueries[idx]?.data ?? [];
    });
    return map;
  }, [projects, prQueries]);

  return {
    health: healthQuery.data ?? null,
    startup: startupQuery.data ?? null,
    projects,
    threadsByProject,
    worktreesByProject,
    prsByProject,
    bots: botsQuery.data ?? [],
    groups: groupsQuery.data ?? [],
    skills: skillsQuery.data ?? [],
    approvals: approvalsQuery.data ?? [],
    notifications: notificationsQuery.data ?? [],
    quota: quotaQuery.data ?? null,
    harnessesCatalog: harnessesCatalogQuery.data ?? [],
    coreLoaded:
      projectsQuery.isSuccess &&
      botsQuery.isSuccess &&
      globalGroupChatsQuery.isSuccess &&
      threadQueries.every((q) => q.isSuccess || q.isError),
    coreHasThreadErrors: threadQueries.some((q) => q.isError),
    refetchHarnessesCatalog: () => harnessesCatalogQuery.refetch(),
    refetchQuota,
  };
}

/** The events of the daemon skip worktrees and deep folders, so the open file is read again. At most 512 KB come. */
const FOLLOW_FILE_EVERY_MS = 3000;

export function useThreadContextQuery(
  client: WorkbenchClient | null,
  selection: ActiveWorkbenchSelection,
  chatMode: 'group' | 'thread_dm',
  activeDMBotId: string | undefined,
  selectedFilePath: string | undefined,
  selectedDiffPath: string | undefined,
  activeSubChatId?: string,
  followOpenFile = false,
) {
  const isThread = selection.kind === 'thread' && Boolean(selection.projectId && selection.threadId);
  const projectId = isThread ? selection.projectId : '';
  const threadId = isThread ? selection.threadId : '';
  const worktreeId = isThread ? selection.worktreeId : undefined;
  const chatThreadId =
    chatMode === 'group' && activeSubChatId ? `${threadId}__sub__${activeSubChatId}` : threadId;

  const contextQuery = useQuery({
    queryKey: daemonKeys.threadContext(
      projectId,
      threadId,
      worktreeId,
      chatMode,
      activeDMBotId,
      activeSubChatId,
    ),
    enabled: Boolean(client) && isThread,
    queryFn: async () => {
      const convPromise =
        chatMode === 'thread_dm' && activeDMBotId
          ? client!.commands.openThreadDM(projectId, threadId, activeDMBotId)
          : client!.commands.openGroupChat(projectId, chatThreadId);

      const isGlobalRoom = projectId === GLOBAL_GROUP_PROJECT_ID;
      if (isGlobalRoom) {
        const [convRes, settingsRes, slashRes] = await Promise.allSettled([
          convPromise,
          client!.queries.getThreadChatSettings(projectId, chatThreadId),
          client!.queries.listSlashCommands(chatMode, ''),
        ]);
        return {
          conversation: convRes.status === 'fulfilled' ? convRes.value : null,
          threadSettings: settingsRes.status === 'fulfilled' ? settingsRes.value : null,
          slashCommands: slashRes.status === 'fulfilled' ? slashRes.value.commands ?? [] : [],
          fileTree: null,
          changes: null,
          todos: [],
          handovers: [],
          memoryRecords: [],
          notes: [],
          verifications: [],
          crossLinks: [],
        };
      }

      const [convRes, settingsRes, slashRes, treeRes, chgRes, todoRes, hoRes, memRes, notesRes, verRes, lnkRes] =
        await Promise.allSettled([
          convPromise,
          client!.queries.getThreadChatSettings(projectId, chatThreadId),
          client!.queries.listSlashCommands(chatMode, projectId),
          client!.queries.listFiles(projectId, worktreeId),
          client!.queries.listChanges(projectId, worktreeId),
          client!.queries.listTodos(projectId, threadId),
          client!.queries.listHandovers(projectId, threadId),
          client!.queries.listProjectMemory(projectId),
          client!.queries.listNotes(projectId, threadId),
          client!.queries.listVerifications(projectId, threadId),
          client!.queries.listThreadLinks(projectId, threadId),
        ]);

      const conversation = convRes.status === 'fulfilled' ? convRes.value : null;

      return {
        conversation,
        threadSettings: settingsRes.status === 'fulfilled' ? settingsRes.value : null,
        slashCommands: slashRes.status === 'fulfilled' ? slashRes.value.commands ?? [] : [],
        fileTree: treeRes.status === 'fulfilled' ? treeRes.value : null,
        changes: chgRes.status === 'fulfilled' ? chgRes.value : null,
        todos: todoRes.status === 'fulfilled' ? todoRes.value.todos ?? [] : [],
        handovers: hoRes.status === 'fulfilled' ? hoRes.value.handovers ?? [] : [],
        memoryRecords: memRes.status === 'fulfilled' ? memRes.value.records ?? [] : [],
        notes: notesRes.status === 'fulfilled' ? notesRes.value.notes ?? [] : [],
        verifications: verRes.status === 'fulfilled' ? verRes.value.verifications ?? [] : [],
        crossLinks: lnkRes.status === 'fulfilled' ? lnkRes.value.links ?? [] : [],
      };
    },
  });

  const effectiveDiffPath = selectedDiffPath ?? contextQuery.data?.changes?.changes[0]?.path;
  const threadConversationId = contextQuery.data?.conversation?.id;
  const chatFeed = useChatMessages(client?.queries ?? null, threadConversationId, 40);

  const conversationModelQuery = useQuery({
    queryKey: daemonKeys.conversationModel(threadConversationId ?? ''),
    enabled: Boolean(client) && chatMode === 'thread_dm' && Boolean(threadConversationId),
    queryFn: () => client!.queries.getConversationModel(threadConversationId!),
  });

  const conversationContextQuery = useQuery({
    queryKey: daemonKeys.conversationContext(threadConversationId ?? ''),
    enabled: Boolean(client) && Boolean(threadConversationId),
    queryFn: () => client!.queries.getConversationContext(threadConversationId!),
  });

  const fileContentQuery = useQuery({
    queryKey: daemonKeys.fileContent(projectId, worktreeId, selectedFilePath ?? ''),
    enabled: Boolean(client) && isThread && Boolean(selectedFilePath),
    queryFn: () => client!.queries.readFile(projectId, selectedFilePath!, worktreeId),
    refetchInterval: followOpenFile ? FOLLOW_FILE_EVERY_MS : false,
  });

  const fileDiffQuery = useQuery({
    queryKey: daemonKeys.fileDiff(projectId, worktreeId, effectiveDiffPath ?? ''),
    enabled: Boolean(client) && isThread && Boolean(effectiveDiffPath),
    queryFn: () => client!.queries.readFileDiff(projectId, effectiveDiffPath!, worktreeId),
  });

  return {
    conversation: contextQuery.data?.conversation ?? null,
    conversationModel: chatMode === 'thread_dm' ? (conversationModelQuery.data ?? null) : null,
    conversationContext: conversationContextQuery.data ?? null,
    messages: chatFeed.messages,
    hasMoreMessages: chatFeed.hasMore,
    loadingOlderMessages: chatFeed.loadingOlder,
    loadOlderMessages: chatFeed.loadOlder,
    threadSettings: contextQuery.data?.threadSettings ?? null,
    slashCommands: contextQuery.data?.slashCommands ?? [],
    fileTree: contextQuery.data?.fileTree ?? null,
    changes: contextQuery.data?.changes ?? null,
    todos: contextQuery.data?.todos ?? [],
    handovers: contextQuery.data?.handovers ?? [],
    memoryRecords: contextQuery.data?.memoryRecords ?? [],
    notes: contextQuery.data?.notes ?? [],
    verifications: contextQuery.data?.verifications ?? [],
    crossLinks: contextQuery.data?.crossLinks ?? [],
    effectiveDiffPath,
    fileContent: selectedFilePath ? (fileContentQuery.data ?? null) : null,
    fileDiff: fileDiffQuery.data ?? null,
    refetchThreadContext: contextQuery.refetch,
  };
}

export function useBotHomeContextQuery(
  client: WorkbenchClient | null,
  selection: ActiveWorkbenchSelection,
  botMemoryScope: 'global' | 'project',
  firstProjectId?: string,
) {
  const isBot = selection.kind === 'bot';
  const botId = isBot ? selection.botId : '';
  const scopedProjectId = botMemoryScope === 'project' ? firstProjectId : undefined;

  const query = useQuery({
    queryKey: daemonKeys.botHome(botId, botMemoryScope, scopedProjectId),
    enabled: Boolean(client) && isBot,
    queryFn: async () => {
      const [convRes, memRes, histRes, slashRes, botSkillsRes] = await Promise.allSettled([
        client!.commands.openGlobalHomeChat(botId),
        client!.queries.readBotMemory(botId, botMemoryScope, scopedProjectId),
        client!.queries.listBotMemoryHistory(botId, botMemoryScope, scopedProjectId),
        client!.queries.listSlashCommands('global_home'),
        client!.queries.listSkills(undefined, botId),
      ]);
      const conversation = convRes.status === 'fulfilled' ? convRes.value : null;
      return {
        conversation,
        memoryDoc: memRes.status === 'fulfilled' ? memRes.value : null,
        memoryRevisions: histRes.status === 'fulfilled' ? histRes.value.revisions ?? [] : [],
        slashCommands: slashRes.status === 'fulfilled' ? slashRes.value.commands ?? [] : [],
        botSkills: botSkillsRes.status === 'fulfilled' ? botSkillsRes.value.skills ?? [] : [],
      };
    },
  });

  const botHomeConvId = query.data?.conversation?.id;
  const botFeed = useChatMessages(client?.queries ?? null, botHomeConvId, 40);

  const botHomeModelQuery = useQuery({
    queryKey: daemonKeys.conversationModel(botHomeConvId ?? ''),
    enabled: Boolean(client) && isBot && Boolean(botHomeConvId),
    queryFn: () => client!.queries.getConversationModel(botHomeConvId!),
  });

  const botHomeContextQuery = useQuery({
    queryKey: daemonKeys.conversationContext(botHomeConvId ?? ''),
    enabled: Boolean(client) && isBot && Boolean(botHomeConvId),
    queryFn: () => client!.queries.getConversationContext(botHomeConvId!),
  });

  return {
    botHomeConv: query.data?.conversation ?? null,
    botHomeModel: botHomeModelQuery.data ?? null,
    botHomeContext: botHomeContextQuery.data ?? null,
    botHomeMessages: botFeed.messages,
    botHomeHasMoreMessages: botFeed.hasMore,
    botHomeLoadingOlderMessages: botFeed.loadingOlder,
    loadOlderBotHomeMessages: botFeed.loadOlder,
    botMemoryDoc: query.data?.memoryDoc ?? null,
    botMemoryRevisions: query.data?.memoryRevisions ?? [],
    botSlashCommands: query.data?.slashCommands ?? [],
    botSkills: query.data?.botSkills ?? [],
  };
}
