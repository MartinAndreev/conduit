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

export type EventTriggerKind =
  | 'on_task_completed'
  | 'on_ci_failed'
  | 'on_pr_comment'
  | 'on_board_column_changed';

export type EventActionKind = 'run_bot_turn' | 'notify_thread';
export type AutomationRuleSource = 'user' | 'repo';
export type AutomationExecutionStatus =
  | 'executed'
  | 'skipped_paused'
  | 'skipped_untrusted'
  | 'skipped_cooldown'
  | 'skipped_loop_guard'
  | 'failed';

export interface AutomationTriggerFilterDTO {
  source_bot_id?: string;
  target_column?: string;
  branch_prefix?: string;
  only_on_success?: boolean;
}

export interface AutomationRuleDTO {
  id: string;
  name: string;
  description?: string;
  project_id?: string;
  trigger_kind: EventTriggerKind;
  filter: AutomationTriggerFilterDTO;
  target_bot_id?: string;
  action_kind: EventActionKind;
  prompt_template?: string;
  execution_mode: ScheduleExecutionMode;
  enabled: boolean;
  trusted: boolean;
  source: AutomationRuleSource;
  cooldown_seconds: number;
  max_triggers_per_hour: number;
  max_chain_depth: number;
  last_triggered_at?: string;
  created_at: string;
  updated_at: string;
}

export interface AutomationExecutionDTO {
  id: string;
  rule_id: string;
  project_id?: string;
  trigger_kind: EventTriggerKind;
  entity_key: string;
  chain_depth: number;
  status: AutomationExecutionStatus;
  reason?: string;
  summary?: string;
  worktree_id?: string;
  thread_id?: string;
  started_at: string;
  finished_at?: string;
}

export interface AutomationDryRunResultDTO {
  rule_id: string;
  rule_name: string;
  target_bot_id: string;
  execution_mode: ScheduleExecutionMode;
  guard_status: AutomationExecutionStatus;
  guard_reason: string;
  would_execute: boolean;
  rendered_prompt: string;
}

export interface AutomationRulesListResponse {
  rules: AutomationRuleDTO[];
  global_paused: boolean;
}

export interface CreateAutomationRuleInput {
  name: string;
  description?: string;
  project_id?: string;
  trigger_kind: EventTriggerKind;
  filter: AutomationTriggerFilterDTO;
  target_bot_id?: string;
  action_kind?: EventActionKind;
  prompt_template?: string;
  execution_mode?: ScheduleExecutionMode;
  enabled?: boolean;
  cooldown_seconds?: number;
  max_triggers_per_hour?: number;
  max_chain_depth?: number;
}

export interface UpdateAutomationRuleInput {
  id: string;
  name?: string;
  description?: string;
  target_bot_id?: string;
  prompt_template?: string;
  enabled?: boolean;
  cooldown_seconds?: number;
  max_triggers_per_hour?: number;
  max_chain_depth?: number;
}

export interface DispatchAutomationEventInput {
  trigger_kind: EventTriggerKind;
  project_id?: string;
  thread_id?: string;
  source_bot_id?: string;
  branch?: string;
  pr_number?: number;
  card_id?: string;
  card_title?: string;
  from_column?: string;
  to_column?: string;
  assigned_bot_id?: string;
  ci_summary?: string;
  comment_author?: string;
  comment_body?: string;
  success?: boolean;
  entity_key?: string;
  chain_depth?: number;
}
