import type {
  ApprovalCardDTO,
  AttachmentDTO,
  BotGroupDTO,
  BotMemoryDocument,
  BotMemoryRevision,
  CatalogEntryDTO,
  ChangesSummaryDTO,
  ChatMessageDTO,
  ConversationDTO,
  CreateTerminalPayload,
  CrossLinkDTO,
  DaemonBootstrapConfig,
  EffectiveBotProfile,
  FileContentDTO,
  FileDiffDTO,
  FileTreeResponse,
  HandoverDTO,
  HarnessCatalogItemDTO,
  HarnessQuotaViewDTO,
  HealthStatus,
  NoteDTO,
  NotificationDTO,
  ProjectMemoryItemDTO,
  PullRequestDTO,
  SkillDTO,
  SlashCommandItem,
  StartupState,
  TerminalSessionDTO,
  ThreadDTO,
  ThreadSettingsDTO,
  TodoDTO,
  UpdateTerminalPayload,
  UpsertBotPayload,
  VerificationRunDTO,
  WorktreeViewDTO,
} from './types';

export class DaemonAPIError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

/**
 * Thin HTTP client to the Conduit Go daemon with CQRS read (queries) and write
 * (commands) namespaces. Contains zero domain/business logic.
 */
export class DaemonClient {
  readonly baseURL: string;
  readonly wsBaseURL: string;
  readonly authToken: string;

  constructor(cfg: DaemonBootstrapConfig) {
    const remoteURL = (cfg.http_url ?? '').replace(/\/+$/, '');
    // Inside Wails (wails://wails.localhost) and --serve proxy mode, send HTTP
    // requests same-origin through views.Handler's local reverse proxy to avoid
    // WKWebView cross-scheme Origin:null CORS failures, while connecting WS
    // directly to the loopback daemon URL.
    this.baseURL = cfg.mode === 'wails' || cfg.mode === 'proxy' ? '' : remoteURL;
    this.wsBaseURL = remoteURL;
    this.authToken = cfg.auth_token;
  }

  private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (this.authToken) {
      headers['Authorization'] = `Bearer ${this.authToken}`;
    }
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    const resp = await fetch(`${this.baseURL}${path}`, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    if (!resp.ok) {
      let code = resp.statusText;
      let msg = `HTTP ${resp.status}`;
      try {
        const errBody = await resp.json();
        if (errBody?.error?.code) code = errBody.error.code;
        if (errBody?.error?.message) msg = errBody.error.message;
      } catch {
        // non-JSON error body
      }
      throw new DaemonAPIError(resp.status, code, msg);
    }
    if (resp.status === 204) {
      return undefined as T;
    }
    return (await resp.json()) as T;
  }

