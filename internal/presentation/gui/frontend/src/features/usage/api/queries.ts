import type { DaemonTransport } from '@/shared/api/http';
import type { HarnessCatalogItemDTO, HarnessQuotaViewDTO } from '@/shared/api/types';

export function createUsageQueries(transport: DaemonTransport) {
  return {
    summarizeQuota: (window: 'day' | 'month' = 'day', projectId?: string, forceRefresh = false) => {
      const params = new URLSearchParams({ window });
      if (projectId) params.set('project_id', projectId);
      if (forceRefresh) params.set('refresh', '1');
      return transport.request<HarnessQuotaViewDTO>('GET', `/api/v1/telemetry/quota?${params}`);
    },
    listHarnessesCatalog: () =>
      transport.request<{ harnesses: HarnessCatalogItemDTO[] }>('GET', '/api/v1/harnesses/catalog'),
  };
}
