export const daemonKeys = {
  all: ['daemon'] as const,
  bootstrap: () => [...daemonKeys.all, 'bootstrap'] as const,
  localDaemon: () => ['local-daemon'] as const,
  health: () => [...daemonKeys.all, 'health'] as const,
  systemResources: () => [...daemonKeys.all, 'system-resources'] as const,
  systemAwake: () => [...daemonKeys.all, 'system-awake'] as const,
  storageRetention: () => [...daemonKeys.all, 'storage-retention'] as const,
  cleanupCandidates: () => [...daemonKeys.all, 'cleanup-candidates'] as const,
  cleanupJob: (jobId: string) => [...daemonKeys.all, 'cleanup-job', jobId] as const,
  startup: () => [...daemonKeys.all, 'startup'] as const,
  projects: () => [...daemonKeys.all, 'projects'] as const,
  projectThreads: (projectId: string) => [...daemonKeys.all, 'threads', projectId] as const,
  projectWorktrees: (projectId: string) => [...daemonKeys.all, 'worktrees', projectId] as const,
  projectPRs: (projectId: string) => [...daemonKeys.all, 'prs', projectId] as const,
  prMonitor: (projectId: string, threadId?: string, worktreeId?: string) =>
    [...daemonKeys.all, 'pr-monitor', projectId, threadId ?? '', worktreeId ?? ''] as const,
  bots: () => [...daemonKeys.all, 'bots'] as const,
  groups: () => [...daemonKeys.all, 'groups'] as const,
  skills: () => [...daemonKeys.all, 'skills'] as const,
  approvals: () => [...daemonKeys.all, 'approvals'] as const,
  notifications: () => [...daemonKeys.all, 'notifications'] as const,
  quota: (window: 'day' | 'month') => [...daemonKeys.all, 'quota', window] as const,
  harnessesCatalog: () => [...daemonKeys.all, 'harnesses-catalog'] as const,
  threadContext: (
    projectId: string,
    threadId: string,
    worktreeId: string | undefined,
    chatMode: string,
    dmBotId?: string,
    subChatId?: string,
  ) =>
    [...daemonKeys.all, 'thread-context', projectId, threadId, worktreeId ?? '', chatMode, dmBotId ?? '', subChatId ?? ''] as const,
  fileContent: (projectId: string, worktreeId: string | undefined, path: string) =>
    [...daemonKeys.all, 'file-content', projectId, worktreeId ?? '', path] as const,
  fileDiff: (projectId: string, worktreeId: string | undefined, path: string) =>
    [...daemonKeys.all, 'file-diff', projectId, worktreeId ?? '', path] as const,
  botHome: (botId: string, scope: 'global' | 'project', projectId?: string) =>
    [...daemonKeys.all, 'bot-home', botId, scope, projectId ?? ''] as const,
  chatDefaults: () => [...daemonKeys.all, 'chat-defaults'] as const,
  chatMessages: (conversationId: string) =>
    [...daemonKeys.all, 'chat-messages', conversationId] as const,
  conversationModel: (conversationId: string) =>
    [...daemonKeys.all, 'conversation-model', conversationId] as const,
  conversationContext: (conversationId: string) =>
    [...daemonKeys.all, 'conversation-context', conversationId] as const,
  noteLinks: (projectId: string, noteId: string) =>
    [...daemonKeys.all, 'note-links', projectId, noteId] as const,
  memoryRecords: (projectId: string, query?: string) =>
    [...daemonKeys.all, 'memory-records', projectId, query ?? ''] as const,
  memoryProposals: (projectId: string) =>
    [...daemonKeys.all, 'memory-proposals', projectId] as const,
  memorySuggestions: (projectId: string) =>
    [...daemonKeys.all, 'memory-suggestions', projectId] as const,
  terminals: (projectId: string, threadId?: string, worktreeId?: string) =>
    [...daemonKeys.all, 'terminals', projectId, threadId ?? '', worktreeId ?? ''] as const,
  browserTabs: (projectId: string) => [...daemonKeys.all, 'browser-tabs', projectId] as const,
  nativeBrowserTabs: (projectId: string) => [...daemonKeys.all, 'native-browser-tabs', projectId] as const,
  browserLogs: (tabId: string) => [...daemonKeys.all, 'browser-logs', tabId] as const,
  plugins: () => [...daemonKeys.all, 'plugins'] as const,
  lspProfiles: () => [...daemonKeys.all, 'lsp-profiles'] as const,
  pluginConnections: (pluginId: string) => [...daemonKeys.plugins(), 'connections', pluginId] as const,
  credentials: () => [...daemonKeys.all, 'credentials'] as const,
  kanbanBoard: (projectId?: string, provider?: string) =>
    [...daemonKeys.all, 'kanban', projectId ?? 'all', provider ?? 'all'] as const,
  pmProviders: () => [...daemonKeys.all, 'pm', 'providers'] as const,
  pmStories: (provider: string, projectId?: string) =>
    [...daemonKeys.all, 'pm', 'stories', provider, projectId ?? ''] as const,
  pmStory: (provider: string, storyId: string, projectId?: string) =>
    [...daemonKeys.all, 'pm', 'story', provider, storyId, projectId ?? ''] as const,
  schedules: (scope?: string, projectId?: string) =>
    [...daemonKeys.all, 'schedules', scope ?? 'all', projectId ?? 'all'] as const,
  scheduleRuns: (scheduleId?: string) =>
    [...daemonKeys.all, 'schedules', 'runs', scheduleId ?? 'all'] as const,
  automationRules: (projectId?: string) =>
    [...daemonKeys.all, 'automations', 'rules', projectId ?? 'all'] as const,
  automationExecutions: (ruleId?: string) =>
    [...daemonKeys.all, 'automations', 'executions', ruleId ?? 'all'] as const,
  remoteStatus: () => [...daemonKeys.all, 'remote', 'status'] as const,
  machines: () => [...daemonKeys.all, 'remote', 'machines'] as const,
  voiceStatus: () => [...daemonKeys.all, 'voice', 'status'] as const,
  updates: () => [...daemonKeys.all, 'updates'] as const,
};
