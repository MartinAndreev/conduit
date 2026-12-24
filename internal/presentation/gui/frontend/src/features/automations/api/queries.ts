import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { ScheduleRunDTO, SchedulesListResponse } from './types';

export function createScheduleQueries(transport: DaemonTransport) {
  return {
    listSchedules: (opts?: { scope?: string; projectId?: string }) => {
      const qs = new URLSearchParams();
      if (opts?.scope) qs.set('scope', opts.scope);
      if (opts?.projectId) qs.set('project_id', opts.projectId);
      const suffix = qs.toString() ? `?${qs.toString()}` : '';
      return transport.request<SchedulesListResponse>('GET', `/api/v1/schedules${suffix}`);
    },
    listRuns: (opts?: { scheduleId?: string; projectId?: string; limit?: number }) => {
      const qs = new URLSearchParams();
      if (opts?.scheduleId) qs.set('schedule_id', opts.scheduleId);
      if (opts?.projectId) qs.set('project_id', opts.projectId);
      if (opts?.limit) qs.set('limit', String(opts.limit));
      const suffix = qs.toString() ? `?${qs.toString()}` : '';
      return transport.request<{ runs: ScheduleRunDTO[] }>('GET', `/api/v1/schedules/runs${suffix}`);
    },
  };
}

export function useSchedules(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.schedules(),
    queryFn: async () => {
      if (!transport) return null;
      return createScheduleQueries(transport).listSchedules();
    },
    enabled: Boolean(transport),
    staleTime: 10_000,
  });
}

export function useScheduleRuns(transport: DaemonTransport | null | undefined, scheduleId?: string) {
  return useQuery({
    queryKey: daemonKeys.scheduleRuns(scheduleId),
    queryFn: async () => {
      if (!transport) return [];
      const res = await createScheduleQueries(transport).listRuns({ scheduleId, limit: 100 });
      return res.runs ?? [];
    },
    enabled: Boolean(transport),
    staleTime: 10_000,
  });
}
