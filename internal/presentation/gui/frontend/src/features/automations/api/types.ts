export type ScheduleScope = 'global' | 'project';
export type ScheduleKind = 'once' | 'interval' | 'daily' | 'weekly' | 'monthly' | 'yearly' | 'cron';
export type ScheduleExecutionMode = 'read_only' | 'action_worktree';
export type ScheduleWakePolicy = 'skip' | 'run_on_wake';
export type ScheduleRunStatus = 'running' | 'completed' | 'failed' | 'skipped';
export type ScheduleTriggerKind = 'scheduled' | 'wake_catchup' | 'manual';

export interface ScheduleSpecDTO {
  kind: ScheduleKind;
  timezone: string;
  cron_expr?: string;
  run_at?: string;
  interval_minutes?: number;
  hour: number;
  minute: number;
  weekdays?: number[];
  day_of_month?: number;
  month?: number;
}

export interface ScheduledTaskDTO {
  id: string;
  scope: ScheduleScope;
  project_id?: string;
  name: string;
  prompt: string;
  target_bot_id: string;
  target_thread_id?: string;
  harness_id?: string;
  execution_mode: ScheduleExecutionMode;
  spec: ScheduleSpecDTO;
  wake_policy: ScheduleWakePolicy;
  wake_grace_seconds: number;
  enabled: boolean;
  next_run_at?: string;
  last_run_at?: string;
  last_run_status?: ScheduleRunStatus;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface ScheduleRunDTO {
  id: string;
  schedule_id: string;
  schedule_name?: string;
  scope: ScheduleScope;
  project_id?: string;
  target_bot_id: string;
  trigger_kind: ScheduleTriggerKind;
  execution_mode: ScheduleExecutionMode;
  status: ScheduleRunStatus;
  thread_id?: string;
  worktree_id?: string;
  draft_pr_url?: string;
  summary?: string;
  error_reason?: string;
  input_tokens: number;
  output_tokens: number;
  cost_micro_usd: number;
  scheduled_for?: string;
  started_at: string;
  finished_at?: string;
}

export interface SchedulesListResponse {
  schedules: ScheduledTaskDTO[];
  global_paused: boolean;
}

export interface CreateScheduleInput {
  scope: ScheduleScope;
  project_id?: string;
  name: string;
  prompt: string;
  target_bot_id: string;
  harness_id?: string;
  execution_mode: ScheduleExecutionMode;
  spec: ScheduleSpecDTO;
  wake_policy: ScheduleWakePolicy;
  wake_grace_seconds?: number;
  enabled?: boolean;
}

export interface UpdateScheduleInput {
  id: string;
  name?: string;
  prompt?: string;
  target_bot_id?: string;
  execution_mode?: ScheduleExecutionMode;
  spec?: ScheduleSpecDTO;
  wake_policy?: ScheduleWakePolicy;
  wake_grace_seconds?: number;
  enabled?: boolean;
  expected_version?: number;
}
