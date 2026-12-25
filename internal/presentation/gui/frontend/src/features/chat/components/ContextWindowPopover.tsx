import { useEffect, useReducer, useRef } from 'react';
import { Loader2, Minimize2, Sparkles } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { HarnessGlyph } from '@/features/usage';
import { cn } from '@/shared/lib/utils';
import type { BotContextWindowDTO, ConversationContextViewDTO } from '@/shared/api/types';

export interface ContextWindowPopoverProps {
  context: ConversationContextViewDTO | null | undefined;
  compactingTarget?: string | null; // '__all__' | botId | null
  disabled?: boolean;
  onCompact?: (botId?: string) => void | Promise<unknown>;
}

interface PopoverState {
  open: boolean;
  pinned: boolean;
}

type PopoverAction =
  | { type: 'hover_open' }
  | { type: 'hover_close' }
  | { type: 'toggle_pin' }
  | { type: 'close' };

function popoverReducer(state: PopoverState, action: PopoverAction): PopoverState {
  switch (action.type) {
    case 'hover_open':
      return { ...state, open: true };
    case 'hover_close':
      return state.pinned ? state : { open: false, pinned: false };
    case 'toggle_pin':
      if (state.open && state.pinned) {
        return { open: false, pinned: false };
      }
      return { open: true, pinned: true };
    case 'close':
      return { open: false, pinned: false };
    default:
      return state;
  }
}

export function formatContextTokens(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return '0';
  if (tokens >= 1_000_000) {
    const m = tokens / 1_000_000;
    return Number.isInteger(m) ? `${m}M` : `${m.toFixed(1)}M`;
  }
  if (tokens >= 1_000) {
    const k = tokens / 1_000;
    if (k >= 100) return `${Math.round(k)}k`;
    return `${k.toFixed(1)}k`;
  }
  return String(Math.round(tokens));
}

function toneStrokeClass(pct: number): string {
  if (pct >= 85) return 'stroke-rose-400';
  if (pct >= 65) return 'stroke-amber-400';
  return 'stroke-sky-400';
}

function toneBarClass(pct: number): string {
  if (pct >= 85) return 'bg-rose-500';
  if (pct >= 65) return 'bg-amber-400';
  return 'bg-sky-500';
}

function ContextRing({ percent, spinning }: { percent: number; spinning?: boolean }) {
  const clamped = Math.min(100, Math.max(0, percent));
  const r = 7;
  const circumference = 2 * Math.PI * r;
  // Show at least a subtle visible arc whenever > 0%
  const visiblePct = clamped > 0 ? Math.max(clamped, 3) : 0;
  const dashOffset = circumference * (1 - visiblePct / 100);

  if (spinning) {
    return <Loader2 className="h-4 w-4 animate-spin text-sky-400" aria-hidden="true" />;
  }

  return (
    <svg viewBox="0 0 18 18" className="h-4 w-4 -rotate-90" aria-hidden="true">
      <circle
        cx="9"
        cy="9"
        r={r}
        fill="none"
        strokeWidth="2.1"
        className="stroke-muted-foreground/30"
      />
      {visiblePct > 0 && (
        <circle
          cx="9"
          cy="9"
          r={r}
          fill="none"
          strokeWidth="2.1"
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={dashOffset}
          className={cn('transition-[stroke-dashoffset,stroke] duration-200', toneStrokeClass(clamped))}
        />
      )}
    </svg>
  );
}

function ProgressBar({ percent, threshold = 85 }: { percent: number; threshold?: number }) {
  const clamped = Math.min(100, Math.max(0, percent));
  return (
    <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-secondary/90">
      <div
        className={cn('h-full rounded-full transition-[width] duration-200', toneBarClass(clamped))}
        style={{ width: `${clamped}%` }}
      />
      {threshold > 0 && threshold < 100 && (
        <span
          style={{ left: `${threshold}%` }}
          className="pointer-events-none absolute top-0 bottom-0 w-px bg-foreground/25"
          title={`Auto-compact threshold (${threshold}%)`}
        />
      )}
    </div>
  );
}

