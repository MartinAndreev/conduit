import type { DaemonTransport } from '@/shared/api/http';
import type { UpdateStatusDTO } from '@/shared/api/types';

export function createUpdatesQueries(transport: DaemonTransport) {
  return {
    status: () => transport.request<UpdateStatusDTO>('GET', '/api/v1/updates'),
  };
}
