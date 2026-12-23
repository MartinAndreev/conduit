import { useMemo } from 'react';
import {
  ArrowRight,
  Columns3,
  ExternalLink,
  Filter,
  GitBranch,
  LayoutList,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
} from 'lucide-react';
import { Avatar } from '@/components/ui/primitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { DataTable, createDataTableColumnHelper, type DataTableColumnDef } from '@/components/ui/data-table';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useTasksHub } from '@/hooks/useTasksHub';
import { cn } from '@/lib/utils';
import type { ExternalTaskItem, TaskProvider, TaskStatusKind } from '@/lib/types';

export interface TasksIntegrationsViewProps {
  tasks: ExternalTaskItem[];
  initialProvider?: TaskProvider;
  initialViewMode?: 'list' | 'board';
  onOpenTaskWorkspace?: (task: ExternalTaskItem) => void;
  onCreateTask?: (provider: TaskProvider) => void;
  onRefresh?: () => void;
}

const PROVIDERS: Array<{ id: TaskProvider; label: string; sectionTitle: string }> = [
  { id: 'github', label: 'GitHub', sectionTitle: 'GITHUB ISSUES & PRS' },
  { id: 'linear', label: 'Linear', sectionTitle: 'LINEAR ISSUES' },
  { id: 'jira', label: 'Jira', sectionTitle: 'JIRA ISSUES' },
  { id: 'local', label: 'Local Kanban', sectionTitle: 'ALL WORKSPACE TASKS' },
];

const STATUS_STYLE: Record<TaskStatusKind, { pill: string; dot: string; colTitle: string }> = {
  backlog: {
    pill: 'bg-slate-500/12 text-slate-300 border-slate-500/30',
    dot: 'bg-slate-400',
    colTitle: 'Backlog',
  },
  in_progress: {
    pill: 'bg-amber-500/15 text-amber-200 border-amber-500/35',
    dot: 'bg-amber-400',
    colTitle: 'In Progress',
  },
  in_review: {
    pill: 'bg-sky-500/15 text-sky-200 border-sky-500/35',
    dot: 'bg-sky-400',
    colTitle: 'In Review',
  },
  done: {
    pill: 'bg-violet-500/15 text-violet-200 border-violet-500/35',
    dot: 'bg-violet-400',
    colTitle: 'Done',
  },
};

const taskColumnHelper = createDataTableColumnHelper<ExternalTaskItem>();

function ProviderGlyph({ provider, className }: { provider: TaskProvider; className?: string }) {
  if (provider === 'github') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M12 2C6.48 2 2 6.58 2 12.26c0 4.53 2.87 8.38 6.84 9.74.5.1.68-.22.68-.48 0-.24-.01-.87-.01-1.7-2.78.62-3.37-1.37-3.37-1.37-.45-1.18-1.11-1.5-1.11-1.5-.91-.64.07-.63.07-.63 1 .07 1.53 1.05 1.53 1.05.89 1.57 2.34 1.12 2.91.85.09-.66.35-1.12.63-1.37-2.22-.26-4.55-1.14-4.55-5.08 0-1.12.39-2.04 1.03-2.76-.1-.26-.45-1.3.1-2.71 0 0 .84-.28 2.75 1.05A9.38 9.38 0 0 1 12 6.84c.85 0 1.71.12 2.51.35 1.91-1.33 2.75-1.05 2.75-1.05.55 1.41.2 2.45.1 2.71.64.72 1.03 1.64 1.03 2.76 0 3.95-2.34 4.82-4.57 5.07.36.32.68.94.68 1.9 0 1.37-.01 2.48-.01 2.82 0 .27.18.59.69.48A10.02 10.02 0 0 0 22 12.26C22 6.58 17.52 2 12 2Z" />
      </svg>
    );
  }
  if (provider === 'linear') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M3.15 13.73a9.5 9.5 0 0 0 7.12 7.12l-7.12-7.12Zm-.62-2.76 10.5 10.5a9.6 9.6 0 0 0 1.88-.45L2.98 9.09a9.6 9.6 0 0 0-.45 1.88Zm1.2-3.44 12.74 12.74a9.6 9.6 0 0 0 1.37-.96L4.69 6.16a9.6 9.6 0 0 0-.96 1.37Zm2.22-2.55 13.07 13.07A9.5 9.5 0 1 0 5.95 4.98Z" />
      </svg>
    );
  }
  if (provider === 'jira') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M11.53 2c0 2.4 1.97 4.35 4.35 4.35h1.78v1.7c0 2.4 1.94 4.34 4.34 4.35V2.84a.84.84 0 0 0-.84-.84h-9.63ZM6.77 6.8a4.36 4.36 0 0 0 4.34 4.34h1.8v1.72a4.36 4.36 0 0 0 4.34 4.34V7.63a.84.84 0 0 0-.83-.83H6.77ZM2 11.6c0 2.4 1.95 4.34 4.35 4.35h1.78v1.71c0 2.4 1.94 4.34 4.35 4.34v-9.57a.84.84 0 0 0-.84-.83H2Z" />
      </svg>
    );
  }
  return <Columns3 className={className} />;
}

