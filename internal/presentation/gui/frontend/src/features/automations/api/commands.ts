import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  CreateScheduleInput,
  ScheduledTaskDTO,
  ScheduleRunDTO,
  UpdateScheduleInput,
} from './types';

export function createScheduleCommands(transport: DaemonTransport) {
  return {
    create: (input: CreateScheduleInput) =>
      transport.request<ScheduledTaskDTO>('POST', '/api/v1/schedules', input),
    update: (input: UpdateScheduleInput) =>
      transport.request<ScheduledTaskDTO>(
        'PATCH',
        `/api/v1/schedules/${encodeURIComponent(input.id)}`,
        {
          name: input.name,
          prompt: input.prompt,
          target_bot_id: input.target_bot_id,
          execution_mode: input.execution_mode,
          spec: input.spec,
          wake_policy: input.wake_policy,
          wake_grace_seconds: input.wake_grace_seconds,
          enabled: input.enabled,
          expected_version: input.expected_version,
        },
      ),
    remove: (id: string) =>
      transport.request<{ deleted: boolean; id: string }>(
        'DELETE',
        `/api/v1/schedules/${encodeURIComponent(id)}`,
      ),
    runNow: (id: string) =>
      transport.request<ScheduleRunDTO>(
        'POST',
        `/api/v1/schedules/${encodeURIComponent(id)}/run`,
      ),
    setGlobalPaused: (paused: boolean) =>
      transport.request<{ global_paused: boolean }>('POST', '/api/v1/schedules/pause-all', {
        paused,
      }),
  };
}

export function useScheduleMutations(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();

  const invalidateSchedules = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'schedules'] });
  };

  const create = useMutation({
    mutationFn: async (input: CreateScheduleInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createScheduleCommands(transport).create(input);
    },
    onSuccess: invalidateSchedules,
  });

  const update = useMutation({
    mutationFn: async (input: UpdateScheduleInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createScheduleCommands(transport).update(input);
    },
    onSuccess: invalidateSchedules,
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createScheduleCommands(transport).remove(id);
    },
    onSuccess: invalidateSchedules,
  });

  const runNow = useMutation({
    mutationFn: async (id: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createScheduleCommands(transport).runNow(id);
    },
    onSuccess: invalidateSchedules,
  });

  const setGlobalPaused = useMutation({
    mutationFn: async (paused: boolean) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createScheduleCommands(transport).setGlobalPaused(paused);
    },
    onSuccess: invalidateSchedules,
  });

  return { create, update, remove, runNow, setGlobalPaused };
}
