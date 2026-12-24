import { useMemo } from 'react';
import {
  Bot,
  CalendarClock,
  CheckCircle2,
  Clock,
  ExternalLink,
  FolderGit2,
  GitBranch,
  Globe,
  Loader2,
  PauseCircle,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { DataTable, createDataTableColumnHelper } from '@/shared/ui/data-table';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { cn, formatTokens } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  AutomationDTO,
  AutomationRunDTO,
  CatalogEntryDTO,
  EffectiveBotProfile,
} from '@/shared/api/types';
import { useScheduleRuns, useSchedules } from '../api/queries';
import { useScheduleMutations } from '../api/commands';
import type {
  ScheduleExecutionMode,
  ScheduleKind,
  ScheduleRunDTO,
  ScheduleScope,
  ScheduleWakePolicy,
  ScheduledTaskDTO,
} from '../api/types';
import {
  buildCreateSchedulePayload,
  useAutomationsState,
} from '../hooks/useAutomationsState';

export interface AutomationsViewProps {
  transport?: DaemonTransport | null;
  projects?: CatalogEntryDTO[];
  bots?: EffectiveBotProfile[];
  automations?: AutomationDTO[];
  runs?: AutomationRunDTO[];
  initialShowCreateModal?: boolean;
  onToggleAutomation?: (id: string, enabled: boolean) => void;
  onCreateAutomation?: (item: Omit<AutomationDTO, 'id'>) => void;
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

const runColHelper = createDataTableColumnHelper<UnifiedRunRow>();
const runColumns = runColHelper.columns([
  runColHelper.accessor('status', {
    header: 'Status',
    cell: (info) => {
      const s = info.getValue();
      const variant =
        s === 'completed' || s === 'passed'
          ? 'success'
          : s === 'failed'
            ? 'destructive'
            : s === 'skipped'
              ? 'secondary'
              : 'info';
      return <Badge variant={variant}>{s}</Badge>;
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

export function AutomationsView({
  transport = null,
  projects = [],
  bots = [],
  automations = [],
  runs = [],
  initialShowCreateModal = false,
  onToggleAutomation,
  onCreateAutomation,
  onRunNow,
}: AutomationsViewProps) {
  const isLive = Boolean(transport);
  const schedulesQuery = useSchedules(transport);
  const runsQuery = useScheduleRuns(transport);
  const mutations = useScheduleMutations(transport);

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

  const unifiedRuns = useMemo<UnifiedRunRow[]>(() => {
    if (isLive) {
      return (runsQuery.data ?? []).map((r: ScheduleRunDTO) => ({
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
      }));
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
  }, [isLive, runsQuery.data, runs]);

  const globalPaused = isLive ? Boolean(schedulesQuery.data?.global_paused) : false;
  const defaultProjectId = projects[0]?.project.id ?? '';
  const { state, dispatch, filteredAutomations } = useAutomationsState(
    unifiedSchedules,
    initialShowCreateModal,
    defaultProjectId,
  );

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

  const handleDelete = (id: string) => {
    if (isLive) {
      mutations.remove.mutate(id);
    }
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
              : `${unifiedSchedules.filter((a) => a.enabled).length} active`}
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
              }
            }}
          >
            <RefreshCw
              className={cn(
                'h-3.5 w-3.5',
                (schedulesQuery.isFetching || runsQuery.isFetching) && 'animate-spin',
              )}
            />
          </Button>
          <Button size="sm" onClick={() => dispatch({ type: 'set_show_create', open: true })}>
            <Plus className="h-3.5 w-3.5" />
            <span>New Schedule</span>
          </Button>
        </div>
      </header>

      {/* Sub-tabs + Search */}
      <div className="flex items-center justify-between gap-3 border-b border-border/80 bg-panel/35 px-4">
        <div className="flex items-center gap-4">
          {(
            [
              { id: 'automations', label: `Schedules (${unifiedSchedules.length})` },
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
                      aria-label={`Delete ${row.name}`}
                      onClick={() => handleDelete(row.id)}
                      className="text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </div>
              </div>
            ))
          )
        ) : (
          <div className="rounded-xl border border-border bg-card overflow-hidden">
            <DataTable
              data={unifiedRuns}
              columns={runColumns}
              globalFilter={state.search}
              emptyMessage="No scheduled task runs recorded yet."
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
    </div>
  );
}
