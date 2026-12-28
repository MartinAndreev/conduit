import type { DaemonTransport } from '@/shared/api/http';
import type {
  AwakeStatusDTO,
  CleanupCandidateDTO,
  CleanupJobDTO,
  ResourceSnapshotDTO,
} from '@/shared/api/types';

export function createResourcesQueries(transport: DaemonTransport) {
  return {
    getSnapshot: () => transport.request<ResourceSnapshotDTO>('GET', '/api/v1/system/resources'),
    getAwakeStatus: () => transport.request<AwakeStatusDTO>('GET', '/api/v1/system/awake'),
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
