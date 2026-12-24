import { useMemo, useReducer } from 'react';
import type { AutomationDTO } from '@/shared/api/types';
import type {
  CreateScheduleInput,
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

export interface AutomationsState {
  subTab: 'automations' | 'runs';
  search: string;
  showCreate: boolean;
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
}

export type AutomationsAction =
  | { type: 'set_sub_tab'; tab: 'automations' | 'runs' }
  | { type: 'set_search'; search: string }
  | { type: 'set_show_create'; open: boolean }
  | { type: 'patch_form'; patch: Partial<AutomationsState> }
  | { type: 'toggle_time_period' }
  | { type: 'apply_next_template'; defaultProjectId?: string };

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
    case 'patch_form': {
      const next = { ...state, ...action.patch, error: action.patch.error !== undefined ? action.patch.error : null };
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
