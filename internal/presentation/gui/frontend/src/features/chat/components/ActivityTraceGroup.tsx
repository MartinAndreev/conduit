import { useMemo, useState } from 'react';
import {
  Brain,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Eye,
  Pencil,
  Search,
  Terminal,
  Wrench,
} from 'lucide-react';
import type { CollapsibleEntryDTO } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';
import {
  classifyActivityEntry,
  coalesceActivityEntries,
  formatActivityLabel,
  summarizeActivityEntries,
  type ActivityCategory,
} from '../lib/activitySummary';

export interface ActivityTraceGroupProps {
  messageId: string;
  entries: CollapsibleEntryDTO[];
}

function categoryIcon(category: ActivityCategory) {
  switch (category) {
    case 'reasoning':
      return <Brain className="h-3.5 w-3.5 shrink-0 text-violet-400/80" />;
    case 'read':
      return <Eye className="h-3.5 w-3.5 shrink-0 text-sky-400/80" />;
    case 'search':
      return <Search className="h-3.5 w-3.5 shrink-0 text-cyan-400/80" />;
    case 'edit':
      return <Pencil className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />;
    case 'command':
      return <Terminal className="h-3.5 w-3.5 shrink-0 text-emerald-400/80" />;
    default:
      return <Wrench className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />;
  }
}

function statusPill(status?: string) {
  if (!status) return null;
  const lower = status.toLowerCase();
  const isOk = lower === 'succeeded' || lower === 'passed' || lower === 'ok';
  const isFail = lower === 'failed' || lower === 'error' || lower === 'denied';
  return (
    <span
      className={cn(
        'rounded px-1.5 py-0.2 font-mono text-[10px] leading-4',
        isOk
          ? 'bg-emerald-500/12 text-emerald-300/90'
          : isFail
            ? 'bg-rose-500/12 text-rose-300/90'
            : 'bg-secondary/70 text-muted-foreground',
      )}
    >
      {status}
    </span>
  );
}

