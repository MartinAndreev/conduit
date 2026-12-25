import type { DaemonTransport } from '@/shared/api/http';
import type {
  CleanupCandidateDTO,
  CleanupJobDTO,
  ResourceSnapshotDTO,
} from '@/shared/api/types';

export function createResourcesQueries(transport: DaemonTransport) {
  return {
    getSnapshot: () => transport.request<ResourceSnapshotDTO>('GET', '/api/v1/system/resources'),
    listCleanupCandidates: () =>
      transport.request<{ candidates: CleanupCandidateDTO[] }>(
        'GET',
        '/api/v1/worktrees/cleanup/candidates',
      ),
    listCleanupJobs: () =>
      transport.request<{ jobs: CleanupJobDTO[] }>('GET', '/api/v1/worktrees/cleanup'),
    getCleanupJob: (jobId: string) =>
      transport.request<CleanupJobDTO>(
        'GET',
        `/api/v1/worktrees/cleanup/${encodeURIComponent(jobId)}`,
      ),
  };
}
