import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Loader2,
  Terminal,
  X,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { cn } from '@/shared/lib/utils';
import type { EffectiveBotProfile } from '@/shared/api/types';
import type { ObservedBotTask } from '../hooks/useBotTurnActivity';

export interface BotTasksTrayProps {
  tasks: ObservedBotTask[];
  bots: EffectiveBotProfile[];
  /** A bot turn is in progress, so more tasks may follow the finished ones. */
  working?: boolean;
  onClearCompleted?: () => void;
}

function formatDuration(startedAt: number, endAt: number): string {
  const sec = Math.max(0, Math.floor((endAt - startedAt) / 1000));
  if (sec < 60) return `${sec}s`;
  const m = Math.floor(sec / 60);
  const rem = sec % 60;
  return `${m}m ${rem}s`;
}

/**
 * Live collapsible tray above the Composer showing subagents, background
 * commands, and watchers launched by bots in the active conversation.
 *
 * It opens with the first running task and stays open until the turn ends:
 * following each short command would open and close it all the time.
 */
export function BotTasksTray({ tasks, bots, working = false, onClearCompleted }: BotTasksTrayProps) {
  const runningCount = tasks.filter((t) => t.status === 'running').length;
  const completedCount = tasks.length - runningCount;
  const [expandedOverride, setExpandedOverride] = useState<boolean | null>(null);
  const [autoExpanded, setAutoExpanded] = useState(runningCount > 0);
  const [nowTick, setNowTick] = useState(() => Date.now());
  const listRef = useRef<HTMLDivElement>(null);
  const followNewestRef = useRef(true);

  if (runningCount > 0 && !autoExpanded) setAutoExpanded(true);
  if (runningCount === 0 && !working && autoExpanded) setAutoExpanded(false);

  const expanded = expandedOverride ?? autoExpanded;
  const newestTaskId = tasks[tasks.length - 1]?.taskId;

  // Keep the newest task in view unless the user scrolled up to read.
  useLayoutEffect(() => {
    const list = listRef.current;
    if (list && followNewestRef.current) list.scrollTop = list.scrollHeight;
  }, [expanded, newestTaskId]);

  useEffect(() => {
    if (runningCount === 0) return;
    setNowTick(Date.now());
    const id = window.setInterval(() => setNowTick(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [runningCount]);

  if (tasks.length === 0) return null;

  const botById = Object.fromEntries(bots.map((b) => [b.id, b.name]));

  return (
    <div
      aria-label="Live subagents and background tasks"
      className="border-t border-border/80 bg-panel/70 text-xs"
    >
      <div className="flex min-h-8 items-center justify-between gap-2 px-3 py-1">
        <button
          type="button"
          aria-expanded={expanded}
          onClick={() => {
            followNewestRef.current = true;
            setExpandedOverride(!expanded);
          }}
          className="flex min-w-0 items-center gap-2 text-left cursor-pointer hover:text-foreground text-muted-foreground"
        >
          {expanded ? (
            <ChevronDown className="h-3.5 w-3.5 shrink-0" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5 shrink-0" />
          )}
          {runningCount > 0 ? (
            <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-amber-400" />
          ) : (
            <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
          )}
          <span className="font-medium text-foreground truncate">
            Subagents & Background Tasks
          </span>
          {runningCount > 0 && (
            <Badge variant="default" className="h-4 px-1.5 text-[10px]">
              {runningCount} running
            </Badge>
          )}
          {completedCount > 0 && (
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px]">
              {completedCount} done
            </Badge>
          )}
        </button>

        {completedCount > 0 && onClearCompleted && (
          <button
            type="button"
            onClick={onClearCompleted}
            aria-label="Clear completed tasks"
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <X className="h-3 w-3" />
            <span>Clear</span>
          </button>
        )}
      </div>

      {expanded && (
        <div
          ref={listRef}
          onScroll={(e) => {
            const el = e.currentTarget;
            followNewestRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
          }}
          className="max-h-40 overflow-y-auto border-t border-border/50 divide-y divide-border/40 px-3 py-1"
        >
          {tasks.map((task) => {
            const KindIcon =
              task.kind === 'subagent'
                ? Bot
                : task.kind === 'watcher'
                  ? Clock
                  : Terminal;
            const kindColor =
              task.kind === 'subagent'
                ? 'text-violet-400'
                : task.kind === 'watcher'
                  ? 'text-amber-400'
                  : 'text-sky-400';
            const kindLabel =
              task.kind === 'subagent'
                ? 'Subagent'
                : task.kind === 'watcher'
                  ? 'Watcher'
                  : 'Task';
            const endAt = task.completedAt ?? nowTick;
            return (
              <div key={task.taskId} className="flex items-start justify-between gap-2 py-1.5">
                <div className="flex items-start gap-2 min-w-0">
                  {task.status === 'running' ? (
                    <Loader2 className="mt-0.5 h-3.5 w-3.5 shrink-0 animate-spin text-amber-400" />
                  ) : task.status === 'failed' ? (
                    <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-400" />
                  ) : (
                    <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  )}
                  <KindIcon className={cn('mt-0.5 h-3.5 w-3.5 shrink-0', kindColor)} />
                  <div className="min-w-0">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className="font-medium text-foreground truncate">{task.title}</span>
                      <span className="shrink-0 whitespace-nowrap rounded bg-secondary/70 px-1 py-0.2 text-[9.5px] text-muted-foreground">
                        {kindLabel} · {botById[task.botId] ?? task.botId}
                      </span>
                    </div>
                    {/* Always one line, so a row keeps its height when output arrives. */}
                    <p className="truncate text-[11px] text-muted-foreground">{task.detail || '\u00a0'}</p>
                  </div>
                </div>
                <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                  {formatDuration(task.startedAt, endAt)}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
