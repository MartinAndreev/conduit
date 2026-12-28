import { useMemo, useReducer } from 'react';
import type { AutomationDTO } from '@/shared/api/types';
import type {
  CreateAutomationRuleInput,
  CreateScheduleInput,
  EventActionKind,
  EventTriggerKind,
  ScheduleExecutionMode,
  ScheduleKind,
  ScheduleScope,
  ScheduleSpecDTO,
  ScheduleWakePolicy,
} from '../api/types';

export const AUTOMATION_TEMPLATES = [
  {
    name: 'Weekday PR & CI Digest',
    prompt: 'Summarize open pull requests, CI failures, and pending reviews across active threads.',
    agent: 'claude' as const,
    targetBotId: 'assistant',
    scope: 'global' as ScheduleScope,
    executionMode: 'read_only' as ScheduleExecutionMode,
    scheduleKind: 'weekly' as ScheduleKind,
    scheduleLabel: 'Weekdays',
    wakePolicy: 'run_on_wake' as ScheduleWakePolicy,
  },
  {
    name: 'Nightly Race Test & Draft PR',
    prompt: 'Run `go test -race ./...` in a fresh isolated worktree, fix any flakes, and open a Draft PR.',
    agent: 'codex' as const,
    targetBotId: 'tester',
    scope: 'project' as ScheduleScope,
    executionMode: 'action_worktree' as ScheduleExecutionMode,
    scheduleKind: 'daily' as ScheduleKind,
    scheduleLabel: 'Every day',
    wakePolicy: 'skip' as ScheduleWakePolicy,
  },
  {
    name: 'Hourly Cron Health Check',
    prompt: 'Inspect build health and memory audit proposals and post a brief summary.',
    agent: 'opencode' as const,
    targetBotId: 'assistant',
    scope: 'global' as ScheduleScope,
    executionMode: 'read_only' as ScheduleExecutionMode,
    scheduleKind: 'cron' as ScheduleKind,
    scheduleLabel: 'Cron',
    wakePolicy: 'skip' as ScheduleWakePolicy,
  },
];

export const EVENT_TRIGGER_TEMPLATES = [
  {
    name: 'Coder completes -> Reviewer audits',
    triggerKind: 'on_task_completed' as EventTriggerKind,
    sourceBotId: 'coder',
    targetColumn: '',
    branchPrefix: '',
    targetBotId: 'reviewer',
    actionKind: 'run_bot_turn' as EventActionKind,
    executionMode: 'read_only' as ScheduleExecutionMode,
    promptTemplate: 'Review the changes just completed by @{{source_bot_id}} and check for regressions or edge cases.',
    cooldownSeconds: '60',
    maxTriggersPerHour: '10',
    maxChainDepth: '3',
  },
  {
    name: 'CI Failure Triage -> Coder',
    triggerKind: 'on_ci_failed' as EventTriggerKind,
    sourceBotId: '',
    targetColumn: '',
    branchPrefix: '',
    targetBotId: 'coder',
    actionKind: 'run_bot_turn' as EventActionKind,
    executionMode: 'action_worktree' as ScheduleExecutionMode,
    promptTemplate: 'CI failed on branch {{branch}} (PR #{{pr_number}}): {{ci_summary}}. Diagnose and prepare a fix in an isolated worktree.',
    cooldownSeconds: '120',
    maxTriggersPerHour: '6',
    maxChainDepth: '2',
  },
  {
    name: 'PR Comment -> Reviewer',
    triggerKind: 'on_pr_comment' as EventTriggerKind,
    sourceBotId: '',
    targetColumn: '',
    branchPrefix: '',
    targetBotId: 'reviewer',
    actionKind: 'run_bot_turn' as EventActionKind,
    executionMode: 'read_only' as ScheduleExecutionMode,
    promptTemplate: 'Triage PR #{{pr_number}} comment by {{comment_author}}:\n{{comment_body}}',
    cooldownSeconds: '60',
    maxTriggersPerHour: '10',
    maxChainDepth: '2',
  },
  {
    name: 'Board In Progress -> Isolated Worktree',
    triggerKind: 'on_board_column_changed' as EventTriggerKind,
    sourceBotId: '',
    targetColumn: 'in_progress',
    branchPrefix: '',
    targetBotId: 'coder',
    actionKind: 'run_bot_turn' as EventActionKind,
    executionMode: 'action_worktree' as ScheduleExecutionMode,
    promptTemplate: 'Board card "{{card_title}}" moved to {{to_column}}. Prepare an isolated worktree and start implementation.',
    cooldownSeconds: '60',
    maxTriggersPerHour: '8',
    maxChainDepth: '2',
  },
];

