import type { DaemonTransport } from '@/shared/api/http';
import type { ResourceSnapshotDTO } from '@/shared/api/types';

export function createResourcesQueries(transport: DaemonTransport) {
  return {
    getSnapshot: () => transport.request<ResourceSnapshotDTO>('GET', '/api/v1/system/resources'),
  };
}
