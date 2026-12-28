import type { DaemonTransport } from '@/shared/api/http';
import type { MemorySourceDTO } from '@/shared/api/types';

export function createMemoryCommands(transport: DaemonTransport) {
  return {
    createRecord: (
      projectId: string,
      payload: { category: string; content: string; sources?: MemorySourceDTO[] },
    ) =>
      transport.request<{ record_id: string; version_id: string; content_hash: string; status: string }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory`,
        payload,
      ),
    approveProposal: (
      projectId: string,
      recordId: string,
      payload: { expected_version: number; version_id: string; content_hash: string },
    ) =>
      transport.request<{ status: string; record_version: number }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/${encodeURIComponent(recordId)}/approve`,
        payload,
      ),
    rejectProposal: (
      projectId: string,
      recordId: string,
      payload: { expected_version: number; reason?: string },
    ) =>
      transport.request<{ status: string; record_version: number }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/${encodeURIComponent(recordId)}/reject`,
        payload,
      ),
    archiveRecord: (
      projectId: string,
      recordId: string,
      payload: { expected_version: number; reason?: string },
    ) =>
      transport.request<{ status: string; record_version: number }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/${encodeURIComponent(recordId)}/archive`,
        payload,
      ),
    deleteRecord: (projectId: string, recordId: string, expectedVersion: number) =>
      transport.request<{ deleted: boolean; record_version: number; receipts_count: number }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/${encodeURIComponent(recordId)}/delete`,
        { expected_version: expectedVersion },
      ),
    mergeProposals: (
      projectId: string,
      payload: {
        proposals: Array<{ record_id: string; expected_version: number }>;
        category: string;
        content: string;
        sources?: MemorySourceDTO[];
      },
    ) =>
      transport.request<{ record_id: string; version_id: string; applied: boolean }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/merge`,
        payload,
      ),
    confirmSuggestion: (
      projectId: string,
      reviewId: string,
      payload: { expected_version: number; reason?: string },
    ) =>
      transport.request<{ applied: boolean; action: string }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/suggestions/${encodeURIComponent(reviewId)}/confirm`,
        payload,
      ),
    dismissSuggestion: (
      projectId: string,
      reviewId: string,
      payload: { expected_version: number; reason?: string },
    ) =>
      transport.request<{ dismissed: boolean; action: string; dismissal_id: string }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/memory/suggestions/${encodeURIComponent(reviewId)}/dismiss`,
        payload,
      ),
  };
}
