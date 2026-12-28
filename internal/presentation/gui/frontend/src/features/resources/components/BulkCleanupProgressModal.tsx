import { createPortal } from 'react-dom';
import { AlertCircle, CheckCircle2, Clock, FolderGit2, Loader2, Minimize2, Trash2, X } from 'lucide-react';
import type { CleanupJobDTO } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import { cn } from '@/shared/lib/utils';

export interface BulkCleanupProgressModalProps {
  open: boolean;
  job: CleanupJobDTO | null;
  onRunInBackground: () => void;
  onClose: (clearJob?: boolean) => void;
}

export function BulkCleanupProgressModal({
  open,
  job,
  onRunInBackground,
  onClose,
}: BulkCleanupProgressModalProps) {
  if (!open || !job || typeof document === 'undefined') return null;

  const isRunning = job.status === 'running';
  const progressPct =
    job.total > 0 ? Math.min(100, Math.round((job.completed / job.total) * 100)) : 0;

  const title = isRunning
    ? `Deleting ${job.total} workspace${job.total === 1 ? '' : 's'}`
    : job.failed > 0
      ? `Cleanup finished with ${job.failed} error${job.failed === 1 ? '' : 's'}`
      : `Deleted ${job.deleted} workspace${job.deleted === 1 ? '' : 's'}`;

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      className="fixed inset-0 z-[100] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
    >
      <div className="w-full max-w-lg overflow-hidden rounded-xl border border-border bg-panel text-foreground shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-border/70 px-4 py-3">
          <div className="flex items-center gap-2">
            {isRunning ? (
              <Loader2 className="h-4 w-4 animate-spin text-sky-400" />
            ) : job.failed > 0 ? (
              <AlertCircle className="h-4 w-4 text-amber-400" />
            ) : (
              <Trash2 className="h-4 w-4 text-emerald-400" />
            )}
            <h2 className="text-sm font-semibold">{title}</h2>
          </div>
          <button
            type="button"
            onClick={() => (isRunning ? onRunInBackground() : onClose(true))}
            aria-label="Close cleanup progress"
            className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Progress bar & counter */}
        <div className="border-b border-border/60 bg-background/50 px-4 py-3 space-y-1.5">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium text-foreground">
              {job.deleted} of {job.total} deleted
              {job.failed > 0 ? ` · ${job.failed} failed` : ''}
            </span>
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
              {progressPct}%
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-secondary">
            <div
              className={cn(
                'h-full rounded-full transition-all duration-300',
                job.failed > 0 ? 'bg-amber-400' : isRunning ? 'bg-sky-400' : 'bg-emerald-400',
              )}
              style={{ width: `${Math.max(isRunning ? 4 : 0, progressPct)}%` }}
            />
          </div>
        </div>

        {/* Per-item live status list */}
        <div className="max-h-72 overflow-y-auto divide-y divide-border/50 px-4">
          {job.items.map((item) => (
            <div
              key={`${item.project_id}:${item.worktree_id}`}
              className="flex items-start justify-between gap-3 py-2.5 text-xs"
            >
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="flex items-center gap-1.5 min-w-0">
                  <FolderGit2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                  <span className="truncate font-mono font-medium text-foreground">
                    {item.branch_name || item.worktree_id}
                  </span>
                  {item.project_name && (
                    <span className="rounded bg-secondary px-1.5 py-px text-[10px] text-muted-foreground">
                      {item.project_name}
                    </span>
                  )}
                </div>
                {item.canonical_path && (
                  <div className="truncate font-mono text-[10px] text-muted-foreground/80">
                    {item.canonical_path}
                  </div>
                )}
                {item.status === 'failed' && item.error && (
                  <div className="text-[11px] text-rose-300 leading-snug">{item.error}</div>
                )}
              </div>

              <div className="shrink-0 pt-0.5">
                {item.status === 'deleted' ? (
                  <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10.5px] font-medium text-emerald-300">
                    <CheckCircle2 className="h-3 w-3" />
                    <span>Deleted</span>
                  </span>
                ) : item.status === 'deleting' ? (
                  <span className="inline-flex items-center gap-1 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10.5px] font-medium text-sky-300">
                    <Loader2 className="h-3 w-3 animate-spin" />
                    <span>Deleting...</span>
                  </span>
                ) : item.status === 'failed' ? (
                  <span className="inline-flex items-center gap-1 rounded bg-rose-500/15 px-1.5 py-0.5 text-[10.5px] font-medium text-rose-300">
                    <AlertCircle className="h-3 w-3" />
                    <span>Failed</span>
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded bg-secondary px-1.5 py-0.5 text-[10.5px] text-muted-foreground">
                    <Clock className="h-3 w-3" />
                    <span>Queued</span>
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-border/70 bg-panel/90 px-4 py-3">
          <span className="text-[11px] text-muted-foreground">
            {isRunning
              ? 'Safe removal closes open PTYs & runs git worktree prune.'
              : 'Git worktree metadata has been pruned.'}
          </span>
          <div className="flex items-center gap-2">
            {isRunning ? (
              <Button size="sm" variant="outline" onClick={onRunInBackground}>
                <Minimize2 className="h-3.5 w-3.5" />
                <span>Run in background</span>
              </Button>
            ) : (
              <Button size="sm" onClick={() => onClose(true)}>
                <span>Done</span>
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}