  // --- Queries (read-only) ---
  readonly queries = {
    health: () => this.request<HealthStatus>('GET', '/api/v1/health'),
    startup: () => this.request<StartupState>('GET', '/api/v1/startup'),
    listProjects: () => this.request<{ entries: CatalogEntryDTO[]; warnings?: string }>('GET', '/api/v1/projects'),
    listBots: (projectId?: string) => {
      const q = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
      return this.request<{ bots: EffectiveBotProfile[] }>('GET', `/api/v1/bots${q}`);
    },
    listGroups: (projectId?: string) => {
      const q = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
      return this.request<{ groups: BotGroupDTO[] }>('GET', `/api/v1/groups${q}`);
    },
    listSkills: (projectId?: string) => {
      const q = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
      return this.request<{ skills: SkillDTO[] }>('GET', `/api/v1/skills${q}`);
    },
    readBotMemory: (botId: string, scope: 'global' | 'project', projectId?: string) => {
      const params = new URLSearchParams({ scope });
      if (projectId) params.set('project_id', projectId);
      return this.request<BotMemoryDocument>('GET', `/api/v1/bots/${encodeURIComponent(botId)}/memory?${params}`);
    },
    listBotMemoryHistory: (botId: string, scope: 'global' | 'project', projectId?: string) => {
      const params = new URLSearchParams({ scope });
      if (projectId) params.set('project_id', projectId);
      return this.request<{ revisions: BotMemoryRevision[] }>(
        'GET',
        `/api/v1/bots/${encodeURIComponent(botId)}/memory/history?${params}`,
      );
    },
    listGlobalHomeChats: () =>
      this.request<{ conversations: ConversationDTO[] }>('GET', '/api/v1/bots/home-chats'),
    listThreads: (projectId: string) =>
      this.request<{ threads: ThreadDTO[] }>('GET', `/api/v1/projects/${encodeURIComponent(projectId)}/threads`),
    listProjectWorktrees: (projectId: string) =>
      this.request<{ worktrees: WorktreeViewDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/worktrees`,
      ),
    listMessages: (conversationId: string, limit = 150) =>
      this.request<{ messages: ChatMessageDTO[] }>(
        'GET',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/messages?limit=${limit}`,
      ),
    getThreadChatSettings: (projectId: string, threadId: string) =>
      this.request<ThreadSettingsDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/settings`,
      ),
    listSlashCommands: (mode: string, projectId?: string, prefix?: string) => {
      const params = new URLSearchParams();
      if (mode) params.set('mode', mode);
      if (projectId) params.set('project_id', projectId);
      if (prefix) params.set('prefix', prefix);
      return this.request<{ commands: SlashCommandItem[] }>('GET', `/api/v1/chat/slash-commands?${params}`);
    },
    listApprovals: (projectId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      return this.request<{ approvals: ApprovalCardDTO[] }>('GET', `/api/v1/approvals?${params}`);
    },
    listNotifications: (projectId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      return this.request<{ notifications: NotificationDTO[] }>('GET', `/api/v1/notifications?${params}`);
    },
    listFiles: (projectId: string, worktreeId?: string, relPath = '', depth = 4) => {
      const params = new URLSearchParams({ depth: String(depth) });
      if (worktreeId) params.set('worktree_id', worktreeId);
      if (relPath) params.set('path', relPath);
      return this.request<FileTreeResponse>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files?${params}`,
      );
    },
    readFile: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return this.request<FileContentDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file?${params}`,
      );
    },
    listChanges: (projectId: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (worktreeId) params.set('worktree_id', worktreeId);
      const qs = params.toString();
      return this.request<ChangesSummaryDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/changes${qs ? `?${qs}` : ''}`,
      );
    },
    readFileDiff: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return this.request<FileDiffDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/diff?${params}`,
      );
    },
    listTodos: (projectId: string, threadId: string) =>
      this.request<{ todos: TodoDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos`,
      ),
    listHandovers: (projectId: string, threadId: string) =>
      this.request<{ handovers: HandoverDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/handovers`,
      ),
    listProjectMemory: (projectId: string, query = '') => {
      const params = new URLSearchParams();
      if (query) params.set('q', query);
      return this.request<{ records: ProjectMemoryItemDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory?${params}`,
      );
    },
    listNotes: (projectId: string, threadId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      return this.request<{ notes: NoteDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes?${params}`,
      );
    },
    listPullRequests: (projectId: string, threadId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      return this.request<{ pull_requests: PullRequestDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests?${params}`,
      );
    },
    listVerifications: (projectId: string, threadId: string) =>
      this.request<{ verifications: VerificationRunDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/verifications`,
      ),
    listThreadLinks: (projectId: string, threadId: string) =>
      this.request<{ links: CrossLinkDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/links`,
      ),
    summarizeQuota: (window: 'day' | 'month' = 'day', projectId?: string) => {
      const params = new URLSearchParams({ window });
      if (projectId) params.set('project_id', projectId);
      return this.request<HarnessQuotaViewDTO>('GET', `/api/v1/telemetry/quota?${params}`);
    },
    listHarnessesCatalog: () =>
      this.request<{ harnesses: HarnessCatalogItemDTO[] }>('GET', '/api/v1/harnesses/catalog'),
    listTerminals: (projectId: string, threadId?: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString();
      return this.request<{ terminals: TerminalSessionDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/terminals${q ? `?${q}` : ''}`,
      );
    },
    readTerminalOutput: (terminalId: string, tailLines = 200, raw = false) =>
      this.request<{
        terminal_id: string;
        status: string;
        exit_code?: number;
        last_seq: number;
        content: string;
        truncated: boolean;
      }>(
        'GET',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/output?tail_lines=${tailLines}${raw ? '&raw=true' : ''}`,
      ),
  };

  // --- Commands (state-mutating) ---
  readonly commands = {
    issueWSTicket: () => this.request<{ ticket: string; expires_at: string }>('POST', '/api/v1/ws-tickets'),
    openGroupChat: (projectId: string, threadId: string) =>
      this.request<ConversationDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat`,
      ),
    openThreadDM: (projectId: string, threadId: string, botId: string) =>
      this.request<ConversationDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/dm/${encodeURIComponent(botId)}`,
      ),
    openGlobalHomeChat: (botId: string) =>
      this.request<ConversationDTO>('POST', `/api/v1/bots/${encodeURIComponent(botId)}/home-chat`),
    sendMessage: (
      conversationId: string,
      payload: { content: string; attachment_ids?: string[]; workspace_dir?: string },
    ) =>
      this.request<{ message: ChatMessageDTO }>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/messages`,
        payload,
      ),
    uploadAttachment: (
      conversationId: string,
      payload: { file_name: string; media_type: string; data_base64: string },
    ) =>
      this.request<AttachmentDTO>(
        'POST',
        `/api/v1/conversations/${encodeURIComponent(conversationId)}/attachments`,
        payload,
      ),
    pauseThreadChat: (projectId: string, threadId: string, reason = 'user_paused') =>
      this.request<unknown>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/pause`,
        { reason },
      ),
    resumeThreadChat: (projectId: string, threadId: string) =>
      this.request<ThreadSettingsDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/chat/resume`,
      ),
    createThread: (projectId: string, payload: { title: string; kind: 'free' | 'task' }) =>
      this.request<{ thread: ThreadDTO }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads`,
        payload,
      ),
    createChildWorktree: (projectId: string, threadId: string, payload: { bot_id?: string; child_slug: string }) =>
      this.request<WorktreeViewDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/worktrees`,
        { role: 'child', ...payload },
      ),
    approveCard: (approvalId: string) =>
      this.request<unknown>('POST', `/api/v1/approvals/${encodeURIComponent(approvalId)}/approve`, {
        decided_by: 'human',
      }),
    dismissCard: (approvalId: string, reason = 'dismissed_in_ui') =>
      this.request<unknown>('POST', `/api/v1/approvals/${encodeURIComponent(approvalId)}/dismiss`, {
        decided_by: 'human',
        reason,
      }),
    markNotificationRead: (notificationId: string) =>
      this.request<NotificationDTO>('POST', `/api/v1/notifications/${encodeURIComponent(notificationId)}/read`),
    dismissNotification: (notificationId: string) =>
      this.request<NotificationDTO>('POST', `/api/v1/notifications/${encodeURIComponent(notificationId)}/dismiss`),
    updateBotSoul: (botId: string, content: string) =>
      this.request<unknown>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}/soul`, { content }),
    upsertBot: (botId: string, payload: UpsertBotPayload) =>
      this.request<EffectiveBotProfile>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}`, payload),
    setBotEnabled: (botId: string, enabled: boolean) =>
      this.request<EffectiveBotProfile>('PATCH', `/api/v1/bots/${encodeURIComponent(botId)}/enabled`, { enabled }),
    deleteBot: (botId: string) =>
      this.request<{ deleted: boolean }>('DELETE', `/api/v1/bots/${encodeURIComponent(botId)}`),
    updateBotMemory: (
      botId: string,
      payload: { scope: 'global' | 'project'; project_id?: string; content: string; summary?: string },
    ) => this.request<unknown>('PUT', `/api/v1/bots/${encodeURIComponent(botId)}/memory`, payload),
    rollbackBotMemory: (
      botId: string,
      payload: { scope: 'global' | 'project'; project_id?: string; target_version: number },
    ) => this.request<unknown>('POST', `/api/v1/bots/${encodeURIComponent(botId)}/memory/rollback`, payload),
    createTodo: (projectId: string, threadId: string, payload: { title: string; details?: string; owner_bot_id?: string }) =>
      this.request<TodoDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos`,
        payload,
      ),
    updateTodo: (
      projectId: string,
      threadId: string,
      todoId: string,
      payload: { status?: TodoDTO['Status']; title?: string; expected_version?: number },
    ) =>
      this.request<TodoDTO>(
        'PATCH',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos/${encodeURIComponent(todoId)}`,
        payload,
      ),
    deleteTodo: (projectId: string, threadId: string, todoId: string) =>
      this.request<{ deleted: boolean }>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos/${encodeURIComponent(todoId)}`,
      ),
    createNote: (projectId: string, payload: { thread_id?: string; title: string; content: string; pinned?: boolean }) =>
      this.request<NoteDTO>('POST', `/api/v1/projects/${encodeURIComponent(projectId)}/notes`, payload),
    updateNote: (
      projectId: string,
      noteId: string,
      payload: { title: string; content: string; pinned?: boolean; expected_version?: number },
    ) =>
      this.request<NoteDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}`,
        payload,
      ),
    createTerminal: (projectId: string, payload: CreateTerminalPayload) =>
      this.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/terminals`,
        payload,
      ),
    writeTerminalInput: (terminalId: string, data: string) =>
      this.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/input`,
        { data },
      ),
    resizeTerminal: (terminalId: string, cols: number, rows: number) =>
      this.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/resize`,
        { cols, rows },
      ),
    updateTerminal: (terminalId: string, payload: UpdateTerminalPayload) =>
      this.request<{ terminal: TerminalSessionDTO }>(
        'PATCH',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}`,
        payload,
      ),
    closeTerminal: (terminalId: string) =>
      this.request<{ closed: boolean }>('DELETE', `/api/v1/terminals/${encodeURIComponent(terminalId)}`),
  };
}
