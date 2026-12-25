import { useMemo, useReducer } from 'react';
import {
  Bot,
  CalendarClock,
  CheckCircle2,
  Clock,
  ExternalLink,
  FlaskConical,
  FolderGit2,
  GitBranch,
  Globe,
  Loader2,
  PauseCircle,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
  XCircle,
  Zap,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { DataTable, createDataTableColumnHelper } from '@/shared/ui/data-table';
import { Input, Textarea } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { pushToast } from '@/shared/ui/toast';
import { cn, formatTokens } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  AutomationDTO,
  AutomationRunDTO,
  CatalogEntryDTO,
  EffectiveBotProfile,
} from '@/shared/api/types';
import {
  useAutomationExecutions,
  useAutomationRules,
  useScheduleRuns,
  useSchedules,
} from '../api/queries';
import { useAutomationRuleMutations, useScheduleMutations } from '../api/commands';
import type {
  AutomationDryRunResultDTO,
  AutomationExecutionDTO,
  AutomationRuleDTO,
  CreateAutomationRuleInput,
  DispatchAutomationEventInput,
  EventTriggerKind,
  ScheduleExecutionMode,
  ScheduleKind,
  ScheduleRunDTO,
  ScheduleScope,
  ScheduleWakePolicy,
  ScheduledTaskDTO,
} from '../api/types';
import {
  buildCreateAutomationRulePayload,
  buildCreateSchedulePayload,
  useAutomationsState,
} from '../hooks/useAutomationsState';
import { EventTriggerModal } from './EventTriggerModal';

export interface AutomationsViewProps {
  transport?: DaemonTransport | null;
  projects?: CatalogEntryDTO[];
  bots?: EffectiveBotProfile[];
  automations?: AutomationDTO[];
  eventRules?: AutomationRuleDTO[];
  runs?: AutomationRunDTO[];
  initialShowCreateModal?: boolean;
  onToggleAutomation?: (id: string, enabled: boolean) => void;
  onCreateAutomation?: (item: Omit<AutomationDTO, 'id'>) => void;
  onCreateEventRule?: (input: CreateAutomationRuleInput) => void;
  onTrustEventRule?: (id: string) => void;
  onRunNow?: (id: string) => void;
}

interface UnifiedScheduleRow {
  id: string;
  name: string;
  prompt: string;
  scope: ScheduleScope;
  projectId?: string;
  projectName?: string;
  targetBotId: string;
  harnessId?: string;
  executionMode: ScheduleExecutionMode;
  scheduleSummary: string;
  wakePolicy: ScheduleWakePolicy;
  enabled: boolean;
  nextRunAt?: string;
  lastRunAt?: string;
  lastRunStatus?: string;
  version?: number;
}

interface UnifiedRunRow {
  id: string;
  status: string;
  scheduleName: string;
  bot: string;
  mode: string;
  trigger: string;
  summary: string;
  tokensLabel: string;
  draftPrUrl?: string;
  worktreeId?: string;
  startedAt: string;
  durationLabel: string;
}

function formatSpecSummary(task: ScheduledTaskDTO): string {
  const s = task.spec;
  const hhmm = `${String(s.hour).padStart(2, '0')}:${String(s.minute).padStart(2, '0')}`;
  switch (s.kind) {
    case 'once':
      return s.run_at ? `Once · ${new Date(s.run_at).toLocaleString()}` : 'Once';
    case 'interval':
      return `Every ${s.interval_minutes ?? 60}m`;
    case 'daily':
      return `Daily · ${hhmm} ${s.timezone}`;
    case 'weekly':
      return `Weekly · ${hhmm} ${s.timezone}`;
    case 'monthly':
      return `Monthly (day ${s.day_of_month ?? 1}) · ${hhmm}`;
    case 'yearly':
      return `Yearly (${s.month ?? 1}/${s.day_of_month ?? 1}) · ${hhmm}`;
    case 'cron':
      return `Cron ${s.cron_expr || ''} (${s.timezone})`;
    default:
      return s.kind;
  }
}

function formatDuration(startedAt: string, finishedAt?: string): string {
  if (!finishedAt) return 'running';
  const ms = Math.max(0, Date.parse(finishedAt) - Date.parse(startedAt));
  if (Number.isNaN(ms)) return '—';
  if (ms < 1000) return `${ms}ms`;
  const secs = Math.round(ms / 1000);
  if (secs < 60) return `${secs}s`;
  return `${Math.floor(secs / 60)}m ${secs % 60}s`;
}