export function ContextWindowPopover({
  context,
  compactingTarget = null,
  disabled = false,
  onCompact,
}: ContextWindowPopoverProps) {
  const [state, dispatch] = useReducer(popoverReducer, { open: false, pinned: false });
  const containerRef = useRef<HTMLDivElement>(null);
  const closeTimerRef = useRef<number | null>(null);

  const cancelCloseTimer = () => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  };

  const scheduleHoverClose = () => {
    cancelCloseTimer();
    closeTimerRef.current = window.setTimeout(() => {
      dispatch({ type: 'hover_close' });
    }, 180);
  };

  useEffect(() => {
    return () => cancelCloseTimer();
  }, []);

  useEffect(() => {
    if (!state.open) return;
    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (containerRef.current && target && !containerRef.current.contains(target)) {
        dispatch({ type: 'close' });
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        dispatch({ type: 'close' });
      }
    };
    document.addEventListener('pointerdown', handlePointerDown, true);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown, true);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [state.open]);

  const bots: BotContextWindowDTO[] = context?.bots ?? [];
  const isGroupMulti = context?.mode === 'group' && bots.length > 1;
  const primaryBot = bots[0] ?? null;
  const peakPercent = context?.max_usage_percent ?? primaryBot?.usage_percent ?? 0;
  const threshold = context?.auto_compact_threshold ?? 85;
  const isCompactingAny = Boolean(compactingTarget);

  const ariaSummary = primaryBot
    ? `Context window ${Math.round(peakPercent)}% (${formatContextTokens(primaryBot.used_tokens)} / ${formatContextTokens(primaryBot.context_limit_tokens)})`
    : `Context window ${Math.round(peakPercent)}%`;

  return (
    <div
      ref={containerRef}
      className="relative inline-flex items-center"
      onMouseEnter={() => {
        cancelCloseTimer();
        dispatch({ type: 'hover_open' });
      }}
      onMouseLeave={scheduleHoverClose}
    >
      <button
        type="button"
        disabled={disabled}
        aria-haspopup="dialog"
        aria-expanded={state.open}
        aria-label={ariaSummary}
        onClick={() => dispatch({ type: 'toggle_pin' })}
        className={cn(
          'inline-flex h-7 items-center gap-1 rounded-md border px-1.5 text-[11px] font-medium transition-colors cursor-pointer select-none',
          peakPercent >= 85
            ? 'border-rose-500/45 bg-rose-500/10 text-rose-200 hover:bg-rose-500/15'
            : peakPercent >= 65
              ? 'border-amber-500/40 bg-amber-500/10 text-amber-200 hover:bg-amber-500/15'
              : 'border-border/70 bg-secondary/50 text-muted-foreground hover:bg-accent/70 hover:text-foreground',
          disabled && 'opacity-60 cursor-not-allowed',
        )}
      >
        <ContextRing percent={peakPercent} spinning={isCompactingAny} />
        {isGroupMulti && (
          <span className="font-mono text-[10px] tabular-nums">
            {Math.round(peakPercent)}%
          </span>
        )}
      </button>

      {state.open && (
        <div
          role="dialog"
          aria-label="Context window usage"
          className={cn(
            'absolute bottom-full left-0 mb-2 z-30 rounded-xl border border-border bg-popover p-3 shadow-2xl',
            isGroupMulti ? 'w-[340px] max-w-[calc(100vw-2rem)]' : 'w-[280px] max-w-[calc(100vw-2rem)]',
          )}
        >
          {isGroupMulti ? (
            <div className="space-y-2.5">
              {/* Group header */}
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <span className="text-xs font-semibold text-foreground">Context</span>
                  <Badge variant="outline" className="text-[9.5px] font-mono">
                    {bots.length} agents · peak {Math.round(peakPercent)}%
                  </Badge>
                </div>
                {onCompact && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={disabled || isCompactingAny}
                    onClick={() => void onCompact(undefined)}
                    className="h-6 px-2 text-[10.5px]"
                  >
                    {compactingTarget === '__all__' ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (
                      <Minimize2 className="h-3 w-3" />
                    )}
                    <span>Compact all</span>
                  </Button>
                )}
              </div>

              {/* Per-agent rows */}
              <div className="max-h-56 overflow-y-auto space-y-2 pr-0.5">
                {bots.map((b) => {
                  const rowCompacting = compactingTarget === b.bot_id || compactingTarget === '__all__';
                  return (
                    <div
                      key={b.bot_id}
                      className="rounded-lg border border-border/70 bg-panel/60 p-2 space-y-1.5"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <Avatar
                            label={b.avatar || b.bot_name || b.bot_id}
                            src={b.avatar_image || undefined}
                            size="sm"
                          />
                          <div className="min-w-0">
                            <div className="flex items-center gap-1">
                              <span className="truncate text-[11.5px] font-medium text-foreground">
                                {b.handle || `@${b.bot_id}`}
                              </span>
                              {b.model?.harness_id && (
                                <HarnessGlyph harnessId={b.model.harness_id} className="h-3 w-3 shrink-0" />
                              )}
                            </div>
                            <div className="truncate font-mono text-[10px] text-muted-foreground">
                              {b.model?.model_id ? `${b.model.model_id} · ` : ''}
                              {formatContextTokens(b.used_tokens)}/{formatContextTokens(b.context_limit_tokens)} ({Math.round(b.usage_percent)}%)
                            </div>
                          </div>
                        </div>

                        {onCompact && (
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            disabled={disabled || isCompactingAny}
                            aria-label={`Compact context for ${b.handle || b.bot_id}`}
                            onClick={() => void onCompact(b.bot_id)}
                            className="h-6 px-2 text-[10.5px] shrink-0"
                          >
                            {rowCompacting ? (
                              <Loader2 className="h-3 w-3 animate-spin" />
                            ) : (
                              <Minimize2 className="h-3 w-3" />
                            )}
                            <span>Compact</span>
                          </Button>
                        )}
                      </div>
                      <ProgressBar percent={b.usage_percent} threshold={threshold} />
                    </div>
                  );
                })}
              </div>

              {/* Group footer */}
              <div className="flex items-center justify-between gap-2 border-t border-border/60 pt-2 text-[10.5px] text-muted-foreground">
                <span className="inline-flex items-center gap-1">
                  <Sparkles className="h-3 w-3 text-sky-400" />
                  Auto-compacts each agent at {threshold}%
                </span>
                {context && context.compacted_through_seq > 0 && (
                  <span className="font-mono text-[10px]">
                    Checkpoint #{context.compacted_through_seq}
                  </span>
                )}
              </div>
            </div>
          ) : (
            <div className="space-y-2.5">
              {/* Direct chat Orca-style header */}
              <div className="flex items-baseline justify-between gap-3">
                <span className="text-xs font-semibold text-foreground">Context</span>
                <span className="font-mono text-xs tabular-nums text-muted-foreground">
                  {formatContextTokens(primaryBot?.used_tokens ?? 0)}/
                  {formatContextTokens(primaryBot?.context_limit_tokens ?? 200_000)} (
                  {Math.round(primaryBot?.usage_percent ?? peakPercent)}%)
                </span>
              </div>

              <ProgressBar
                percent={primaryBot?.usage_percent ?? peakPercent}
                threshold={threshold}
              />

              <div className="space-y-1 text-[11px] text-muted-foreground">
                <p>
                  {primaryBot?.source === 'provider_usage'
                    ? 'Measured from the last response.'
                    : 'Estimated from conversation history.'}
                </p>
                <div className="flex items-center justify-between gap-2 text-[10.5px]">
                  <span className="inline-flex items-center gap-1">
                    <Sparkles className="h-3 w-3 text-sky-400" />
                    Auto-compacts at {threshold}%
                  </span>
                  {context && context.compacted_through_seq > 0 && (
                    <span className="font-mono text-[10px] text-foreground/80">
                      Compacted #{context.compacted_through_seq}
                    </span>
                  )}
                </div>
              </div>

              {onCompact && (
                <div className="border-t border-border/60 pt-2 flex items-center justify-between gap-2">
                  <span className="text-[10.5px] text-muted-foreground">
                    {context?.uncompacted_messages ?? 0} recent msg{(context?.uncompacted_messages ?? 0) === 1 ? '' : 's'}
                  </span>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={disabled || isCompactingAny}
                    onClick={() => void onCompact(undefined)}
                    className="h-6 px-2.5 text-[11px]"
                  >
                    {isCompactingAny ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (
                      <Minimize2 className="h-3 w-3" />
                    )}
                    <span>{isCompactingAny ? 'Compacting...' : 'Compact now'}</span>
                  </Button>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