export function ActivityTraceGroup({ messageId, entries }: ActivityTraceGroupProps) {
  const [groupOpen, setGroupOpen] = useState(false);
  const [expandedRows, setExpandedRows] = useState<Record<number, boolean>>({});
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null);

  const normalizedEntries = useMemo(() => coalesceActivityEntries(entries), [entries]);
  const summary = useMemo(() => summarizeActivityEntries(normalizedEntries), [normalizedEntries]);

  if (normalizedEntries.length === 0) return null;

  const toggleRow = (idx: number) => {
    setExpandedRows((prev) => ({ ...prev, [idx]: !prev[idx] }));
  };

  const handleCopyDetail = (idx: number, detail: string) => {
    void navigator.clipboard?.writeText(detail).then(() => {
      setCopiedIdx(idx);
      setTimeout(() => setCopiedIdx((curr) => (curr === idx ? null : curr)), 1500);
    });
  };

  // Single-entry trace renders directly as a sleek inline row (expandable if it has detail).
  if (normalizedEntries.length === 1) {
    const entry = normalizedEntries[0];
    const cat = classifyActivityEntry(entry);
    const label = formatActivityLabel(entry);
    const hasDetail = Boolean(entry.detail && entry.detail.trim());
    const isOpen = hasDetail && Boolean(expandedRows[0]);

    return (
      <div className="max-w-3xl pt-0.5">
        <button
          type="button"
          disabled={!hasDetail}
          onClick={() => hasDetail && toggleRow(0)}
          className={cn(
            'group/act inline-flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-[11.5px] text-muted-foreground transition-colors',
            hasDetail ? 'hover:bg-accent/50 hover:text-foreground cursor-pointer' : 'cursor-default',
          )}
        >
          {categoryIcon(cat)}
          <span className="font-mono text-[11px]">{label}</span>
          {statusPill(entry.status)}
          {entry.duration_ms ? (
            <span className="font-mono text-[10px] text-muted-foreground/70">
              {(entry.duration_ms / 1000).toFixed(2)}s
            </span>
          ) : null}
          {hasDetail &&
            (isOpen ? (
              <ChevronDown className="h-3 w-3 opacity-70" />
            ) : (
              <ChevronRight className="h-3 w-3 opacity-70" />
            ))}
        </button>

        {isOpen && entry.detail && (
          <div className="ml-2 mt-1 border-l border-border/60 pl-3">
            <pre className="rounded-md border border-border/60 bg-panel/70 px-2.5 py-1.5 font-mono text-[10.5px] text-muted-foreground overflow-x-auto whitespace-pre-wrap break-words max-h-60 overflow-y-auto">
              {entry.detail}
            </pre>
          </div>
        )}
      </div>
    );
  }

  // Multi-entry trace collapses into a single Orca-style summary line; click to expand the timeline tree.
  return (
    <div className="max-w-3xl pt-0.5">
      <button
        type="button"
        onClick={() => setGroupOpen((prev) => !prev)}
        aria-expanded={groupOpen}
        className="inline-flex items-center gap-2 rounded-md px-1.5 py-1 text-left text-[12px] text-muted-foreground hover:bg-accent/50 hover:text-foreground transition-colors cursor-pointer"
      >
        <Wrench className="h-3.5 w-3.5 shrink-0 text-muted-foreground/85" />
        <span className="font-medium text-foreground/80">{summary.headline}</span>
        {summary.failedCount > 0 && (
          <span className="rounded bg-rose-500/12 px-1.5 py-0.2 font-mono text-[10px] text-rose-300/90">
            {summary.failedCount} failed
          </span>
        )}
        {summary.totalDurationMs > 0 && (
          <span className="font-mono text-[10px] text-muted-foreground/70">
            {(summary.totalDurationMs / 1000).toFixed(1)}s
          </span>
        )}
        {groupOpen ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 opacity-75" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 opacity-75" />
        )}
      </button>

      {groupOpen && (
        <div className="ml-2.5 mt-1 border-l border-border/60 pl-3 space-y-0.5">
          {normalizedEntries.map((entry, idx) => {
            const cat = classifyActivityEntry(entry);
            const label = formatActivityLabel(entry);
            const hasDetail = Boolean(entry.detail && entry.detail.trim());
            const rowOpen = hasDetail && Boolean(expandedRows[idx]);

            return (
              <div key={`${messageId}-trace-${idx}`} className="group/row">
                <div className="flex items-center justify-between gap-2 rounded-md px-1.5 py-1 hover:bg-accent/40 transition-colors">
                  <button
                    type="button"
                    disabled={!hasDetail}
                    onClick={() => hasDetail && toggleRow(idx)}
                    className={cn(
                      'flex flex-1 items-center gap-2 min-w-0 text-left text-[11.5px] text-muted-foreground',
                      hasDetail ? 'hover:text-foreground cursor-pointer' : 'cursor-default',
                    )}
                  >
                    {categoryIcon(cat)}
                    <span className="truncate font-mono text-[11px] text-foreground/85">{label}</span>
                    {hasDetail &&
                      (rowOpen ? (
                        <ChevronDown className="h-3 w-3 shrink-0 opacity-60" />
                      ) : (
                        <ChevronRight className="h-3 w-3 shrink-0 opacity-60" />
                      ))}
                  </button>

                  <div className="flex items-center gap-1.5 shrink-0">
                    {entry.duration_ms ? (
                      <span className="font-mono text-[10px] text-muted-foreground/70">
                        {(entry.duration_ms / 1000).toFixed(2)}s
                      </span>
                    ) : null}
                    {statusPill(entry.status)}
                    {hasDetail && entry.detail && (
                      <button
                        type="button"
                        onClick={() => handleCopyDetail(idx, entry.detail!)}
                        aria-label={`Copy ${label} details`}
                        className="opacity-0 group-hover/row:opacity-100 inline-flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-opacity"
                      >
                        {copiedIdx === idx ? (
                          <Check className="h-3 w-3 text-emerald-400" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                      </button>
                    )}
                  </div>
                </div>

                {rowOpen && entry.detail && (
                  <pre className="ml-5 mt-1 mb-1.5 rounded-md border border-border/60 bg-panel/70 px-2.5 py-1.5 font-mono text-[10.5px] text-muted-foreground overflow-x-auto whitespace-pre-wrap break-words max-h-60 overflow-y-auto">
                    {entry.detail}
                  </pre>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
