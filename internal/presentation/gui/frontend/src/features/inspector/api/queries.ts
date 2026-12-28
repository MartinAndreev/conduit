import type { DaemonTransport } from '@/shared/api/http';
import type {
  CrossLinkDTO,
  HandoverDTO,
  NoteDTO,
  PRMonitorViewDTO,
  ProjectMemoryItemDTO,
  PullRequestDTO,
  TodoDTO,
  VerificationRunDTO,
} from '@/shared/api/types';

export function createInspectorQueries(transport: DaemonTransport) {
  return {
    listTodos: (projectId: string, threadId: string) =>
      transport.request<{ todos: TodoDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos`,
      ),
    listHandovers: (projectId: string, threadId: string) =>
      transport.request<{ handovers: HandoverDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/handovers`,
      ),
    listNotes: (projectId: string, threadId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<{ notes: NoteDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes${q}`,
      );
    },
    listProjectMemory: (projectId: string, queryText = '', limit = 40) => {
      const params = new URLSearchParams({ limit: String(limit) });
      if (queryText) params.set('q', queryText);
      return transport.request<{ records: ProjectMemoryItemDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory?${params}`,
      );
    },
    listPullRequests: (projectId: string, threadId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<{ pull_requests: PullRequestDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests${q}`,
      );
    },
    getPRMonitor: (projectId: string, threadId?: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<PRMonitorViewDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pr-monitor${q}`,
      );
    },
    listVerifications: (projectId: string, threadId: string) =>
      transport.request<{ verifications: VerificationRunDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/verifications`,
      ),
    listThreadLinks: (projectId: string, threadId: string) =>
      transport.request<{ links: CrossLinkDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/links`,
      ),
  };
}
