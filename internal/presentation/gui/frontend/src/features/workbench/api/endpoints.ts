import type { DaemonTransport } from '@/shared/api/http';
import type {
  CatalogEntryDTO,
  HealthStatus,
  RegisterProjectPayload,
  RegistrationOutcomeDTO,
  StartupState,
  ThreadDTO,
  WorktreeViewDTO,
} from '@/shared/api/types';

export function createWorkbenchEndpoints(transport: DaemonTransport) {
  return {
    queries: {
      health: () => transport.request<HealthStatus>('GET', '/api/v1/health'),
      startup: () => transport.request<StartupState>('GET', '/api/v1/startup'),
      listProjects: () => transport.request<{ entries: CatalogEntryDTO[]; warnings?: string }>('GET', '/api/v1/projects'),
      listThreads: (projectId: string) =>
        transport.request<{ threads: ThreadDTO[] }>('GET', `/api/v1/projects/${encodeURIComponent(projectId)}/threads`),
      listProjectWorktrees: (projectId: string) =>
        transport.request<{ worktrees: WorktreeViewDTO[] }>(
          'GET',
          `/api/v1/projects/${encodeURIComponent(projectId)}/worktrees`,
        ),
    },
    commands: {
      issueWSTicket: () => transport.issueWSTicket(),
      registerProject: (payload: RegisterProjectPayload) =>
        transport.request<RegistrationOutcomeDTO>('POST', '/api/v1/projects', payload),
      createThread: (projectId: string, payload: { title: string; kind: 'free' | 'task' }) =>
        transport.request<{ thread: ThreadDTO }>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/threads`,
          payload,
        ),
      createChildWorktree: (projectId: string, threadId: string, payload: { bot_id?: string; child_slug: string }) =>
        transport.request<WorktreeViewDTO>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/worktrees`,
          { role: 'child', ...payload },
        ),
    },
  };
}