export interface AutomationsState {
  subTab: 'automations' | 'triggers' | 'runs';
  search: string;
  showCreate: boolean;
  showCreateRule: boolean;
  title: string;
  prompt: string;
  scope: ScheduleScope;
  projectId: string;
  targetBotId: string;
  agent: AutomationDTO['agent'];
  executionMode: ScheduleExecutionMode;
  scheduleKind: ScheduleKind;
  cronExpr: string;
  runAtLocal: string;
  intervalMinutes: string;
  dayOfMonth: string;
  month: string;
  timeHour: string;
  timeMin: string;
  timePeriod: 'AM' | 'PM';
  timezone: string;
  wakePolicy: ScheduleWakePolicy;
  graceHours: string;
  templateIdx: number;
  error: string | null;
  // Event Trigger (CON-20) modal state
  ruleName: string;
  ruleTrigger: EventTriggerKind;
  ruleProjectId: string;
  ruleSourceBotId: string;
  ruleTargetColumn: string;
  ruleBranchPrefix: string;
  ruleTargetBotId: string;
  ruleActionKind: EventActionKind;
  ruleExecutionMode: ScheduleExecutionMode;
  rulePromptTemplate: string;
  ruleCooldownSeconds: string;
  ruleMaxTriggersPerHour: string;
  ruleMaxChainDepth: string;
  ruleTemplateIdx: number;
  ruleError: string | null;
}

export type AutomationsAction =
  | { type: 'set_sub_tab'; tab: 'automations' | 'triggers' | 'runs' }
  | { type: 'set_search'; search: string }
  | { type: 'set_show_create'; open: boolean }
  | { type: 'set_show_create_rule'; open: boolean }
  | { type: 'patch_form'; patch: Partial<AutomationsState> }
  | { type: 'toggle_time_period' }
  | { type: 'apply_next_template'; defaultProjectId?: string }
  | { type: 'apply_next_rule_template' };

function detectedTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

export function createInitialAutomationsState(
  initialShowCreateModal: boolean,
  defaultProjectId = '',
): AutomationsState {
  const defaultRunAt = new Date(Date.now() + 60 * 60 * 1000).toISOString().slice(0, 16);
  return {
    subTab: 'automations',
    search: '',
    showCreate: initialShowCreateModal,
    showCreateRule: false,
    title: 'Weekday PR & CI Digest',
    prompt: 'Summarize open pull requests, CI failures, and pending reviews across active threads.',
    scope: defaultProjectId ? 'project' : 'global',
    projectId: defaultProjectId,
    targetBotId: 'assistant',
    agent: 'claude',
    executionMode: 'read_only',
    scheduleKind: 'weekly',
    cronExpr: '0 9 * * 1-5',
    runAtLocal: defaultRunAt,
    intervalMinutes: '60',
    dayOfMonth: '1',
    month: '1',
    timeHour: '9',
    timeMin: '00',
    timePeriod: 'AM',
    timezone: detectedTimezone(),
    wakePolicy: 'run_on_wake',
    graceHours: '12',
    templateIdx: 0,
    error: null,
    ruleName: EVENT_TRIGGER_TEMPLATES[0].name,
    ruleTrigger: EVENT_TRIGGER_TEMPLATES[0].triggerKind,
    ruleProjectId: defaultProjectId,
    ruleSourceBotId: EVENT_TRIGGER_TEMPLATES[0].sourceBotId,
    ruleTargetColumn: EVENT_TRIGGER_TEMPLATES[0].targetColumn,
    ruleBranchPrefix: EVENT_TRIGGER_TEMPLATES[0].branchPrefix,
    ruleTargetBotId: EVENT_TRIGGER_TEMPLATES[0].targetBotId,
    ruleActionKind: EVENT_TRIGGER_TEMPLATES[0].actionKind,
    ruleExecutionMode: EVENT_TRIGGER_TEMPLATES[0].executionMode,
    rulePromptTemplate: EVENT_TRIGGER_TEMPLATES[0].promptTemplate,
    ruleCooldownSeconds: EVENT_TRIGGER_TEMPLATES[0].cooldownSeconds,
    ruleMaxTriggersPerHour: EVENT_TRIGGER_TEMPLATES[0].maxTriggersPerHour,
    ruleMaxChainDepth: EVENT_TRIGGER_TEMPLATES[0].maxChainDepth,
    ruleTemplateIdx: 0,
    ruleError: null,
  };
}