function formatShortTime(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function triggerKindLabel(kind: EventTriggerKind): string {
  switch (kind) {
    case 'on_task_completed':
      return 'Task Completed';
    case 'on_ci_failed':
      return 'CI Failed';
    case 'on_pr_comment':
      return 'PR Comment';
    case 'on_board_column_changed':
      return 'Board Column';
    default:
      return kind;
  }
}

const runColHelper = createDataTableColumnHelper<UnifiedRunRow>();
const runColumns = runColHelper.columns([
  runColHelper.accessor('status', {
    header: 'Status',
    cell: (info) => {
      const s = info.getValue();
      const variant =
        s === 'completed' || s === 'passed' || s === 'executed'
          ? 'success'
          : s === 'failed'
            ? 'destructive'
            : s.startsWith('skipped')
              ? 'secondary'
              : 'info';
      return <Badge variant={variant}>{s.replaceAll('_', ' ')}</Badge>;
    },
  }),
  runColHelper.accessor('scheduleName', {
    header: 'Schedule',
    cell: (info) => (
      <div className="space-y-0.5">
        <div className="font-semibold text-foreground">{info.getValue()}</div>
        <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
          <span>{info.row.original.mode === 'action_worktree' ? 'Worktree -> Draft PR' : 'Read-only Digest'}</span>
          <span>·</span>
          <span>{info.row.original.trigger}</span>
        </div>
      </div>
    ),
  }),
  runColHelper.accessor('bot', {
    header: 'Bot',
    cell: (info) => (
      <Badge variant="outline" className="font-mono text-[10px]">
        {info.getValue()}
      </Badge>
    ),
  }),
  runColHelper.accessor('summary', {
    header: 'Outcome',
    cell: (info) => (
      <div className="max-w-xs space-y-0.5">
        <div className="text-[11.5px] text-muted-foreground line-clamp-2">{info.getValue()}</div>
        {info.row.original.draftPrUrl && (
          <a
            href={info.row.original.draftPrUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-[10.5px] text-primary hover:underline"
          >
            <ExternalLink className="h-2.5 w-2.5" />
            <span>Draft PR</span>
          </a>
        )}
      </div>
    ),
  }),
  runColHelper.accessor('tokensLabel', {
    header: 'Tokens',
    cell: (info) => <span className="font-mono text-[10.5px] text-muted-foreground">{info.getValue()}</span>,
  }),
  runColHelper.accessor('startedAt', {
    header: 'Started',
    cell: (info) => <span className="font-mono text-[10.5px] text-muted-foreground">{info.getValue()}</span>,
  }),
  runColHelper.accessor('durationLabel', {
    header: 'Duration',
    cell: (info) => <span className="font-mono text-[10.5px] text-muted-foreground">{info.getValue()}</span>,
  }),
]);

interface AutomationsOverlayState {
  dryRun: {
    rule: AutomationRuleDTO;
    event: DispatchAutomationEventInput;
    results: AutomationDryRunResultDTO[];
  } | null;
  pendingDelete: { kind: 'schedule' | 'rule'; id: string; name: string } | null;
  editSchedule: {
    id: string;
    version?: number;
    name: string;
    prompt: string;
    targetBotId: string;
  } | null;
  editRule: {
    id: string;
    name: string;
    promptTemplate: string;
    targetBotId: string;
    cooldownSeconds: number;
    maxTriggersPerHour: number;
    maxChainDepth: number;
  } | null;
}

type AutomationsOverlayAction =
  | { type: 'set_dry_run'; payload: AutomationsOverlayState['dryRun'] }
  | { type: 'set_delete'; payload: AutomationsOverlayState['pendingDelete'] }
  | { type: 'set_edit_schedule'; payload: AutomationsOverlayState['editSchedule'] }
  | { type: 'patch_edit_schedule'; patch: Partial<NonNullable<AutomationsOverlayState['editSchedule']>> }
  | { type: 'set_edit_rule'; payload: AutomationsOverlayState['editRule'] }
  | { type: 'patch_edit_rule'; patch: Partial<NonNullable<AutomationsOverlayState['editRule']>> };

const INITIAL_OVERLAY_STATE: AutomationsOverlayState = {
  dryRun: null,
  pendingDelete: null,
  editSchedule: null,
  editRule: null,
};

function overlayReducer(state: AutomationsOverlayState, action: AutomationsOverlayAction): AutomationsOverlayState {
  switch (action.type) {
    case 'set_dry_run':
      return { ...state, dryRun: action.payload };
    case 'set_delete':
      return { ...state, pendingDelete: action.payload };
    case 'set_edit_schedule':
      return { ...state, editSchedule: action.payload };
    case 'patch_edit_schedule':
      return state.editSchedule ? { ...state, editSchedule: { ...state.editSchedule, ...action.patch } } : state;
    case 'set_edit_rule':
      return { ...state, editRule: action.payload };
    case 'patch_edit_rule':
      return state.editRule ? { ...state, editRule: { ...state.editRule, ...action.patch } } : state;
    default:
      return state;
  }
}

export function AutomationsView({
  transport = null,
  projects = [],
  bots = [],
  automations = [],
  eventRules = [],
  runs = [],
  initialShowCreateModal = false,
  onToggleAutomation,
  onCreateAutomation,
  onCreateEventRule,
  onTrustEventRule,
  onRunNow,
}: AutomationsViewProps) {
  const isLive = Boolean(transport);
  const schedulesQuery = useSchedules(transport);
  const runsQuery = useScheduleRuns(transport);
  const mutations = useScheduleMutations(transport);
  const rulesQuery = useAutomationRules(transport);
  const execsQuery = useAutomationExecutions(transport);
  const ruleMutations = useAutomationRuleMutations(transport);
  const [overlay, dispatchOverlay] = useReducer(overlayReducer, INITIAL_OVERLAY_STATE);

  const projectNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const p of projects) {
      map.set(p.project.id, p.project.name);
    }
    return map;
  }, [projects]);

  const unifiedSchedules = useMemo<UnifiedScheduleRow[]>(() => {
    if (isLive) {
      return (schedulesQuery.data?.schedules ?? []).map((t) => ({
        id: t.id,
        name: t.name,
        prompt: t.prompt,
        scope: t.scope,
        projectId: t.project_id,
        projectName: t.project_id ? projectNames.get(t.project_id) ?? t.project_id : undefined,
        targetBotId: t.target_bot_id,
        harnessId: t.harness_id,
        executionMode: t.execution_mode,
        scheduleSummary: formatSpecSummary(t),
        wakePolicy: t.wake_policy,
        enabled: t.enabled,
        nextRunAt: t.next_run_at,
        lastRunAt: t.last_run_at,
        lastRunStatus: t.last_run_status,
        version: t.version,
      }));
    }
    return automations.map((a) => ({
      id: a.id,
      name: a.name,
      prompt: a.prompt,
      scope: a.target.startsWith('@') ? 'global' : 'project',
      projectName: a.target.startsWith('@') ? undefined : a.target,
      targetBotId: a.target.startsWith('@') ? a.target.slice(1) : 'assistant',
      harnessId: a.agent,
      executionMode: a.workspaceMode === 'worktree' ? 'action_worktree' : 'read_only',
      scheduleSummary: `${a.scheduleLabel} · ${a.timeLabel}`,
      wakePolicy: 'skip',
      enabled: a.enabled,
      lastRunAt: a.lastRunAt,
      lastRunStatus: a.lastRunStatus,
    }));
  }, [isLive, schedulesQuery.data, projectNames, automations]);

  const activeEventRules = useMemo<AutomationRuleDTO[]>(() => {
    if (isLive) {
      return rulesQuery.data?.rules ?? [];
    }
    return eventRules;
  }, [isLive, rulesQuery.data, eventRules]);

  const ruleNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const r of activeEventRules) {
      map.set(r.id, r.name);
    }
    return map;
  }, [activeEventRules]);

  const unifiedRuns = useMemo<UnifiedRunRow[]>(() => {
    if (isLive) {
      const schedRows: Array<UnifiedRunRow & { sortTs: number }> = (runsQuery.data ?? []).map(
        (r: ScheduleRunDTO) => ({
          id: r.id,
          status: r.status,
          scheduleName: r.schedule_name || r.schedule_id,
          bot: `@${r.target_bot_id}`,
          mode: r.execution_mode,
          trigger: r.trigger_kind,
          summary: r.error_reason || r.summary || '—',
          tokensLabel:
            r.input_tokens + r.output_tokens > 0 ? formatTokens(r.input_tokens + r.output_tokens) : '—',
          draftPrUrl: r.draft_pr_url,
          worktreeId: r.worktree_id,
          startedAt: formatShortTime(r.started_at),
          durationLabel: formatDuration(r.started_at, r.finished_at),
          sortTs: Date.parse(r.started_at) || 0,
        }),
      );
      const eventRows: Array<UnifiedRunRow & { sortTs: number }> = (execsQuery.data ?? []).map(
        (e: AutomationExecutionDTO) => ({
          id: e.id,
          status: e.status,
          scheduleName: ruleNameById.get(e.rule_id) || e.rule_id,
          bot: `depth ${e.chain_depth}`,
          mode: e.worktree_id ? 'action_worktree' : 'read_only',
          trigger: triggerKindLabel(e.trigger_kind),
          summary: e.reason || e.summary || e.entity_key,
          tokensLabel: '—',
          worktreeId: e.worktree_id,
          startedAt: formatShortTime(e.started_at),
          durationLabel: formatDuration(e.started_at, e.finished_at),
          sortTs: Date.parse(e.started_at) || 0,
        }),
      );
      return [...schedRows, ...eventRows].sort((a, b) => b.sortTs - a.sortTs);
    }
    return runs.map((r) => ({
      id: r.id,
      status: r.status,
      scheduleName: r.automationName,
      bot: r.agent,
      mode: 'read_only',
      trigger: 'scheduled',
      summary: r.summary,
      tokensLabel: '—',
      startedAt: r.startedAt,
      durationLabel: r.durationLabel,
    }));
  }, [isLive, runsQuery.data, execsQuery.data, ruleNameById, runs]);

  const globalPaused = isLive
    ? Boolean(schedulesQuery.data?.global_paused || rulesQuery.data?.global_paused)
    : false;
  const defaultProjectId = projects[0]?.project.id ?? '';
  const { state, dispatch, filteredAutomations } = useAutomationsState(
    unifiedSchedules,
    initialShowCreateModal,
    defaultProjectId,
  );

  const filteredEventRules = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    if (!q) return activeEventRules;
    return activeEventRules.filter(
      (r) =>
        r.name.toLowerCase().includes(q) ||
        r.trigger_kind.toLowerCase().includes(q) ||
        (r.target_bot_id ?? '').toLowerCase().includes(q) ||
        (r.prompt_template ?? '').toLowerCase().includes(q),
    );
  }, [activeEventRules, state.search]);

  const botOptions = useMemo(() => {
    if (bots.length > 0) {
      return bots.map((b) => ({ id: b.id, label: `${b.name || b.id} (@${b.id})` }));
    }
    return [
      { id: 'assistant', label: 'Assistant (@assistant)' },
      { id: 'coder', label: 'Coder (@coder)' },
      { id: 'reviewer', label: 'Reviewer (@reviewer)' },
      { id: 'tester', label: 'Tester (@tester)' },
    ];
  }, [bots]);

  const handleCreateSubmit = async () => {
    if (!state.title.trim() || !state.prompt.trim()) {
      dispatch({ type: 'patch_form', patch: { error: 'Title and prompt are required.' } });
      return;
    }
    if (state.scope === 'project' && isLive && !state.projectId) {
      dispatch({ type: 'patch_form', patch: { error: 'Select a project or switch scope to Global.' } });
      return;
    }

    if (isLive) {
      try {
        const payload = buildCreateSchedulePayload(state);
        await mutations.create.mutateAsync(payload);
        dispatch({ type: 'set_show_create', open: false });
      } catch (err) {
        dispatch({
          type: 'patch_form',
          patch: { error: err instanceof Error ? err.message : String(err) },
        });
      }
      return;
    }

    onCreateAutomation?.({
      name: state.title.trim(),
      prompt: state.prompt.trim(),
      agent: state.agent,
      openIn: 'chat',
      host: 'Local Daemon',
      target: state.scope === 'project' ? state.projectId || 'project' : `@${state.targetBotId}`,
      workspaceMode: state.executionMode === 'action_worktree' ? 'worktree' : 'new_run',
      sessionMode: 'fresh',
      scheduleLabel: state.scheduleKind,
      timeLabel: `${state.timeHour}:${state.timeMin} ${state.timePeriod}`,
      graceLabel: `${state.graceHours} hours`,
      enabled: true,
    });
    dispatch({ type: 'set_show_create', open: false });
  };

  const handleToggle = (row: UnifiedScheduleRow, enabled: boolean) => {
    if (isLive) {
      mutations.update.mutate({ id: row.id, enabled, expected_version: row.version });
    } else {
      onToggleAutomation?.(row.id, enabled);
    }
  };

  const handleRunNow = (id: string) => {
    if (isLive) {
      mutations.runNow.mutate(id);
    } else {
      onRunNow?.(id);
    }
  };

  const handleDelete = (row: UnifiedScheduleRow) => {
    if (!isLive) return;
    dispatchOverlay({ type: 'set_delete', payload: { kind: 'schedule', id: row.id, name: row.name } });
  };

  const handleCreateRuleSubmit = async () => {
    if (!state.ruleName.trim()) {
      dispatch({ type: 'patch_form', patch: { ruleError: 'Event trigger name is required.' } });
      return;
    }
    const payload = buildCreateAutomationRulePayload(state);
    if (isLive) {
      try {
        await ruleMutations.createRule.mutateAsync(payload);
        dispatch({ type: 'set_show_create_rule', open: false });
      } catch (err) {
        dispatch({
          type: 'patch_form',
          patch: { ruleError: err instanceof Error ? err.message : String(err) },
        });
      }
      return;
    }
    onCreateEventRule?.(payload);
    dispatch({ type: 'set_show_create_rule', open: false });
  };

  const buildSyntheticTestEvent = (rule: AutomationRuleDTO): DispatchAutomationEventInput => ({
    trigger_kind: rule.trigger_kind,
    project_id: rule.project_id || defaultProjectId,
    thread_id: 'test-thread',
    source_bot_id: rule.filter.source_bot_id || 'coder',
    branch: rule.filter.branch_prefix ? `${rule.filter.branch_prefix}test` : 'main',
    pr_number: rule.trigger_kind === 'on_ci_failed' || rule.trigger_kind === 'on_pr_comment' ? 1 : 0,
    card_id: rule.trigger_kind === 'on_board_column_changed' ? 'test-card' : undefined,
    card_title: rule.trigger_kind === 'on_board_column_changed' ? 'Test Board Card' : undefined,
    from_column: rule.trigger_kind === 'on_board_column_changed' ? 'backlog' : undefined,
    to_column: rule.filter.target_column || 'in_progress',
    assigned_bot_id: rule.target_bot_id || 'coder',
    ci_summary: rule.trigger_kind === 'on_ci_failed' ? 'Synthetic CI test failure' : undefined,
    comment_author: rule.trigger_kind === 'on_pr_comment' ? 'reviewer' : undefined,
    comment_body: rule.trigger_kind === 'on_pr_comment' ? 'Synthetic PR review comment' : undefined,
    success: rule.trigger_kind !== 'on_ci_failed',
  });

  const handleDryRunRule = async (rule: AutomationRuleDTO) => {
    if (!isLive) return;
    const syntheticEvent = buildSyntheticTestEvent(rule);
    const res = await ruleMutations.dryRunEvent.mutateAsync(syntheticEvent);
    dispatchOverlay({
      type: 'set_dry_run',
      payload: { rule, event: syntheticEvent, results: res.results ?? [] },
    });
  };

  return (
    <div className="relative flex h-full flex-col bg-background text-foreground overflow-hidden">
      {/* Header */}
      <header className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-border bg-panel/70 px-4">
        <div className="flex items-center gap-2">
          <CalendarClock className="h-4 w-4 text-violet-400" />
          <h1 className="text-xs font-semibold">Scheduled Tasks & Automations</h1>
          <Badge variant={globalPaused ? 'destructive' : 'secondary'} className="font-mono text-[10px]">
            {globalPaused
              ? 'Globally Paused'
              : `${unifiedSchedules.filter((a) => a.enabled).length + activeEventRules.filter((r) => r.enabled).length} active`}
          </Badge>
        </div>

        <div className="flex items-center gap-2">
          {isLive && (
            <Button
              size="sm"
              variant={globalPaused ? 'destructive' : 'outline'}
              onClick={() => mutations.setGlobalPaused.mutate(!globalPaused)}
              disabled={mutations.setGlobalPaused.isPending}
              className="h-7 text-[11px]"
            >
              <PauseCircle className="h-3.5 w-3.5" />
              <span>{globalPaused ? 'Resume All' : 'Pause All'}</span>
            </Button>
          )}
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Refresh automations"
            onClick={() => {
              if (isLive) {
                void schedulesQuery.refetch();
                void runsQuery.refetch();
                void rulesQuery.refetch();
                void execsQuery.refetch();
              }
            }}
          >
            <RefreshCw
              className={cn(
                'h-3.5 w-3.5',
                (schedulesQuery.isFetching ||
                  runsQuery.isFetching ||
                  rulesQuery.isFetching ||
                  execsQuery.isFetching) &&
                  'animate-spin',
              )}
            />
          </Button>
          {state.subTab === 'triggers' ? (
            <Button size="sm" onClick={() => dispatch({ type: 'set_show_create_rule', open: true })}>
              <Zap className="h-3.5 w-3.5" />
              <span>New Event Trigger</span>
            </Button>
          ) : (
            <Button size="sm" onClick={() => dispatch({ type: 'set_show_create', open: true })}>
              <Plus className="h-3.5 w-3.5" />
              <span>New Schedule</span>
            </Button>
          )}
        </div>
      </header>

      {/* Sub-tabs + Search */}
      <div className="flex items-center justify-between gap-3 border-b border-border/80 bg-panel/35 px-4">
        <div className="flex items-center gap-4">
          {(
            [
              { id: 'automations', label: `Schedules (${unifiedSchedules.length})` },
              { id: 'triggers', label: `Event Triggers (${activeEventRules.length})` },
              { id: 'runs', label: `Run History (${unifiedRuns.length})` },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => dispatch({ type: 'set_sub_tab', tab: tab.id })}
              className={cn(
                'relative py-2.5 text-[11.5px] font-medium transition-colors cursor-pointer',
                state.subTab === tab.id
                  ? 'text-foreground after:absolute after:bottom-0 after:left-0 after:right-0 after:h-[2px] after:bg-primary'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <div className="relative w-52 py-1.5">
          <Search className="pointer-events-none absolute left-2 top-3 h-3.5 w-3.5 text-muted-foreground" />
          <Input
            value={state.search}
            onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
            placeholder="Search schedules..."
            className="h-7 pl-7 text-[11.5px]"
          />
        </div>
      </div>

      {/* Main Content */}
      <div className="flex-1 overflow-y-auto p-4 max-w-5xl w-full mx-auto space-y-2.5">
        {state.subTab === 'automations' ? (
          filteredAutomations.length === 0 ? (
            <div className="rounded-xl border border-dashed border-border/80 bg-card/50 p-8 text-center space-y-2">
              <CalendarClock className="mx-auto h-6 w-6 text-muted-foreground/70" />
              <div className="text-xs font-medium text-foreground">No scheduled tasks configured yet</div>
              <p className="text-[11.5px] text-muted-foreground max-w-md mx-auto">
                Create a global Read-only Digest or a project Action schedule that runs in its own isolated
                worktree and stops at a Draft PR.
              </p>
              <Button size="sm" onClick={() => dispatch({ type: 'set_show_create', open: true })}>
                <Plus className="h-3.5 w-3.5" />
                <span>Create First Schedule</span>
              </Button>
            </div>
          ) : (
            filteredAutomations.map((row) => (
              <div
                key={row.id}
                className={cn(
                  'rounded-xl border border-border bg-card p-3.5 flex items-start justify-between gap-4 transition-colors hover:border-border/90',
                  (!row.enabled || globalPaused) && 'opacity-65',
                )}
              >
                <div className="min-w-0 flex-1 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-xs font-semibold text-foreground">{row.name}</span>
                    <Badge variant="outline" className="text-[10px]">
                      {row.scope === 'global' ? (
                        <Globe className="h-2.5 w-2.5 text-sky-400" />
                      ) : (
                        <FolderGit2 className="h-2.5 w-2.5 text-violet-400" />
                      )}
                      <span>{row.scope === 'global' ? 'Global' : row.projectName || 'Project'}</span>
                    </Badge>
                    <Badge variant="default" className="font-mono text-[10px]">
                      @{row.targetBotId}
                    </Badge>
                    <Badge variant="outline" className="text-[10px]">
                      <Clock className="h-2.5 w-2.5" /> {row.scheduleSummary}
                    </Badge>
                    <Badge
                      variant={row.executionMode === 'action_worktree' ? 'secondary' : 'outline'}
                      className="text-[10px]"
                    >
                      {row.executionMode === 'action_worktree' ? (
                        <>
                          <GitBranch className="h-2.5 w-2.5 text-amber-400" /> Action · Isolated Worktree
                        </>
                      ) : (
                        <>
                          <ShieldCheck className="h-2.5 w-2.5 text-emerald-400" /> Read-only Digest
                        </>
                      )}
                    </Badge>
                    <Badge variant="secondary" className="text-[10px]">
                      Wake: {row.wakePolicy === 'run_on_wake' ? 'Run once on wake' : 'Skip missed'}
                    </Badge>
                  </div>

                  <p className="text-[11.5px] text-muted-foreground line-clamp-2">{row.prompt}</p>

                  <div className="flex flex-wrap items-center gap-3 text-[10.5px] text-muted-foreground/85 font-mono">
                    {row.nextRunAt && <span>Next: {formatShortTime(row.nextRunAt)}</span>}
                    {row.lastRunAt && (
                      <span className="inline-flex items-center gap-1">
                        {row.lastRunStatus === 'completed' || row.lastRunStatus === 'passed' ? (
                          <CheckCircle2 className="h-3 w-3 text-emerald-400" />
                        ) : row.lastRunStatus === 'failed' ? (
                          <XCircle className="h-3 w-3 text-rose-400" />
                        ) : (
                          <Clock className="h-3 w-3 text-amber-400" />
                        )}
                        Last: {formatShortTime(row.lastRunAt)} ({row.lastRunStatus || 'ok'})
                      </span>
                    )}
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={mutations.runNow.isPending}
                    onClick={() => handleRunNow(row.id)}
                  >
                    {mutations.runNow.isPending && mutations.runNow.variables === row.id ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (
                      <Play className="h-3 w-3" />
                    )}
                    <span>Run</span>
                  </Button>
                  <Switch
                    checked={row.enabled}
                    onCheckedChange={(v) => handleToggle(row, v)}
                    aria-label={`Toggle ${row.name}`}
                  />
                  {isLive && (
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={`Edit ${row.name}`}
                      onClick={() =>
                        dispatchOverlay({
                          type: 'set_edit_schedule',
                          payload: {
                            id: row.id,
                            version: row.version,
                            name: row.name,
                            prompt: row.prompt,
                            targetBotId: row.targetBotId,
                          },
                        })
                      }
                      className="text-muted-foreground hover:text-foreground"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                  )}
                  {isLive && (
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={`Delete ${row.name}`}
                      onClick={() => handleDelete(row)}
                      className="text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </div>
              </div>
            ))
          )
        ) : state.subTab === 'triggers' ? (
          <div className="space-y-2.5">
            {isLive && defaultProjectId && (
              <div className="flex items-center justify-between rounded-xl border border-border/80 bg-panel/40 px-3.5 py-2 text-[11.5px]">
                <span className="text-muted-foreground">
                  Repository <code>.conduit/automations.json</code> rules always start untrusted and disabled until approved.
                </span>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={ruleMutations.scanRepo.isPending}
                  onClick={() => ruleMutations.scanRepo.mutate(defaultProjectId)}
                  className="h-7 text-[11px]"
                >
                  {ruleMutations.scanRepo.isPending ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <FolderGit2 className="h-3 w-3" />
                  )}
                  <span>Scan .conduit/</span>
                </Button>
              </div>
            )}
            {filteredEventRules.length === 0 ? (
              <div className="rounded-xl border border-dashed border-border/80 bg-card/50 p-8 text-center space-y-2">
                <Zap className="mx-auto h-6 w-6 text-amber-400/80" />
                <div className="text-xs font-medium text-foreground">No event triggers configured yet</div>
                <p className="text-[11.5px] text-muted-foreground max-w-md mx-auto">
                  Automatically chain bots on task completion, triage failing CI, forward PR comments, or start an
                  isolated worktree when a Kanban card moves — protected by built-in loop guards.
                </p>
                <Button size="sm" onClick={() => dispatch({ type: 'set_show_create_rule', open: true })}>
                  <Zap className="h-3.5 w-3.5" />
                  <span>Create First Event Trigger</span>
                </Button>
              </div>
            ) : (
              filteredEventRules.map((rule) => (
                <div
                  key={rule.id}
                  className={cn(
                    'rounded-xl border border-border bg-card p-3.5 flex items-start justify-between gap-4 transition-colors hover:border-border/90',
                    (!rule.enabled || !rule.trusted || globalPaused) && 'opacity-70',
                  )}
                >
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-xs font-semibold text-foreground">{rule.name}</span>
                      <Badge variant="secondary" className="text-[10px]">
                        <Zap className="h-2.5 w-2.5 text-amber-400" />
                        <span>{triggerKindLabel(rule.trigger_kind)}</span>
                      </Badge>
                      <Badge variant="outline" className="text-[10px]">
                        {rule.project_id ? (
                          <>
                            <FolderGit2 className="h-2.5 w-2.5 text-violet-400" />
                            <span>{projectNames.get(rule.project_id) ?? rule.project_id}</span>
                          </>
                        ) : (
                          <>
                            <Globe className="h-2.5 w-2.5 text-sky-400" />
                            <span>All Projects</span>
                          </>
                        )}
                      </Badge>
                      {rule.filter.source_bot_id && (
                        <Badge variant="outline" className="font-mono text-[10px]">
                          from @{rule.filter.source_bot_id}
                        </Badge>
                      )}
                      {rule.filter.target_column && (
                        <Badge variant="outline" className="font-mono text-[10px]">
                          to {rule.filter.target_column}
                        </Badge>
                      )}
                      {rule.target_bot_id && (
                        <Badge variant="default" className="font-mono text-[10px]">
                          @{rule.target_bot_id}
                        </Badge>
                      )}
                      <Badge variant="outline" className="text-[10px]">
                        {rule.execution_mode === 'action_worktree' ? (
                          <>
                            <GitBranch className="h-2.5 w-2.5 text-amber-400" /> Isolated Worktree
                          </>
                        ) : (
                          <>
                            <ShieldCheck className="h-2.5 w-2.5 text-emerald-400" /> Read-only
                          </>
                        )}
                      </Badge>
                      {rule.source === 'repo' && (
                        <Badge variant={rule.trusted ? 'outline' : 'destructive'} className="text-[10px]">
                          <ShieldAlert className="h-2.5 w-2.5" />
                          <span>{rule.trusted ? '.conduit/ Trusted' : '.conduit/ Untrusted'}</span>
                        </Badge>
                      )}
                    </div>

                    {rule.prompt_template && (
                      <p className="text-[11.5px] text-muted-foreground line-clamp-2">{rule.prompt_template}</p>
                    )}

                    <div className="flex flex-wrap items-center gap-3 text-[10.5px] text-muted-foreground/85 font-mono">
                      <span>Cooldown: {rule.cooldown_seconds}s</span>
                      <span>Cap: {rule.max_triggers_per_hour}/hr</span>
                      <span>Max chain: {rule.max_chain_depth}</span>
                      {rule.last_triggered_at && (
                        <span>Last fired: {formatShortTime(rule.last_triggered_at)}</span>
                      )}
                    </div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0">
                    {!rule.trusted ? (
                      <Button
                        size="sm"
                        variant="default"
                        disabled={ruleMutations.trustRule.isPending}
                        onClick={() => {
                          if (isLive) {
                            ruleMutations.trustRule.mutate({ id: rule.id, enable: true });
                          } else {
                            onTrustEventRule?.(rule.id);
                          }
                        }}
                      >
                        <ShieldCheck className="h-3.5 w-3.5" />
                        <span>Approve & Trust</span>
                      </Button>
                    ) : (
                      <>
                        {isLive && (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={ruleMutations.dryRunEvent.isPending}
                            onClick={() => void handleDryRunRule(rule)}
                          >
                            <FlaskConical className="h-3 w-3" />
                            <span>Dry-Run</span>
                          </Button>
                        )}
                        <Switch
                          checked={rule.enabled}
                          onCheckedChange={(enabled) => {
                            if (isLive) {
                              ruleMutations.updateRule.mutate({ id: rule.id, enabled });
                            }
                          }}
                          aria-label={`Toggle ${rule.name}`}
                        />
                      </>
                    )}
                    {isLive && (
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        aria-label={`Edit ${rule.name}`}
                        onClick={() =>
                          dispatchOverlay({
                            type: 'set_edit_rule',
                            payload: {
                              id: rule.id,
                              name: rule.name,
                              promptTemplate: rule.prompt_template ?? '',
                              targetBotId: rule.target_bot_id ?? '',
                              cooldownSeconds: rule.cooldown_seconds,
                              maxTriggersPerHour: rule.max_triggers_per_hour,
                              maxChainDepth: rule.max_chain_depth,
                            },
                          })
                        }
                        className="text-muted-foreground hover:text-foreground"
                      >
                        <Pencil className="h-3.5 w-3.5" />
                      </Button>
                    )}
                    {isLive && (
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        aria-label={`Delete ${rule.name}`}
                        onClick={() =>
                          dispatchOverlay({
                            type: 'set_delete',
                            payload: { kind: 'rule', id: rule.id, name: rule.name },
                          })
                        }
                        className="text-muted-foreground hover:text-destructive"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        ) : (
          <div className="rounded-xl border border-border bg-card overflow-hidden">
            <DataTable
              data={unifiedRuns}
              columns={runColumns}
              globalFilter={state.search}
              emptyMessage="No automation runs or event trigger executions recorded yet."
            />
          </div>
        )}
      </div>

      {/* Create Schedule Modal */}
      {state.showCreate && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Create scheduled task"
          className="absolute inset-0 z-30 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
        >
          <div className="flex max-h-[92%] w-full max-w-[940px] flex-col overflow-hidden rounded-2xl border border-border bg-card shadow-2xl">
            <div className="flex items-center justify-between border-b border-border px-5 py-3">
              <span className="text-xs font-semibold text-foreground">Create Scheduled Task</span>
              <div className="flex items-center gap-2">
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => dispatch({ type: 'apply_next_template', defaultProjectId })}
                >
                  <Sparkles className="h-3.5 w-3.5 text-violet-300" />
                  <span>Use template</span>
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  onClick={() => dispatch({ type: 'set_show_create', open: false })}
                  aria-label="Close modal"
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
            </div>

            {state.error && (
              <div className="border-b border-destructive/30 bg-destructive/10 px-5 py-2 text-xs text-destructive">
                {state.error}
              </div>
            )}

            <div className="grid flex-1 min-h-0 grid-cols-1 md:grid-cols-[1fr_320px] divide-y md:divide-y-0 md:divide-x divide-border overflow-hidden">
              {/* Left: Title + Prompt */}
              <div className="flex flex-col p-5 space-y-3 min-h-0">
                <input
                  value={state.title}
                  onChange={(e) => dispatch({ type: 'patch_form', patch: { title: e.target.value } })}
                  aria-label="Schedule title"
                  placeholder="Schedule name..."
                  className="bg-transparent text-xl font-semibold tracking-tight text-foreground placeholder:text-muted-foreground/50 focus:outline-none"
                />
                <div className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Prompt
                </div>
                <textarea
                  value={state.prompt}
                  onChange={(e) => dispatch({ type: 'patch_form', patch: { prompt: e.target.value } })}
                  aria-label="Schedule prompt"
                  placeholder="Describe what the bot should inspect or execute..."
                  className="flex-1 min-h-[240px] w-full resize-none rounded-xl border border-border bg-background/70 p-3.5 text-xs leading-relaxed text-foreground placeholder:text-muted-foreground/60 focus:outline-none focus:ring-1 focus:ring-ring"
                />
                <div className="text-[11px] text-muted-foreground">
                  {state.executionMode === 'action_worktree'
                    ? 'Runs in a brand-new isolated worktree and stops at a Draft PR. Never touches active user worktrees or merges.'
                    : 'Runs read-only inside an Automation digest thread or Bot Home Chat and sends a summary notification.'}
                </div>
              </div>

              {/* Right: Scope, Mode, Schedule & Wake Policy */}
              <div className="overflow-y-auto p-4 space-y-3.5 bg-panel/45 text-xs">
                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Scope
                  </label>
                  <div className="grid grid-cols-2 rounded-lg border border-border bg-background/70 p-0.5">
                    {(
                      [
                        { id: 'global', label: 'Global' },
                        { id: 'project', label: 'Project' },
                      ] as const
                    ).map((s) => (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() =>
                          dispatch({
                            type: 'patch_form',
                            patch: {
                              scope: s.id,
                              projectId: s.id === 'project' ? state.projectId || defaultProjectId : '',
                            },
                          })
                        }
                        className={cn(
                          'rounded-md py-1 text-[11px] font-medium cursor-pointer transition-colors',
                          state.scope === s.id
                            ? 'bg-accent text-foreground'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {s.label}
                      </button>
                    ))}
                  </div>
                </div>

                {state.scope === 'project' && (
                  <div className="space-y-1">
                    <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                      Project
                    </label>
                    <Select
                      value={state.projectId}
                      onValueChange={(projectId) => dispatch({ type: 'patch_form', patch: { projectId } })}
                    >
                      <SelectTrigger size="md" aria-label="Target project">
                        <SelectValue placeholder="Select project" />
                      </SelectTrigger>
                      <SelectContent>
                        {projects.map((entry) => (
                          <SelectItem key={entry.project.id} value={entry.project.id}>
                            <FolderGit2 className="h-3.5 w-3.5 text-violet-400" />
                            {entry.project.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Target Bot
                  </label>
                  <Select
                    value={state.targetBotId}
                    onValueChange={(targetBotId) => dispatch({ type: 'patch_form', patch: { targetBotId } })}
                  >
                    <SelectTrigger size="md" aria-label="Target bot">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {botOptions.map((b) => (
                        <SelectItem key={b.id} value={b.id}>
                          <Bot className="h-3.5 w-3.5 text-violet-300" />
                          {b.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Execution Mode
                  </label>
                  <Select
                    value={state.executionMode}
                    onValueChange={(v) =>
                      dispatch({
                        type: 'patch_form',
                        patch: { executionMode: v as ScheduleExecutionMode },
                      })
                    }
                  >
                    <SelectTrigger size="md" aria-label="Execution mode">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="read_only">Read-only / Digest</SelectItem>
                      {state.scope === 'project' && (
                        <SelectItem value="action_worktree">Action / Isolated Worktree → Draft PR</SelectItem>
                      )}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1.5">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Cadence
                  </label>
                  <Select
                    value={state.scheduleKind}
                    onValueChange={(v) =>
                      dispatch({ type: 'patch_form', patch: { scheduleKind: v as ScheduleKind } })
                    }
                  >
                    <SelectTrigger size="md" aria-label="Schedule cadence">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="once">One-time date & time</SelectItem>
                      <SelectItem value="interval">Every N minutes</SelectItem>
                      <SelectItem value="daily">Daily</SelectItem>
                      <SelectItem value="weekly">Weekdays (Mon–Fri)</SelectItem>
                      <SelectItem value="monthly">Monthly</SelectItem>
                      <SelectItem value="yearly">Yearly</SelectItem>
                      <SelectItem value="cron">Custom Cron (5-field)</SelectItem>
                    </SelectContent>
                  </Select>

                  {state.scheduleKind === 'once' ? (
                    <Input
                      type="datetime-local"
                      value={state.runAtLocal}
                      onChange={(e) => dispatch({ type: 'patch_form', patch: { runAtLocal: e.target.value } })}
                      aria-label="Run date and time"
                      className="h-8 text-xs font-mono bg-background"
                    />
                  ) : state.scheduleKind === 'interval' ? (
                    <Input
                      type="number"
                      min={1}
                      value={state.intervalMinutes}
                      onChange={(e) =>
                        dispatch({ type: 'patch_form', patch: { intervalMinutes: e.target.value } })
                      }
                      aria-label="Interval minutes"
                      placeholder="Minutes (e.g. 60)"
                      className="h-8 text-xs font-mono bg-background"
                    />
                  ) : state.scheduleKind === 'cron' ? (
                    <Input
                      value={state.cronExpr}
                      onChange={(e) => dispatch({ type: 'patch_form', patch: { cronExpr: e.target.value } })}
                      aria-label="Cron expression"
                      placeholder="0 9 * * 1-5"
                      className="h-8 text-xs font-mono bg-background"
                    />
                  ) : (
                    <div className="flex items-center gap-1.5 rounded-lg border border-input bg-background px-2.5 h-8 font-mono text-xs">
                      <Clock className="h-3.5 w-3.5 text-muted-foreground shrink-0" />
                      <input
                        value={state.timeHour}
                        onChange={(e) => dispatch({ type: 'patch_form', patch: { timeHour: e.target.value } })}
                        className="w-6 bg-transparent text-center focus:outline-none"
                        aria-label="Hour"
                      />
                      <span className="text-muted-foreground">:</span>
                      <input
                        value={state.timeMin}
                        onChange={(e) => dispatch({ type: 'patch_form', patch: { timeMin: e.target.value } })}
                        className="w-7 bg-transparent text-center focus:outline-none"
                        aria-label="Minute"
                      />
                      <button
                        type="button"
                        onClick={() => dispatch({ type: 'toggle_time_period' })}
                        className="ml-auto text-[11px] font-sans text-muted-foreground hover:text-foreground cursor-pointer"
                      >
                        {state.timePeriod}
                      </button>
                    </div>
                  )}

                  <Input
                    value={state.timezone}
                    onChange={(e) => dispatch({ type: 'patch_form', patch: { timezone: e.target.value } })}
                    aria-label="Timezone"
                    placeholder="UTC or Europe/Sofia"
                    className="h-7 text-[11px] font-mono bg-background"
                  />
                </div>

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    If Machine Was Asleep
                  </label>
                  <Select
                    value={state.wakePolicy}
                    onValueChange={(v) =>
                      dispatch({ type: 'patch_form', patch: { wakePolicy: v as ScheduleWakePolicy } })
                    }
                  >
                    <SelectTrigger size="md" aria-label="Wake policy">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="skip">Skip missed runs</SelectItem>
                      <SelectItem value="run_on_wake">Run once on wake</SelectItem>
                    </SelectContent>
                  </Select>
                  {state.wakePolicy === 'run_on_wake' && (
                    <Select
                      value={state.graceHours}
                      onValueChange={(graceHours) => dispatch({ type: 'patch_form', patch: { graceHours } })}
                    >
                      <SelectTrigger size="sm" aria-label="Wake grace window">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="1">Grace window: 1 hour</SelectItem>
                        <SelectItem value="6">Grace window: 6 hours</SelectItem>
                        <SelectItem value="12">Grace window: 12 hours</SelectItem>
                        <SelectItem value="24">Grace window: 24 hours</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-between border-t border-border bg-panel/60 px-5 py-3">
              <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <Sparkles className="h-3.5 w-3.5 text-violet-400" />
                Persisted in Turso and scheduled locally by the Conduit daemon.
              </span>
              <div className="flex items-center gap-2">
                <Button variant="ghost" onClick={() => dispatch({ type: 'set_show_create', open: false })}>
                  Cancel
                </Button>
                <Button disabled={mutations.create.isPending} onClick={() => void handleCreateSubmit()}>
                  {mutations.create.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  <span>Create Schedule</span>
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}
      {/* Create Event Trigger Modal (CON-20) */}
      {state.showCreateRule && (
        <EventTriggerModal
          state={state}
          dispatch={dispatch}
          projects={projects}
          botOptions={botOptions}
          isPending={ruleMutations.createRule.isPending}
          onSubmit={() => void handleCreateRuleSubmit()}
        />
      )}

      {/* Dry-Run Evaluation Preview Modal */}
      {overlay.dryRun && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Automation dry-run preview"
          className="fixed inset-0 z-[80] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
          onClick={() => dispatchOverlay({ type: 'set_dry_run', payload: null })}
        >
          <div
            className="w-full max-w-lg rounded-xl border border-border bg-card p-5 shadow-2xl space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <FlaskConical className="h-4 w-4 text-sky-400" />
                <h3 className="text-sm font-semibold text-foreground">
                  Dry-Run Preview — {overlay.dryRun.rule.name}
                </h3>
              </div>
              <Button
                size="icon-sm"
                variant="ghost"
                onClick={() => dispatchOverlay({ type: 'set_dry_run', payload: null })}
              >
                <X className="h-3.5 w-3.5" />
              </Button>
            </div>
            <p className="text-[11.5px] text-muted-foreground">
              Simulated with zero side effects — no bot turn was started and no tokens were spent.
            </p>
            <div className="max-h-72 space-y-2 overflow-y-auto">
              {overlay.dryRun.results.length === 0 ? (
                <div className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs text-muted-foreground">
                  No rules matched this synthetic event.
                </div>
              ) : (
                overlay.dryRun.results.map((r) => (
                  <div key={r.rule_id} className="space-y-1.5 rounded-lg border border-border/70 bg-background/60 p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-medium text-foreground">{r.rule_name}</span>
                      <Badge variant={r.would_execute ? 'success' : 'warning'} className="text-[10px]">
                        {r.would_execute ? 'Would Execute' : r.guard_status}
                      </Badge>
                    </div>
                    <div className="text-[11px] text-muted-foreground">
                      Target: <span className="font-mono text-foreground">@{r.target_bot_id || 'assistant'}</span> ·{' '}
                      {r.guard_reason}
                    </div>
                    {r.rendered_prompt && (
                      <pre className="whitespace-pre-wrap rounded border border-border/60 bg-card/80 p-2 font-mono text-[10.5px] text-foreground/90">
                        {r.rendered_prompt}
                      </pre>
                    )}
                  </div>
                ))
              )}
            </div>
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button
                size="sm"
                variant="outline"
                disabled={ruleMutations.dispatchEvent.isPending}
                onClick={async () => {
                  if (!overlay.dryRun) return;
                  await ruleMutations.dispatchEvent.mutateAsync(overlay.dryRun.event);
                  dispatchOverlay({ type: 'set_dry_run', payload: null });
                  pushToast({ title: 'Triggered live automation event', variant: 'info' });
                }}
              >
                <Play className="h-3 w-3" />
                <span>Run Live</span>
              </Button>
              <Button size="sm" onClick={() => dispatchOverlay({ type: 'set_dry_run', payload: null })}>
                Close
              </Button>
            </div>
          </div>
        </div>
      )}

      {/* Edit Schedule Modal */}
      {overlay.editSchedule && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Edit schedule"
          className="fixed inset-0 z-[80] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
          onClick={() => dispatchOverlay({ type: 'set_edit_schedule', payload: null })}
        >
          <div
            className="w-full max-w-md rounded-xl border border-border bg-card p-5 shadow-2xl space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <h3 className="text-sm font-semibold text-foreground">Edit Scheduled Task</h3>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Name</span>
              <Input
                value={overlay.editSchedule.name}
                onChange={(e) => dispatchOverlay({ type: 'patch_edit_schedule', patch: { name: e.target.value } })}
                className="h-8 text-xs"
              />
            </label>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Target Bot ID</span>
              <Input
                value={overlay.editSchedule.targetBotId}
                onChange={(e) =>
                  dispatchOverlay({ type: 'patch_edit_schedule', patch: { targetBotId: e.target.value } })
                }
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Prompt</span>
              <Textarea
                rows={4}
                value={overlay.editSchedule.prompt}
                onChange={(e) => dispatchOverlay({ type: 'patch_edit_schedule', patch: { prompt: e.target.value } })}
                className="text-xs"
              />
            </label>
            <div className="flex justify-end gap-2 pt-1">
              <Button
                size="sm"
                variant="ghost"
                onClick={() => dispatchOverlay({ type: 'set_edit_schedule', payload: null })}
              >
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={mutations.update.isPending || !overlay.editSchedule.name.trim()}
                onClick={async () => {
                  if (!overlay.editSchedule) return;
                  await mutations.update.mutateAsync({
                    id: overlay.editSchedule.id,
                    name: overlay.editSchedule.name.trim(),
                    prompt: overlay.editSchedule.prompt.trim(),
                    target_bot_id: overlay.editSchedule.targetBotId.trim(),
                    expected_version: overlay.editSchedule.version,
                  });
                  dispatchOverlay({ type: 'set_edit_schedule', payload: null });
                  pushToast({ title: 'Schedule updated', variant: 'success' });
                }}
              >
                Save Changes
              </Button>
            </div>
          </div>
        </div>
      )}

      {/* Edit Event Rule Modal */}
      {overlay.editRule && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Edit event trigger"
          className="fixed inset-0 z-[80] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
          onClick={() => dispatchOverlay({ type: 'set_edit_rule', payload: null })}
        >
          <div
            className="w-full max-w-md rounded-xl border border-border bg-card p-5 shadow-2xl space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <h3 className="text-sm font-semibold text-foreground">Edit Event Trigger</h3>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Rule Name</span>
              <Input
                value={overlay.editRule.name}
                onChange={(e) => dispatchOverlay({ type: 'patch_edit_rule', patch: { name: e.target.value } })}
                className="h-8 text-xs"
              />
            </label>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Target Bot ID</span>
              <Input
                value={overlay.editRule.targetBotId}
                onChange={(e) => dispatchOverlay({ type: 'patch_edit_rule', patch: { targetBotId: e.target.value } })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="block space-y-1 text-[11px]">
              <span className="text-muted-foreground">Prompt Template</span>
              <Textarea
                rows={4}
                value={overlay.editRule.promptTemplate}
                onChange={(e) =>
                  dispatchOverlay({ type: 'patch_edit_rule', patch: { promptTemplate: e.target.value } })
                }
                className="text-xs"
              />
            </label>
            <div className="grid grid-cols-3 gap-2">
              <label className="block space-y-1 text-[11px]">
                <span className="text-muted-foreground">Cooldown (s)</span>
                <Input
                  type="number"
                  min={0}
                  value={overlay.editRule.cooldownSeconds}
                  onChange={(e) =>
                    dispatchOverlay({
                      type: 'patch_edit_rule',
                      patch: { cooldownSeconds: Math.max(0, Number(e.target.value) || 0) },
                    })
                  }
                  className="h-8 font-mono text-xs"
                />
              </label>
              <label className="block space-y-1 text-[11px]">
                <span className="text-muted-foreground">Cap / hr</span>
                <Input
                  type="number"
                  min={1}
                  max={120}
                  value={overlay.editRule.maxTriggersPerHour}
                  onChange={(e) =>
                    dispatchOverlay({
                      type: 'patch_edit_rule',
                      patch: { maxTriggersPerHour: Math.max(1, Number(e.target.value) || 1) },
                    })
                  }
                  className="h-8 font-mono text-xs"
                />
              </label>
              <label className="block space-y-1 text-[11px]">
                <span className="text-muted-foreground">Max chain</span>
                <Input
                  type="number"
                  min={1}
                  max={8}
                  value={overlay.editRule.maxChainDepth}
                  onChange={(e) =>
                    dispatchOverlay({
                      type: 'patch_edit_rule',
                      patch: { maxChainDepth: Math.max(1, Number(e.target.value) || 1) },
                    })
                  }
                  className="h-8 font-mono text-xs"
                />
              </label>
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <Button
                size="sm"
                variant="ghost"
                onClick={() => dispatchOverlay({ type: 'set_edit_rule', payload: null })}
              >
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={ruleMutations.updateRule.isPending || !overlay.editRule.name.trim()}
                onClick={async () => {
                  if (!overlay.editRule) return;
                  await ruleMutations.updateRule.mutateAsync({
                    id: overlay.editRule.id,
                    name: overlay.editRule.name.trim(),
                    target_bot_id: overlay.editRule.targetBotId.trim(),
                    prompt_template: overlay.editRule.promptTemplate.trim(),
                    cooldown_seconds: overlay.editRule.cooldownSeconds,
                    max_triggers_per_hour: overlay.editRule.maxTriggersPerHour,
                    max_chain_depth: overlay.editRule.maxChainDepth,
                  });
                  dispatchOverlay({ type: 'set_edit_rule', payload: null });
                  pushToast({ title: 'Event trigger updated', variant: 'success' });
                }}
              >
                Save Changes
              </Button>
            </div>
          </div>
        </div>
      )}

      {/* Confirm Delete Modal */}
      {overlay.pendingDelete && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Confirm delete"
          className="fixed inset-0 z-[85] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
          onClick={() => dispatchOverlay({ type: 'set_delete', payload: null })}
        >
          <div
            className="w-full max-w-sm rounded-xl border border-border bg-card p-5 shadow-2xl space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <h3 className="text-sm font-semibold text-foreground">
              Delete {overlay.pendingDelete.kind === 'schedule' ? 'scheduled task' : 'event trigger'}?
            </h3>
            <p className="text-xs text-muted-foreground">
              Are you sure you want to delete <span className="font-medium text-foreground">{overlay.pendingDelete.name}</span>?
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <Button
                size="sm"
                variant="ghost"
                onClick={() => dispatchOverlay({ type: 'set_delete', payload: null })}
              >
                Cancel
              </Button>
              <Button
                size="sm"
                variant="destructive"
                onClick={async () => {
                  if (!overlay.pendingDelete) return;
                  if (overlay.pendingDelete.kind === 'schedule') {
                    await mutations.remove.mutateAsync(overlay.pendingDelete.id);
                  } else {
                    await ruleMutations.deleteRule.mutateAsync(overlay.pendingDelete.id);
                  }
                  dispatchOverlay({ type: 'set_delete', payload: null });
                  pushToast({ title: 'Deleted successfully', variant: 'success' });
                }}
              >
                Delete
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
