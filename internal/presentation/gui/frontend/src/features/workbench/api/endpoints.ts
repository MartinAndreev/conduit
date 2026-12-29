import type { DaemonTransport } from '@/shared/api/http';
import type {
  AutoApproveRuleDTO,
  CatalogEntryDTO,
  HealthStatus,
  ProjectSettingsDTO,
  RegisterProjectPayload,
  RegistrationOutcomeDTO,
  StartupState,
  ArchivedThreadDTO,
  ThreadDTO,
  UpdateProjectSettingsPayload,
  WorktreeViewDTO,
} from '@/shared/api/types';

export function createWorkbenchEndpoints(transport: DaemonTransport) {
  return {
    queries: {
      health: () => transport.request<HealthStatus>('GET', '/api/v1/health'),
      startup: () => transport.request<StartupState>('GET', '/api/v1/startup'),
      listProjects: () => transport.request<{ entries: CatalogEntryDTO[]; warnings?: string }>('GET', '/api/v1/projects'),
      getProjectSettings: (projectId: string) =>
        transport.request<{ settings: ProjectSettingsDTO }>(
          'GET',
          `/api/v1/projects/${encodeURIComponent(projectId)}/settings`,
        ),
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
      unregisterProject: (projectId: string) =>
        transport.request<{ deleted: boolean; id: string }>(
          'DELETE',
          `/api/v1/projects/${encodeURIComponent(projectId)}`,
        ),
      updateProjectSettings: (projectId: string, payload: UpdateProjectSettingsPayload) =>
        transport.request<{ settings: ProjectSettingsDTO }>(
          'PUT',
          `/api/v1/projects/${encodeURIComponent(projectId)}/settings`,
          payload,
        ),
      addAutoApproveRule: (projectId: string, rule: AutoApproveRuleDTO) =>
        transport.request<{ settings: ProjectSettingsDTO }>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/auto-approve-rules`,
          rule,
        ),
      createThread: (projectId: string, payload: { title: string; kind: 'free' | 'task' }) =>
        transport.request<{ thread: ThreadDTO }>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/threads`,
          payload,
        ),
      archiveThread: (projectId: string, threadId: string) =>
        transport.request<ArchivedThreadDTO>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/archive`,
          {},
        ),
      createChildWorktree: (projectId: string, threadId: string, payload: { bot_id?: string; child_slug: string }) =>
        transport.request<WorktreeViewDTO>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/worktrees`,
          { role: 'child', ...payload },
        ),
      mergeBackWorktree: (projectId: string, worktreeId: string) =>
        transport.request<unknown>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/worktrees/${encodeURIComponent(worktreeId)}/merge-back`,
          {},
        ),
      deleteWorktree: (projectId: string, worktreeId: string) =>
        transport.request<unknown>(
          'DELETE',
          `/api/v1/projects/${encodeURIComponent(projectId)}/worktrees/${encodeURIComponent(worktreeId)}`,
        ),
      reconcileWorktrees: (projectId: string) =>
        transport.request<unknown>(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/worktrees/reconcile`,
          {},
        ),
    },
  };
}