export function automationsReducer(state: AutomationsState, action: AutomationsAction): AutomationsState {
  switch (action.type) {
    case 'set_sub_tab':
      return { ...state, subTab: action.tab };
    case 'set_search':
      return { ...state, search: action.search };
    case 'set_show_create':
      return { ...state, showCreate: action.open, error: null };
    case 'set_show_create_rule':
      return { ...state, showCreateRule: action.open, ruleError: null };
    case 'patch_form': {
      const next = {
        ...state,
        ...action.patch,
        error: action.patch.error !== undefined ? action.patch.error : null,
        ruleError: action.patch.ruleError !== undefined ? action.patch.ruleError : null,
      };
      // Global schedules are always read-only digest (never touch a project worktree).
      if (next.scope === 'global' && next.executionMode === 'action_worktree') {
        next.executionMode = 'read_only';
      }
      return next;
    }
    case 'toggle_time_period':
      return { ...state, timePeriod: state.timePeriod === 'AM' ? 'PM' : 'AM' };
    case 'apply_next_template': {
      const nextIdx = (state.templateIdx + 1) % AUTOMATION_TEMPLATES.length;
      const tpl = AUTOMATION_TEMPLATES[nextIdx];
      const defaultProjectId = action.defaultProjectId ?? '';
      const scope = tpl.scope === 'project' && !defaultProjectId ? 'global' : tpl.scope;
      return {
        ...state,
        templateIdx: nextIdx,
        title: tpl.name,
        prompt: tpl.prompt,
        agent: tpl.agent,
        targetBotId: tpl.targetBotId,
        scope,
        projectId: scope === 'project' ? state.projectId || defaultProjectId : '',
        executionMode: scope === 'project' ? tpl.executionMode : 'read_only',
        scheduleKind: tpl.scheduleKind,
        wakePolicy: tpl.wakePolicy,
        error: null,
      };
    }
    case 'apply_next_rule_template': {
      const nextIdx = (state.ruleTemplateIdx + 1) % EVENT_TRIGGER_TEMPLATES.length;
      const tpl = EVENT_TRIGGER_TEMPLATES[nextIdx];
      return {
        ...state,
        ruleTemplateIdx: nextIdx,
        ruleName: tpl.name,
        ruleTrigger: tpl.triggerKind,
        ruleSourceBotId: tpl.sourceBotId,
        ruleTargetColumn: tpl.targetColumn,
        ruleBranchPrefix: tpl.branchPrefix,
        ruleTargetBotId: tpl.targetBotId,
        ruleActionKind: tpl.actionKind,
        ruleExecutionMode: tpl.executionMode,
        rulePromptTemplate: tpl.promptTemplate,
        ruleCooldownSeconds: tpl.cooldownSeconds,
        ruleMaxTriggersPerHour: tpl.maxTriggersPerHour,
        ruleMaxChainDepth: tpl.maxChainDepth,
        ruleError: null,
      };
    }
    default:
      return state;
  }
}

