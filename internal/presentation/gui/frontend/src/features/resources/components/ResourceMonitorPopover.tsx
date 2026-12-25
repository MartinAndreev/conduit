import { useEffect, useRef } from 'react';
import {
  Activity,
  Bot,
  ChevronDown,
  ChevronRight,
  Cpu,
  FolderGit2,
  Globe,
  HardDrive,
  Layers,
  Loader2,
  Puzzle,
  RefreshCw,
  Square,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type { PTYResourceDTO, ResourceNodeDTO, ResourceSnapshotDTO } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';
import {
  formatBytes,
  useResourceMonitor,
  type ResourceMonitorTab,
} from '../hooks/useResourceMonitor';

export interface ResourceMonitorPopoverProps {
  transport?: DaemonTransport | null;
  mockSnapshot?: ResourceSnapshotDTO | null;
  fallbackPTYCount?: number;
  initialOpen?: boolean;
  initialTab?: ResourceMonitorTab;
  onJumpToTerminal?: (pty: PTYResourceDTO) => void;
  onOpenProjectWorktrees?: (projectId: string) => void;
  onClosePTYOverride?: (terminalId: string) => void;
  onEvictSessionOverride?: (conversationId: string, botId: string) => void;
}

const CATEGORY_COLORS: Record<string, string> = {
  conduit: 'bg-violet-400',
  agents: 'bg-sky-400',
  terminals: 'bg-emerald-400',
  browser: 'bg-amber-400',
  plugins: 'bg-pink-400',
};

function NodeKindIcon({ kind }: { kind: string }) {
  switch (kind) {
    case 'daemon':
    case 'gui':
    case 'group':
      return <Cpu className="h-3.5 w-3.5 text-violet-400 shrink-0" />;
    case 'project':
      return <FolderGit2 className="h-3.5 w-3.5 text-sky-400 shrink-0" />;
    case 'agent':
      return <Bot className="h-3.5 w-3.5 text-sky-300 shrink-0" />;
    case 'terminal':
      return <Terminal className="h-3.5 w-3.5 text-emerald-400 shrink-0" />;
    case 'browser':
      return <Globe className="h-3.5 w-3.5 text-amber-300 shrink-0" />;
    case 'plugin':
      return <Puzzle className="h-3.5 w-3.5 text-pink-400 shrink-0" />;
    default:
      return <Layers className="h-3.5 w-3.5 text-muted-foreground shrink-0" />;
  }
}

export function ResourceMonitorPopover({
  transport,
  mockSnapshot,
  fallbackPTYCount = 0,
  initialOpen = false,
  initialTab = 'resources',
  onJumpToTerminal,
  onOpenProjectWorktrees,
  onClosePTYOverride,
  onEvictSessionOverride,
}: ResourceMonitorPopoverProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const {
    state,
    dispatch,
    snapshot,
    isLoading,
    isFetching,
    error,
    refresh,
    closePTY,
    evictSession,
  } = useResourceMonitor({
    transport,
    mockSnapshot,
    initialOpen,
    initialTab,
  });

  useEffect(() => {
    if (!state.open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        dispatch({ type: 'set_open', open: false });
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') dispatch({ type: 'set_open', open: false });
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [state.open, dispatch]);

  const activePTYCount = snapshot ? snapshot.active_pty_count : fallbackPTYCount;
  const totalRSS = snapshot?.total_rss_bytes ?? 0;
  const sysTotal = snapshot?.system_total_bytes ?? 0;
  const memSharePct = sysTotal > 0 ? Math.min(100, (totalRSS / sysTotal) * 100) : 0;

  const handleClosePTY = (terminalId: string) => {
    if (onClosePTYOverride) {
      onClosePTYOverride(terminalId);
      return;
    }
    closePTY(terminalId);
  };

  const handleEvictSession = (node: ResourceNodeDTO) => {
    if (onEvictSessionOverride) {
      onEvictSessionOverride(node.conversation_id ?? '', node.bot_id ?? '');
      return;
    }
    evictSession(node.id, node.conversation_id ?? '', node.bot_id ?? '');
  };

  const renderTreeNode = (node: ResourceNodeDTO, depth: number) => {
    const hasChildren = Boolean(node.children && node.children.length > 0);
    const collapsed = Boolean(state.collapsedIds[node.id]);
    const isStopping = state.stoppingId === node.id;

    return (
      <div key={node.id}>
        <div
          className="group flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs hover:bg-accent/55 transition-colors"
          style={{ paddingLeft: `${8 + depth * 14}px` }}
        >
          {hasChildren ? (
            <button
              type="button"
              onClick={() => dispatch({ type: 'toggle_node', id: node.id })}
              aria-label={collapsed ? `Expand ${node.label}` : `Collapse ${node.label}`}
              className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded text-muted-foreground hover:text-foreground cursor-pointer"
            >
              {collapsed ? <ChevronRight className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
            </button>
          ) : (
            <span className="w-4 shrink-0" />
          )}

          <NodeKindIcon kind={node.kind} />

          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5 min-w-0">
              <span className="truncate font-medium text-foreground">{node.label}</span>
              {node.status && (
                <span
                  className={cn(
                    'rounded px-1 py-px font-mono text-[9.5px]',
                    node.status === 'running' || node.status === 'ready'
                      ? 'bg-emerald-500/15 text-emerald-300'
                      : node.status === 'idle'
                        ? 'bg-sky-500/15 text-sky-300'
                        : 'bg-secondary text-muted-foreground',
                  )}
                >
                  {node.status}
                </span>
              )}
              {node.pid ? (
                <span className="hidden sm:inline font-mono text-[9.5px] text-muted-foreground/70">
                  #{node.pid}
                </span>
              ) : null}
            </div>
            {node.subtitle && (
              <div className="truncate font-mono text-[10px] text-muted-foreground/80">
                {node.subtitle}
              </div>
            )}
          </div>

          <span className="w-12 shrink-0 text-right font-mono text-[10.5px] text-muted-foreground tabular-nums">
            {node.cpu_percent > 0 ? `${node.cpu_percent.toFixed(1)}%` : '0.0%'}
          </span>
          <span className="w-16 shrink-0 text-right font-mono text-[10.5px] text-foreground/90 tabular-nums">
            {node.rss_bytes > 0 ? formatBytes(node.rss_bytes) : '—'}
          </span>

          <div className="w-6 shrink-0 flex justify-end">
            {node.can_stop && node.kind === 'terminal' && node.terminal_id && (
              <button
                type="button"
                disabled={isStopping}
                onClick={() => handleClosePTY(node.terminal_id!)}
                aria-label={`Close ${node.label}`}
                title="Close terminal"
                className="rounded p-0.5 text-muted-foreground opacity-70 hover:bg-rose-500/15 hover:text-rose-300 hover:opacity-100 cursor-pointer disabled:opacity-40"
              >
                {isStopping ? <Loader2 className="h-3 w-3 animate-spin" /> : <X className="h-3 w-3" />}
              </button>
            )}
            {node.can_stop && node.kind === 'agent' && (node.conversation_id || node.bot_id) && (
              <button
                type="button"
                disabled={isStopping}
                onClick={() => handleEvictSession(node)}
                aria-label={`Stop ${node.label}`}
                title="Stop agent session"
                className="rounded p-0.5 text-muted-foreground opacity-70 hover:bg-rose-500/15 hover:text-rose-300 hover:opacity-100 cursor-pointer disabled:opacity-40"
              >
                {isStopping ? <Loader2 className="h-3 w-3 animate-spin" /> : <Square className="h-3 w-3" />}
              </button>
            )}
          </div>
        </div>

        {hasChildren && !collapsed && (
          <div>{node.children!.map((child) => renderTreeNode(child, depth + 1))}</div>
        )}
      </div>
    );
  };

  return (
    <div ref={containerRef} className="relative flex items-center">
      {/* Status Bar Trigger Pill */}
      <button
        type="button"
        onClick={() => dispatch({ type: 'toggle_open' })}
        aria-expanded={state.open}
        aria-label="Resource Monitor and Active PTYs"
        title="Resource Monitor & Active PTYs"
        className={cn(
          'inline-flex items-center gap-1.5 rounded px-1.5 py-0.5 font-mono text-[10.5px] transition-colors cursor-pointer',
          state.open
            ? 'bg-accent text-foreground'
            : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
        )}
      >
        <Activity className="h-3 w-3 text-emerald-400" />
        <span className="hidden sm:inline">Resources</span>
        {totalRSS > 0 && (
          <span className="hidden md:inline text-[10px] text-foreground/85">{formatBytes(totalRSS)}</span>
        )}
        <span
          className={cn(
            'inline-flex items-center gap-0.5 rounded px-1 py-px text-[9.5px]',
            activePTYCount > 0
              ? 'bg-emerald-500/15 text-emerald-300'
              : 'bg-secondary/80 text-muted-foreground',
          )}
        >
          <Terminal className="h-2.5 w-2.5" />
          <span>{activePTYCount}</span>
        </span>
      </button>

      {/* Floating Resource Monitor & PTYs Popover */}
      {state.open && (
        <div
          role="dialog"
          aria-label="Resource Monitor"
          className="absolute bottom-9 right-0 z-50 flex w-[470px] max-w-[calc(100vw-24px)] max-h-[520px] flex-col overflow-hidden rounded-xl border border-border bg-panel/98 text-foreground shadow-2xl backdrop-blur-md"
        >
          {/* Header with Tabs + Refresh */}
          <div className="flex items-center justify-between border-b border-border/70 px-3 py-2">
            <div className="inline-flex items-center gap-1 rounded-lg bg-background/70 p-0.5 text-[11px]">
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_tab', tab: 'resources' })}
                className={cn(
                  'rounded-md px-2.5 py-1 font-medium transition-colors cursor-pointer',
                  state.activeTab === 'resources'
                    ? 'bg-accent text-foreground shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                Resources
              </button>
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_tab', tab: 'ptys' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition-colors cursor-pointer',
                  state.activeTab === 'ptys'
                    ? 'bg-accent text-foreground shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <span>PTYs</span>
                <span className="rounded bg-background/80 px-1 font-mono text-[10px]">
                  {activePTYCount}
                </span>
              </button>
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_tab', tab: 'cleanup' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition-colors cursor-pointer',
                  state.activeTab === 'cleanup'
                    ? 'bg-accent text-foreground shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <span>Cleanup</span>
                {(snapshot?.cleanup.stale_worktrees ?? 0) > 0 && (
                  <span className="rounded bg-amber-500/20 px-1 font-mono text-[10px] text-amber-300">
                    {snapshot?.cleanup.stale_worktrees}
                  </span>
                )}
              </button>
            </div>

            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={refresh}
                aria-label="Refresh resources"
                title="Refresh metrics"
                className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <RefreshCw className={cn('h-3.5 w-3.5', isFetching && 'animate-spin')} />
              </button>
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_open', open: false })}
                aria-label="Close resource monitor"
                className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          {/* Body */}
          <div className="flex-1 overflow-y-auto p-3">
            {isLoading && !snapshot ? (
              <div className="flex items-center justify-center gap-2 py-10 text-xs text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>Collecting process metrics...</span>
              </div>
            ) : error && !snapshot ? (
              <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-200">
                {error}
              </div>
            ) : !snapshot ? (
              <div className="py-8 text-center text-xs text-muted-foreground">
                Connect to the local Conduit daemon to inspect live CPU, RAM, and PTYs.
              </div>
            ) : state.activeTab === 'resources' ? (
              <div className="space-y-3">
                {/* Summary Memory Bar */}
                <div className="rounded-lg border border-border/70 bg-background/60 p-2.5 space-y-2">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="font-medium text-foreground">
                      Memory · {formatBytes(totalRSS)}
                      {sysTotal > 0 ? ` / ${formatBytes(sysTotal)}` : ''}
                    </span>
                    <span className="font-mono text-[10.5px] text-muted-foreground">
                      CPU {snapshot.total_cpu_percent.toFixed(1)}%
                      {sysTotal > 0 ? ` · ${memSharePct.toFixed(1)}% RAM` : ''}
                    </span>
                  </div>

                  {/* Segmented Category Bar */}
                  <div className="flex h-2 w-full overflow-hidden rounded-full bg-secondary">
                    {snapshot.categories.map((cat) => {
                      if (cat.rss_bytes <= 0) return null;
                      const denom = sysTotal > 0 ? Math.max(totalRSS, sysTotal * 0.25) : Math.max(totalRSS, 1);
                      const widthPct = Math.max(1.5, Math.min(100, (cat.rss_bytes / denom) * 100));
                      return (
                        <div
                          key={cat.id}
                          title={`${cat.label}: ${formatBytes(cat.rss_bytes)} (${cat.cpu_percent.toFixed(1)}% CPU)`}
                          className={cn('h-full transition-all', CATEGORY_COLORS[cat.id] || 'bg-primary')}
                          style={{ width: `${widthPct}%` }}
                        />
                      );
                    })}
                  </div>

                  {/* Legend */}
                  <div className="flex flex-wrap gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
                    {snapshot.categories.map((cat) => (
                      <span key={cat.id} className="inline-flex items-center gap-1">
                        <span
                          className={cn('h-2 w-2 rounded-full', CATEGORY_COLORS[cat.id] || 'bg-primary')}
                        />
                        <span>{cat.label}</span>
                        <span className="font-mono text-foreground/85">{formatBytes(cat.rss_bytes)}</span>
                      </span>
                    ))}
                  </div>
                </div>

                {/* Hierarchical Process Tree */}
                <div className="space-y-0.5">
                  <div className="flex items-center justify-between px-2 pb-1 text-[10px] font-medium uppercase tracking-wider text-muted-foreground/80">
                    <span>Process Tree</span>
                    <div className="flex items-center gap-1.5 pr-6">
                      <span className="w-12 text-right">CPU</span>
                      <span className="w-16 text-right">Mem</span>
                    </div>
                  </div>
                  {snapshot.tree.map((node) => renderTreeNode(node, 0))}
                </div>
              </div>
            ) : state.activeTab === 'ptys' ? (
              <div className="space-y-2">
                {snapshot.ptys.length === 0 ? (
                  <div className="py-10 text-center text-xs text-muted-foreground">
                    No active terminal PTY sessions. Open the Terminal tab in any thread to start one.
                  </div>
                ) : (
                  snapshot.ptys.map((pty) => {
                    const isStopping = state.stoppingId === `pty:${pty.id}`;
                    return (
                      <div
                        key={pty.id}
                        className="rounded-lg border border-border/70 bg-background/60 p-2.5 space-y-1.5"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <Terminal className="h-3.5 w-3.5 text-emerald-400 shrink-0" />
                            <span className="truncate text-xs font-medium text-foreground">
                              {pty.name}
                            </span>
                            <span
                              className={cn(
                                'rounded px-1.5 py-px font-mono text-[9.5px]',
                                pty.status === 'running'
                                  ? 'bg-emerald-500/15 text-emerald-300'
                                  : 'bg-secondary text-muted-foreground',
                              )}
                            >
                              {pty.status}
                            </span>
                            <span className="rounded bg-secondary px-1.5 py-px font-mono text-[9.5px] text-muted-foreground">
                              {pty.owner_actor === 'bot' ? `bot${pty.last_bot_id ? ` @${pty.last_bot_id}` : ''}` : 'human'}
                            </span>
                          </div>

                          <div className="flex items-center gap-1 shrink-0">
                            {onJumpToTerminal && (
                              <button
                                type="button"
                                onClick={() => {
                                  onJumpToTerminal(pty);
                                  dispatch({ type: 'set_open', open: false });
                                }}
                                className="rounded border border-border px-2 py-0.5 text-[10.5px] text-foreground hover:bg-accent cursor-pointer"
                              >
                                Open
                              </button>
                            )}
                            <button
                              type="button"
                              disabled={isStopping}
                              onClick={() => handleClosePTY(pty.id)}
                              aria-label={`Close PTY ${pty.name}`}
                              className="rounded border border-rose-500/30 px-1.5 py-0.5 text-[10.5px] text-rose-300 hover:bg-rose-500/15 cursor-pointer disabled:opacity-40"
                            >
                              {isStopping ? <Loader2 className="h-3 w-3 animate-spin" /> : 'Close'}
                            </button>
                          </div>
                        </div>

                        <div className="flex items-center justify-between gap-2 text-[10.5px] text-muted-foreground">
                          <span className="truncate">
                            {pty.project_name || pty.project_id}
                            {pty.thread_title ? ` / ${pty.thread_title}` : ''} ·{' '}
                            <span className="font-mono">{pty.shell}</span>
                          </span>
                          <span className="shrink-0 font-mono tabular-nums">
                            PID {pty.pid} · {pty.cpu_percent.toFixed(1)}% · {formatBytes(pty.rss_bytes)}
                            {pty.process_count > 1 ? ` (${pty.process_count} procs)` : ''}
                          </span>
                        </div>
                        <div className="truncate font-mono text-[10px] text-muted-foreground/75" title={pty.cwd}>
                          {pty.cwd}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            ) : (
              /* Tab 3: Cleanup */
              <div className="space-y-3">
                <div className="grid grid-cols-3 gap-2">
                  <div className="rounded-lg border border-border/70 bg-background/60 p-2.5 text-center">
                    <div className="font-mono text-base font-semibold text-foreground">
                      {snapshot.cleanup.total_worktrees}
                    </div>
                    <div className="text-[10px] text-muted-foreground">Total worktrees</div>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-background/60 p-2.5 text-center">
                    <div className="font-mono text-base font-semibold text-amber-300">
                      {snapshot.cleanup.stale_worktrees}
                    </div>
                    <div className="text-[10px] text-muted-foreground">Stale / archived</div>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-background/60 p-2.5 text-center">
                    <div className="font-mono text-base font-semibold text-muted-foreground">
                      {snapshot.cleanup.archived_threads}
                    </div>
                    <div className="text-[10px] text-muted-foreground">Archived threads</div>
                  </div>
                </div>

                {snapshot.cleanup.projects.length === 0 ? (
                  <div className="py-6 text-center text-xs text-muted-foreground">
                    No registered projects with worktrees yet.
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {snapshot.cleanup.projects.map((proj) => (
                      <div
                        key={proj.project_id}
                        className="flex items-center justify-between gap-2 rounded-lg border border-border/70 bg-background/60 px-2.5 py-2"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                            <HardDrive className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                            <span className="truncate">{proj.project_name}</span>
                          </div>
                          <div className="text-[10.5px] text-muted-foreground font-mono">
                            {proj.total_worktrees} worktrees · {proj.stale_worktrees} stale ·{' '}
                            {proj.archived_threads} archived
                          </div>
                        </div>
                        {onOpenProjectWorktrees && (
                          <button
                            type="button"
                            onClick={() => {
                              onOpenProjectWorktrees(proj.project_id);
                              dispatch({ type: 'set_open', open: false });
                            }}
                            className="inline-flex items-center gap-1 rounded border border-border px-2 py-1 text-[10.5px] text-foreground hover:bg-accent cursor-pointer shrink-0"
                          >
                            <Trash2 className="h-3 w-3 text-amber-300" />
                            <span>Manage</span>
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