function PriorityBars({ priority }: { priority: 1 | 2 | 3 | 4 }) {
  const filled = 5 - priority;
  return (
    <span className="inline-flex items-end gap-[2px] h-3 shrink-0" title={`Priority P${priority}`}>
      {[1, 2, 3].map((idx) => (
        <span
          key={idx}
          style={{ height: `${idx * 3 + 2}px` }}
          className={cn(
            'w-[2.5px] rounded-[1px]',
            idx <= filled ? (priority === 1 ? 'bg-amber-400' : 'bg-muted-foreground') : 'bg-border',
          )}
        />
      ))}
    </span>
  );
}

export function TasksIntegrationsView({
  tasks,
  initialProvider = 'linear',
  initialViewMode = 'list',
  onOpenTaskWorkspace,
  onCreateTask,
  onRefresh,
}: TasksIntegrationsViewProps) {
  const { state, dispatch, teams, filteredTasks } = useTasksHub(tasks, initialProvider, initialViewMode);
  const { provider, subTab, viewMode, teamFilter, statusFilter, search } = state;

  const activeProviderMeta = PROVIDERS.find((p) => p.id === provider) ?? PROVIDERS[1];

  const columns = useMemo<ReadonlyArray<DataTableColumnDef<ExternalTaskItem>>>(
    () =>
      taskColumnHelper.columns([
        taskColumnHelper.accessor('key', {
          header: 'Key',
          cell: (info) => (
            <span className="font-mono text-[11.5px] text-muted-foreground whitespace-nowrap">{info.getValue()}</span>
          ),
        }),
        taskColumnHelper.accessor('title', {
          header: 'Issue',
          cell: (info) => {
            const item = info.row.original;
            return (
              <div className="flex items-center gap-2.5 min-w-0">
                <PriorityBars priority={item.priority} />
                <span className="truncate font-medium text-foreground/95">{item.title}</span>
                {item.linkedBranch && (
                  <Badge variant="outline" className="hidden xl:inline-flex shrink-0 font-mono text-[9.5px]">
                    <GitBranch className="h-2.5 w-2.5 text-sky-400" />
                    {item.linkedBranch.replace(/^feature\//, '')}
                  </Badge>
                )}
              </div>
            );
          },
        }),
        taskColumnHelper.accessor('labels', {
          header: 'Labels',
          enableSorting: false,
          cell: (info) => (
            <div className="flex flex-wrap gap-1">
              {(info.getValue() as string[]).map((lbl: string) => (
                <Badge key={lbl} variant="secondary" className="text-[10px]">
                  {lbl}
                </Badge>
              ))}
            </div>
          ),
        }),
        taskColumnHelper.accessor('statusLabel', {
          header: 'Status',
          cell: (info) => {
            const item = info.row.original;
            const st = STATUS_STYLE[item.status];
            return (
              <span
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10.5px] font-medium whitespace-nowrap',
                  st.pill,
                )}
              >
                <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                {item.statusLabel}
              </span>
            );
          },
        }),
        taskColumnHelper.accessor((row) => row.assignee.name, {
          id: 'assignee',
          header: 'Assignee',
          cell: (info) => {
            const a = info.row.original.assignee;
            return (
              <div className="inline-flex justify-center">
                <Avatar label={a.initials} accent={a.accent} size="xs" />
              </div>
            );
          },
        }),
        taskColumnHelper.accessor('updatedLabel', {
          header: 'Updated',
          cell: (info) => (
            <span className="text-[11px] text-muted-foreground whitespace-nowrap">{info.getValue()}</span>
          ),
        }),
        taskColumnHelper.display({
          id: 'workspace',
          header: 'Workspace',
          cell: (info) => {
            const item = info.row.original;
            return (
              <div className="inline-flex items-center gap-1 whitespace-nowrap">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      size="icon-sm"
                      variant={item.linkedThreadId ? 'secondary' : 'ghost'}
                      onClick={(e) => {
                        e.stopPropagation();
                        onOpenTaskWorkspace?.(item);
                      }}
                      aria-label={
                        item.linkedThreadId ? `Open thread for ${item.key}` : `Start thread for ${item.key}`
                      }
                    >
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent side="left">
                    {item.linkedThreadId ? 'Open linked Task Thread' : 'Create Task Thread + Worktree'}
                  </TooltipContent>
                </Tooltip>
                <a
                  href={item.url}
                  target="_blank"
                  rel="noreferrer"
                  onClick={(e) => e.stopPropagation()}
                  className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
                  aria-label={`Open ${item.key} externally`}
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
              </div>
            );
          },
        }),
      ]),
    [onOpenTaskWorkspace],
  );

  return (
    <div className="flex h-full flex-col bg-background text-foreground select-none overflow-hidden">
      {/* Top Bar */}
      <header className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-border bg-panel/70 px-4">
        <div className="flex items-center gap-2.5 min-w-0">
          <h1 className="text-xs font-semibold tracking-tight text-foreground">Tasks</h1>

          <div
            role="tablist"
            aria-label="Issue provider"
            className="inline-flex items-center gap-0.5 rounded-md border border-border bg-background/80 p-0.5"
          >
            {PROVIDERS.map((p) => {
              const active = provider === p.id;
              return (
                <Tooltip key={p.id}>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={active}
                      aria-label={p.label}
                      onClick={() => dispatch({ type: 'set_provider', provider: p.id })}
                      className={cn(
                        'inline-flex h-6 items-center gap-1.5 rounded px-2 text-[11px] font-medium transition-colors cursor-pointer',
                        active
                          ? 'bg-accent text-foreground shadow-xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <ProviderGlyph
                        provider={p.id}
                        className={cn(
                          'h-3.5 w-3.5',
                          active && p.id === 'linear' && 'text-violet-300',
                          active && p.id === 'jira' && 'text-sky-400',
                          active && p.id === 'github' && 'text-foreground',
                          active && p.id === 'local' && 'text-emerald-400',
                        )}
                      />
                      <span className="hidden md:inline">{p.label}</span>
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{p.label}</TooltipContent>
                </Tooltip>
              );
            })}
          </div>

          <Select
            value={teamFilter}
            onValueChange={(team) => dispatch({ type: 'set_team_filter', team })}
          >
            <SelectTrigger size="sm" aria-label="Team filter" className="w-[144px]">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All teams</SelectItem>
              {teams.map((tm) => (
                <SelectItem key={tm} value={tm}>
                  {tm}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          <Button size="icon-sm" variant="ghost" onClick={onRefresh} title="Sync issues" aria-label="Sync issues">
            <RefreshCw className="h-3.5 w-3.5" />
          </Button>
          <Button size="sm" onClick={() => onCreateTask?.(provider)}>
            <Plus className="h-3.5 w-3.5" />
            <span>New</span>
          </Button>
        </div>
      </header>

      {/* Secondary Nav + Filters + Search */}
      <div className="flex items-center justify-between gap-3 border-b border-border/80 bg-panel/35 px-4">
        <div className="flex items-center gap-4 text-xs">
          {(
            [
              { id: 'issues', label: 'Issues' },
              { id: 'projects', label: 'Projects' },
              { id: 'views', label: 'Views' },
              { id: 'has_workspace', label: 'Has Workspace' },
            ] as const
          ).map((tab) => {
            const active = subTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => dispatch({ type: 'set_sub_tab', subTab: tab.id })}
                className={cn(
                  'relative py-2.5 text-[11.5px] font-medium transition-colors cursor-pointer',
                  active
                    ? 'text-foreground after:absolute after:bottom-0 after:left-0 after:right-0 after:h-[2px] after:bg-primary'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {tab.label}
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-2 py-1.5">
          <Select
            value={statusFilter}
            onValueChange={(v) => dispatch({ type: 'set_status_filter', status: v as TaskStatusKind | 'all' })}
          >
            <SelectTrigger size="sm" aria-label="Status filter" className="w-[138px]">
              <span className="inline-flex items-center gap-1.5">
                <Filter className="h-3 w-3 text-muted-foreground shrink-0" />
                <SelectValue />
              </span>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All statuses</SelectItem>
              <SelectItem value="backlog">Backlog</SelectItem>
              <SelectItem value="in_progress">In Progress</SelectItem>
              <SelectItem value="in_review">In Review</SelectItem>
              <SelectItem value="done">Done</SelectItem>
            </SelectContent>
          </Select>

          <div className="relative w-44 sm:w-52">
            <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
              placeholder="Search..."
              className="h-7 pl-7 pr-9 text-[11.5px] bg-background/80"
            />
            <span className="pointer-events-none absolute right-2 top-1.5 font-mono text-[9.5px] text-muted-foreground/60">
              ⌘F
            </span>
          </div>
        </div>
      </div>

      {/* Section Subheader + List/Board Toggle */}
      <div className="flex items-center justify-between px-4 py-2 border-b border-border/60 bg-background">
        <div className="flex items-center gap-2 text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
          <ProviderGlyph provider={provider} className="h-3.5 w-3.5 text-muted-foreground" />
          <span>{activeProviderMeta.sectionTitle}</span>
        </div>

        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-md border border-border bg-panel/70 p-0.5">
            <button
              type="button"
              onClick={() => dispatch({ type: 'set_view_mode', viewMode: 'list' })}
              aria-label="List view"
              className={cn(
                'rounded p-1 cursor-pointer transition-colors',
                viewMode === 'list' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <LayoutList className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => dispatch({ type: 'set_view_mode', viewMode: 'board' })}
              aria-label="Kanban board view"
              className={cn(
                'rounded p-1 cursor-pointer transition-colors',
                viewMode === 'board' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Columns3 className="h-3.5 w-3.5" />
            </button>
          </div>

          <Button size="sm" variant="outline" className="h-6 px-2 text-[11px]">
            <SlidersHorizontal className="h-3 w-3" />
            <span>View</span>
          </Button>
          <span className="text-[11px] font-mono text-muted-foreground">{filteredTasks.length} shown</span>
        </div>
      </div>

      {/* Body: TanStack DataTable OR Kanban Board */}
      <div className="flex-1 overflow-auto">
        {viewMode === 'list' ? (
          <DataTable
            data={filteredTasks}
            columns={columns}
            emptyMessage="No issues match the current filter."
          />
        ) : (
          <div className="grid h-full grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3 p-4">
            {(['backlog', 'in_progress', 'in_review', 'done'] as const).map((col) => {
              const colItems = filteredTasks.filter((t) => t.status === col);
              const st = STATUS_STYLE[col];
              return (
                <div
                  key={col}
                  className="flex flex-col rounded-xl border border-border/80 bg-panel/45 overflow-hidden"
                >
                  <div className="flex items-center justify-between border-b border-border/70 px-3 py-2">
                    <span className="flex items-center gap-2 text-xs font-semibold text-foreground">
                      <span className={cn('h-2 w-2 rounded-full', st.dot)} />
                      {st.colTitle}
                    </span>
                    <Badge variant="secondary" className="font-mono">
                      {colItems.length}
                    </Badge>
                  </div>
                  <div className="flex-1 overflow-y-auto p-2 space-y-2">
                    {colItems.map((item) => (
                      <div
                        key={item.id}
                        className="rounded-lg border border-border/70 bg-card p-2.5 space-y-2 hover:border-primary/40 transition-colors"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="inline-flex items-center gap-1.5 font-mono text-[10.5px] text-muted-foreground">
                            <ProviderGlyph provider={item.provider} className="h-3 w-3" />
                            {item.key}
                          </span>
                          <PriorityBars priority={item.priority} />
                        </div>
                        <div className="text-xs font-medium text-foreground leading-snug">{item.title}</div>
                        <div className="flex items-center justify-between gap-2 pt-0.5">
                          <div className="flex flex-wrap gap-1">
                            {item.labels.slice(0, 2).map((lbl) => (
                              <Badge key={lbl} variant="secondary" className="text-[9.5px]">
                                {lbl}
                              </Badge>
                            ))}
                          </div>
                          <div className="flex items-center gap-1.5">
                            <Avatar label={item.assignee.initials} accent={item.assignee.accent} size="xs" />
                            <Button
                              size="icon-sm"
                              variant={item.linkedThreadId ? 'secondary' : 'ghost'}
                              onClick={() => onOpenTaskWorkspace?.(item)}
                              title="Open or create Task Thread"
                            >
                              <ArrowRight className="h-3 w-3" />
                            </Button>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