export function buildScheduleSpec(state: AutomationsState): ScheduleSpecDTO {
  let hour24 = Number.parseInt(state.timeHour, 10);
  if (Number.isNaN(hour24) || hour24 < 1 || hour24 > 12) hour24 = 9;
  if (state.timePeriod === 'PM' && hour24 !== 12) hour24 += 12;
  if (state.timePeriod === 'AM' && hour24 === 12) hour24 = 0;

  let minute = Number.parseInt(state.timeMin, 10);
  if (Number.isNaN(minute) || minute < 0 || minute > 59) minute = 0;

  const timezone = state.timezone.trim() || 'UTC';
  switch (state.scheduleKind) {
    case 'once': {
      const parsed = new Date(state.runAtLocal);
      return {
        kind: 'once',
        timezone,
        hour: hour24,
        minute,
        run_at: Number.isNaN(parsed.getTime()) ? new Date(Date.now() + 3600_000).toISOString() : parsed.toISOString(),
      };
    }
    case 'interval':
      return {
        kind: 'interval',
        timezone,
        hour: hour24,
        minute,
        interval_minutes: Math.max(1, Number.parseInt(state.intervalMinutes, 10) || 60),
      };
    case 'daily':
      return { kind: 'daily', timezone, hour: hour24, minute };
    case 'weekly':
      return { kind: 'weekly', timezone, hour: hour24, minute, weekdays: [1, 2, 3, 4, 5] };
    case 'monthly':
      return {
        kind: 'monthly',
        timezone,
        hour: hour24,
        minute,
        day_of_month: Math.min(31, Math.max(1, Number.parseInt(state.dayOfMonth, 10) || 1)),
      };
    case 'yearly':
      return {
        kind: 'yearly',
        timezone,
        hour: hour24,
        minute,
        month: Math.min(12, Math.max(1, Number.parseInt(state.month, 10) || 1)),
        day_of_month: Math.min(31, Math.max(1, Number.parseInt(state.dayOfMonth, 10) || 1)),
      };
    case 'cron':
    default:
      return {
        kind: 'cron',
        timezone,
        hour: hour24,
        minute,
        cron_expr: state.cronExpr.trim() || '0 9 * * 1-5',
      };
  }
}

export function buildCreateSchedulePayload(state: AutomationsState): CreateScheduleInput {
  const graceHours = Math.max(0, Number.parseInt(state.graceHours, 10) || 12);
  return {
    scope: state.scope,
    project_id: state.scope === 'project' ? state.projectId : undefined,
    name: state.title.trim(),
    prompt: state.prompt.trim(),
    target_bot_id: state.targetBotId.trim() || 'assistant',
    harness_id: state.agent,
    execution_mode: state.scope === 'project' ? state.executionMode : 'read_only',
    spec: buildScheduleSpec(state),
    wake_policy: state.wakePolicy,
    wake_grace_seconds: state.wakePolicy === 'run_on_wake' ? graceHours * 3600 : 0,
    enabled: true,
  };
}

export function buildCreateAutomationRulePayload(state: AutomationsState): CreateAutomationRuleInput {
  const cooldown = Math.max(0, Number.parseInt(state.ruleCooldownSeconds, 10) || 60);
  const maxPerHour = Math.min(120, Math.max(1, Number.parseInt(state.ruleMaxTriggersPerHour, 10) || 10));
  const maxChain = Math.min(8, Math.max(1, Number.parseInt(state.ruleMaxChainDepth, 10) || 3));
  const filter: CreateAutomationRuleInput['filter'] = {};
  if (state.ruleTrigger === 'on_task_completed' && state.ruleSourceBotId.trim()) {
    filter.source_bot_id = state.ruleSourceBotId.trim().replace(/^@/, '');
  }
  if (state.ruleTrigger === 'on_board_column_changed' && state.ruleTargetColumn.trim()) {
    filter.target_column = state.ruleTargetColumn.trim();
  }
  if ((state.ruleTrigger === 'on_ci_failed' || state.ruleTrigger === 'on_pr_comment') && state.ruleBranchPrefix.trim()) {
    filter.branch_prefix = state.ruleBranchPrefix.trim();
  }
  return {
    name: state.ruleName.trim(),
    project_id: state.ruleProjectId.trim() || undefined,
    trigger_kind: state.ruleTrigger,
    filter,
    target_bot_id: state.ruleTargetBotId.trim().replace(/^@/, '') || undefined,
    action_kind: state.ruleActionKind,
    prompt_template: state.rulePromptTemplate.trim() || undefined,
    execution_mode: state.ruleExecutionMode,
    enabled: true,
    cooldown_seconds: cooldown,
    max_triggers_per_hour: maxPerHour,
    max_chain_depth: maxChain,
  };
}

export function useAutomationsState<T extends { name: string; prompt: string }>(
  items: T[],
  initialShowCreateModal: boolean,
  defaultProjectId = '',
) {
  const [state, dispatch] = useReducer(
    automationsReducer,
    { initialShowCreateModal, defaultProjectId },
    (init) => createInitialAutomationsState(init.initialShowCreateModal, init.defaultProjectId),
  );

  const filteredAutomations = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (a) => a.name.toLowerCase().includes(q) || a.prompt.toLowerCase().includes(q),
    );
  }, [items, state.search]);

  return {
    state,
    dispatch,
    filteredAutomations,
  };
}
