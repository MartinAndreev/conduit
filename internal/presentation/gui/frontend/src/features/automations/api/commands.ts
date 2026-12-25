import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  AutomationDryRunResultDTO,
  AutomationExecutionDTO,
  AutomationRuleDTO,
  CreateAutomationRuleInput,
  CreateScheduleInput,
  DispatchAutomationEventInput,
  ScheduledTaskDTO,
  ScheduleRunDTO,
  UpdateAutomationRuleInput,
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
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'automations'] });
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

export function createAutomationCommands(transport: DaemonTransport) {
  return {
    createRule: (input: CreateAutomationRuleInput) =>
      transport.request<AutomationRuleDTO>('POST', '/api/v1/automations/rules', input),
    updateRule: (input: UpdateAutomationRuleInput) =>
      transport.request<AutomationRuleDTO>(
        'PATCH',
        `/api/v1/automations/rules/${encodeURIComponent(input.id)}`,
        {
          name: input.name,
          description: input.description,
          target_bot_id: input.target_bot_id,
          prompt_template: input.prompt_template,
          enabled: input.enabled,
          cooldown_seconds: input.cooldown_seconds,
          max_triggers_per_hour: input.max_triggers_per_hour,
          max_chain_depth: input.max_chain_depth,
        },
      ),
    trustRule: (id: string, enable = true) =>
      transport.request<AutomationRuleDTO>(
        'POST',
        `/api/v1/automations/rules/${encodeURIComponent(id)}/trust`,
        { enable },
      ),
    deleteRule: (id: string) =>
      transport.request<{ deleted: boolean; id: string }>(
        'DELETE',
        `/api/v1/automations/rules/${encodeURIComponent(id)}`,
      ),
    dispatchEvent: (input: DispatchAutomationEventInput) =>
      transport.request<{ executions: AutomationExecutionDTO[] }>(
        'POST',
        '/api/v1/automations/events',
        input,
      ),
    dryRunEvent: (input: DispatchAutomationEventInput) =>
      transport.request<{ dry_run: boolean; results: AutomationDryRunResultDTO[] }>(
        'POST',
        '/api/v1/automations/dry-run',
        input,
      ),
    scanRepo: (projectId: string) =>
      transport.request<{ rules: AutomationRuleDTO[] }>('POST', '/api/v1/automations/scan', {
        project_id: projectId,
      }),
    setGlobalPaused: (paused: boolean) =>
      transport.request<{ global_paused: boolean }>('POST', '/api/v1/automations/pause-all', {
        paused,
      }),
  };
}

export function useAutomationRuleMutations(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();

  const invalidateAll = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'automations'] });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'schedules'] });
  };

  const createRule = useMutation({
    mutationFn: async (input: CreateAutomationRuleInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).createRule(input);
    },
    onSuccess: invalidateAll,
  });

  const updateRule = useMutation({
    mutationFn: async (input: UpdateAutomationRuleInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).updateRule(input);
    },
    onSuccess: invalidateAll,
  });

  const trustRule = useMutation({
    mutationFn: async ({ id, enable = true }: { id: string; enable?: boolean }) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).trustRule(id, enable);
    },
    onSuccess: invalidateAll,
  });

  const deleteRule = useMutation({
    mutationFn: async (id: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).deleteRule(id);
    },
    onSuccess: invalidateAll,
  });

  const dispatchEvent = useMutation({
    mutationFn: async (input: DispatchAutomationEventInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).dispatchEvent(input);
    },
    onSuccess: invalidateAll,
  });

  const dryRunEvent = useMutation({
    mutationFn: async (input: DispatchAutomationEventInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).dryRunEvent(input);
    },
  });

  const scanRepo = useMutation({
    mutationFn: async (projectId: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createAutomationCommands(transport).scanRepo(projectId);
    },
    onSuccess: invalidateAll,
  });

  return { createRule, updateRule, trustRule, deleteRule, dispatchEvent, dryRunEvent, scanRepo };
}
