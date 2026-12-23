import {
  Bot,
  CalendarClock,
  CheckCircle2,
  Clock,
  FolderGit2,
  Info,
  Play,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Terminal,
  X,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { DataTable, createDataTableColumnHelper } from '@/components/ui/data-table';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useAutomationsState } from '@/hooks/useAutomationsState';
import { cn } from '@/lib/utils';
import type { AutomationDTO, AutomationRunDTO } from '@/lib/types';

export interface AutomationsViewProps {
  automations: AutomationDTO[];
  runs: AutomationRunDTO[];
  initialShowCreateModal?: boolean;
  onToggleAutomation?: (id: string, enabled: boolean) => void;
  onCreateAutomation?: (item: Omit<AutomationDTO, 'id'>) => void;
  onRunNow?: (id: string) => void;
}

const runColHelper = createDataTableColumnHelper<AutomationRunDTO>();
const runColumns = runColHelper.columns([
  runColHelper.accessor('status', {
    header: 'Status',
    cell: (info) => {
      const s = info.getValue();
      return (
        <Badge variant={s === 'passed' ? 'success' : s === 'failed' ? 'destructive' : 'info'}>
          {s}
        </Badge>
      );
    },
  }),
  runColHelper.accessor('automationName', {
    header: 'Automation',
    cell: (info) => <span className="font-semibold text-foreground">{info.getValue()}</span>,
  }),
  runColHelper.accessor('agent', {
    header: 'Agent',
    cell: (info) => (
      <Badge variant="outline" className="font-mono text-[10px]">
        {info.getValue()}
      </Badge>
    ),
  }),
  runColHelper.accessor('summary', {
    header: 'Summary',
    cell: (info) => <span className="text-[11.5px] text-muted-foreground">{info.getValue()}</span>,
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
  automations,
  runs,
  initialShowCreateModal = false,
  onToggleAutomation,
  onCreateAutomation,
  onRunNow,
}: AutomationsViewProps) {
  const { state, dispatch, filteredAutomations, handleCreate } = useAutomationsState(
    automations,
    initialShowCreateModal,
    onCreateAutomation,
  );

  return (
    <div className="relative flex h-full flex-col bg-background text-foreground overflow-hidden">
      {/* Header */}
      <header className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-border bg-panel/70 px-4">
        <div className="flex items-center gap-2">
          <CalendarClock className="h-4 w-4 text-violet-400" />
          <h1 className="text-xs font-semibold">Automations</h1>
          <Badge variant="secondary" className="font-mono text-[10px]">
            {automations.filter((a) => a.enabled).length} active
          </Badge>
        </div>
        <div className="flex items-center gap-1.5">
          <Button size="icon-sm" variant="ghost" aria-label="Refresh automations">
            <RefreshCw className="h-3.5 w-3.5" />
          </Button>
          <Button size="sm" onClick={() => dispatch({ type: 'set_show_create', open: true })}>
            <Plus className="h-3.5 w-3.5" />
            <span>New Automation</span>
          </Button>
        </div>
      </header>

      {/* Sub-tabs + Search */}
      <div className="flex items-center justify-between gap-3 border-b border-border/80 bg-panel/35 px-4">
        <div className="flex items-center gap-4">
          {(['automations', 'runs'] as const).map((tab) => (
            <button
              key={tab}
              type="button"
              onClick={() => dispatch({ type: 'set_sub_tab', tab })}
              className={cn(
                'relative py-2.5 text-[11.5px] font-medium capitalize transition-colors cursor-pointer',
                state.subTab === tab
                  ? 'text-foreground after:absolute after:bottom-0 after:left-0 after:right-0 after:h-[2px] after:bg-primary'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {tab}
            </button>
          ))}
        </div>

        <div className="relative w-52 py-1.5">
          <Search className="pointer-events-none absolute left-2 top-3 h-3.5 w-3.5 text-muted-foreground" />
          <Input
            value={state.search}
            onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
            placeholder="Search automations..."
            className="h-7 pl-7 text-[11.5px]"
          />
        </div>
      </div>

      {/* Main Content */}
      <div className="flex-1 overflow-y-auto p-4 max-w-5xl w-full mx-auto space-y-2.5">
        {state.subTab === 'automations' ? (
          filteredAutomations.map((auto) => (
            <div
              key={auto.id}
              className={cn(
                'rounded-xl border border-border bg-card p-3.5 flex items-start justify-between gap-4 transition-colors hover:border-border/90',
                !auto.enabled && 'opacity-65',
              )}
            >
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs font-semibold text-foreground">{auto.name}</span>
                  <Badge variant="default" className="font-mono text-[10px]">
                    {auto.agent}
                  </Badge>
                  <Badge variant="outline" className="text-[10px]">
                    <Clock className="h-2.5 w-2.5" /> {auto.scheduleLabel} · {auto.timeLabel}
                  </Badge>
                  <Badge variant="secondary" className="text-[10px]">
                    {auto.workspaceMode === 'worktree' ? 'Worktree' : 'New run'} · {auto.sessionMode}
                  </Badge>
                  {auto.openIn === 'terminal' && (
                    <Badge variant="secondary" className="text-[10px]">
                      <Terminal className="h-2.5 w-2.5" /> Terminal
                    </Badge>
                  )}
                </div>
                <p className="text-[11.5px] text-muted-foreground line-clamp-2">{auto.prompt}</p>
                <div className="flex items-center gap-3 text-[10.5px] text-muted-foreground/85 font-mono">
                  <span>Host: {auto.host}</span>
                  <span>Target: {auto.target}</span>
                  {auto.lastRunAt && (
                    <span className="inline-flex items-center gap-1">
                      {auto.lastRunStatus === 'passed' ? (
                        <CheckCircle2 className="h-3 w-3 text-emerald-400" />
                      ) : (
                        <XCircle className="h-3 w-3 text-rose-400" />
                      )}
                      Last run {auto.lastRunAt}
                    </span>
                  )}
                </div>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                <Button size="sm" variant="outline" onClick={() => onRunNow?.(auto.id)}>
                  <Play className="h-3 w-3" />
                  <span>Run</span>
                </Button>
                <Switch
                  checked={auto.enabled}
                  onCheckedChange={(v) => onToggleAutomation?.(auto.id, v)}
                  aria-label={`Toggle ${auto.name}`}
                />
              </div>
            </div>
          ))
        ) : (
          <div className="rounded-xl border border-border bg-card overflow-hidden">
            <DataTable
              data={runs}
              columns={runColumns}
              globalFilter={state.search}
              emptyMessage="No automation runs recorded yet."
            />
          </div>
        )}
      </div>

      {/* Create Automation Modal */}
      {state.showCreate && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Create automation"
          className="absolute inset-0 z-30 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
        >
          <div className="flex max-h-[90%] w-full max-w-[940px] flex-col overflow-hidden rounded-2xl border border-border bg-card shadow-2xl">
            <div className="flex items-center justify-between border-b border-border px-5 py-3">
              <span className="text-xs font-semibold text-foreground">Create automation</span>
              <div className="flex items-center gap-2">
                <Button size="sm" variant="ghost" onClick={() => dispatch({ type: 'apply_next_template' })}>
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

            <div className="grid flex-1 min-h-0 grid-cols-1 md:grid-cols-[1fr_290px] divide-y md:divide-y-0 md:divide-x divide-border overflow-hidden">
              {/* Left: Title + Prompt */}
              <div className="flex flex-col p-5 space-y-3 min-h-0">
                <input
                  value={state.title}
                  onChange={(e) => dispatch({ type: 'patch_form', patch: { title: e.target.value } })}
                  aria-label="Automation title"
                  placeholder="Automation name..."
                  className="bg-transparent text-xl font-semibold tracking-tight text-foreground placeholder:text-muted-foreground/50 focus:outline-none"
                />
                <div className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Prompt
                </div>
                <textarea
                  value={state.prompt}
                  onChange={(e) => dispatch({ type: 'patch_form', patch: { prompt: e.target.value } })}
                  aria-label="Automation prompt"
                  placeholder="Describe what the agent should run..."
                  className="flex-1 min-h-[260px] w-full resize-none rounded-xl border border-border bg-background/70 p-3.5 text-xs leading-relaxed text-foreground placeholder:text-muted-foreground/60 focus:outline-none focus:ring-1 focus:ring-ring"
                />
                <div className="text-[11px] text-muted-foreground">
                  Supports skills, file paths, and built-in commands like{' '}
                  <code className="rounded bg-secondary px-1 py-0.5 font-mono text-[10.5px] text-violet-300">
                    /handover
                  </code>
                  .
                </div>
              </div>

              {/* Right: Execution & Schedule Controls */}
              <div className="overflow-y-auto p-4 space-y-3.5 bg-panel/45 text-xs">
                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Agent
                  </label>
                  <Select
                    value={state.agent}
                    onValueChange={(v) =>
                      dispatch({ type: 'patch_form', patch: { agent: v as AutomationDTO['agent'] } })
                    }
                  >
                    <SelectTrigger size="md" aria-label="Agent">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="claude">
                        <span className="h-2 w-2 rounded-full bg-amber-400" />
                        Claude
                      </SelectItem>
                      <SelectItem value="codex">
                        <span className="h-2 w-2 rounded-full bg-emerald-400" />
                        Codex
                      </SelectItem>
                      <SelectItem value="opencode">
                        <span className="h-2 w-2 rounded-full bg-sky-400" />
                        OpenCode
                      </SelectItem>
                      <SelectItem value="antigravity">
                        <span className="h-2 w-2 rounded-full bg-violet-400" />
                        Antigravity
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Open in
                  </label>
                  <div className="grid grid-cols-2 rounded-lg border border-border bg-background/70 p-0.5">
                    {(['terminal', 'chat'] as const).map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => dispatch({ type: 'patch_form', patch: { openIn: m } })}
                        className={cn(
                          'rounded-md py-1 text-[11px] font-medium capitalize cursor-pointer transition-colors',
                          state.openIn === m
                            ? 'bg-accent text-foreground'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Host
                  </label>
                  <Select
                    value={state.host}
                    onValueChange={(host) => dispatch({ type: 'patch_form', patch: { host } })}
                  >
                    <SelectTrigger size="md" aria-label="Host">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="Local Mac">Local Mac (this machine)</SelectItem>
                      <SelectItem value="Tailscale Linux Runner">Tailscale Linux Runner</SelectItem>
                    </SelectContent>
                  </Select>
                  <p className="text-[10.5px] text-muted-foreground/80">
                    Choose the host that stores and schedules this automation.
                  </p>
                </div>

                <div className="space-y-1">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Bot or project
                  </label>
                  <Select
                    value={state.target}
                    onValueChange={(target) => dispatch({ type: 'patch_form', patch: { target } })}
                  >
                    <SelectTrigger size="md" aria-label="Bot or project">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="conduit-go">
                        <FolderGit2 className="h-3.5 w-3.5 text-violet-400" />
                        conduit-go (project)
                      </SelectItem>
                      <SelectItem value="conduit-docs">
                        <FolderGit2 className="h-3.5 w-3.5 text-sky-400" />
                        conduit-docs (project)
                      </SelectItem>
                      <SelectItem value="@assistant">
                        <Bot className="h-3.5 w-3.5 text-violet-300" />
                        @assistant (bot)
                      </SelectItem>
                      <SelectItem value="@kyle">
                        <Bot className="h-3.5 w-3.5 text-emerald-400" />
                        @kyle (bot)
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <label className="flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Workspace <Info className="h-3 w-3 opacity-70" />
                  </label>
                  <div className="grid grid-cols-2 rounded-lg border border-border bg-background/70 p-0.5">
                    {(
                      [
                        { id: 'worktree', label: 'Worktree' },
                        { id: 'new_run', label: 'New run' },
                      ] as const
                    ).map((m) => (
                      <button
                        key={m.id}
                        type="button"
                        onClick={() => dispatch({ type: 'patch_form', patch: { workspaceMode: m.id } })}
                        className={cn(
                          'rounded-md py-1 text-[11px] font-medium cursor-pointer transition-colors',
                          state.workspaceMode === m.id
                            ? 'bg-accent text-foreground'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {m.label}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="space-y-1">
                  <label className="flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Session <Info className="h-3 w-3 opacity-70" />
                  </label>
                  <div className="grid grid-cols-2 rounded-lg border border-border bg-background/70 p-0.5">
                    {(['fresh', 'reuse'] as const).map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => dispatch({ type: 'patch_form', patch: { sessionMode: m } })}
                        className={cn(
                          'rounded-md py-1 text-[11px] font-medium capitalize cursor-pointer transition-colors',
                          state.sessionMode === m
                            ? 'bg-accent text-foreground'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="space-y-1.5">
                  <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Schedule
                  </label>
                  <Select
                    value={state.scheduleLabel}
                    onValueChange={(scheduleLabel) => dispatch({ type: 'patch_form', patch: { scheduleLabel } })}
                  >
                    <SelectTrigger size="md" aria-label="Schedule">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="Weekdays">Weekdays</SelectItem>
                      <SelectItem value="Every day">Every day</SelectItem>
                      <SelectItem value="Every 4 hours">Every 4 hours</SelectItem>
                      <SelectItem value="Weekly (Monday)">Weekly (Monday)</SelectItem>
                    </SelectContent>
                  </Select>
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
                </div>

                <div className="space-y-1">
                  <label className="flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Grace <Info className="h-3 w-3 opacity-70" />
                  </label>
                  <Select
                    value={state.graceLabel}
                    onValueChange={(graceLabel) => dispatch({ type: 'patch_form', patch: { graceLabel } })}
                  >
                    <SelectTrigger size="md" aria-label="Grace">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="1 hour">1 hour</SelectItem>
                      <SelectItem value="6 hours">6 hours</SelectItem>
                      <SelectItem value="12 hours">12 hours</SelectItem>
                      <SelectItem value="24 hours">24 hours</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
            </div>

            <div className="flex items-center justify-between border-t border-border bg-panel/60 px-5 py-3">
              <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <Sparkles className="h-3.5 w-3.5 text-violet-400" />
                Once saved, runs automatically until paused.
              </span>
              <div className="flex items-center gap-2">
                <Button variant="ghost" onClick={() => dispatch({ type: 'set_show_create', open: false })}>
                  Cancel
                </Button>
                <Button onClick={handleCreate}>Create</Button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
