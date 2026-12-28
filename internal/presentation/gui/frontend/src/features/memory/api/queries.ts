import type { DaemonTransport } from '@/shared/api/http';
import type {
  AuditSuggestionDTO,
  MemoryPreviewResultDTO,
  ProjectMemoryItemDTO,
  ProposalQueueItemDTO,
} from '@/shared/api/types';

export function createMemoryQueries(transport: DaemonTransport) {
  return {
    listMemory: (projectId: string, q = '', limit = 100) => {
      const params = new URLSearchParams({ limit: String(limit) });
      if (q.trim()) params.set('q', q.trim());
      return transport.request<{ records: ProjectMemoryItemDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory?${params}`,
      );
    },
    listProposals: (projectId: string, limit = 50) =>
      transport.request<{ proposals: ProposalQueueItemDTO[]; has_more: boolean }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/proposals?limit=${limit}`,
      ),
    listSuggestions: (projectId: string, limit = 50) =>
      transport.request<{ suggestions: AuditSuggestionDTO[]; has_more: boolean }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/suggestions?limit=${limit}`,
      ),
    previewContext: (
      projectId: string,
      payload: { worktree_id?: string; query?: string; explicit_record_ids?: string[]; model_limit?: number },
    ) =>
      transport.request<MemoryPreviewResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/preview`,
        payload,
      ),
  };
}
