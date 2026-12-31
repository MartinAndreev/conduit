import { useEffect, useRef, type ReactNode } from 'react';
import {
  ArrowUpDown,
  ChevronRight,
  GitBranch,
  KeyRound,
  Settings,
  SlidersHorizontal,
} from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { RefreshIcon } from '@/shared/ui/refresh-icon';
import { pushErrorToast } from '@/shared/ui/toast';
import { useRefresh } from '@/shared/lib/useRefresh';
import { cn, formatCostUSD, formatTokens } from '@/shared/lib/utils';
import {
  formatResetCountdown,
  formatUpdatedAgo,
  useUsagePopoverState,
} from '@/features/usage';
import type {
  HarnessQuotaSummaryDTO,
  SettingsSectionId,
  WSConnectionState,
} from '@/shared/api/types';

export interface UsageStatusBarProps {
  quota: { window: string; summaries: HarnessQuotaSummaryDTO[] } | null;
  windowKind: 'day' | 'month';
  onChangeWindow: (window: 'day' | 'month') => void;
  onRefresh?: () => unknown;
  wsState: WSConnectionState;
  wsCursor: number;
  activeBranch?: string;
  onOpenSettings?: (section?: SettingsSectionId) => void;
  rightSlot?: ReactNode;
}

interface HarnessBrand {
  label: string;
  accent: string;
  barColor: string;
  tokenRefCap: number;
}

const HARNESS_ORDER = ['claude', 'codex', 'antigravity', 'opencode'];

const HARNESS_BRAND: Record<string, HarnessBrand> = {
  claude: { label: 'Claude', accent: 'text-[#e07a5f]', barColor: 'bg-emerald-400', tokenRefCap: 4_000_000 },
  codex: { label: 'Codex', accent: 'text-emerald-300', barColor: 'bg-emerald-400', tokenRefCap: 4_000_000 },
  antigravity: { label: 'Antigravity', accent: 'text-sky-400', barColor: 'bg-sky-400', tokenRefCap: 2_000_000 },
  opencode: { label: 'OpenCode', accent: 'text-zinc-300', barColor: 'bg-violet-400', tokenRefCap: 2_000_000 },
};

export function HarnessGlyph({ harnessId, className }: { harnessId: string; className?: string }) {
  switch (harnessId) {
    case 'claude':
      return (
        <svg viewBox="0 0 16 16" className={cn('h-3.5 w-3.5 text-[#e07a5f]', className)} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round">
          <path d="M8 2v12M2 8h12M3.8 3.8l8.4 8.4M12.2 3.8l-8.4 8.4" />
        </svg>
      );
    case 'codex':
      return (
        <svg viewBox="0 0 24 24" className={cn('h-3.5 w-3.5 text-zinc-200', className)} fill="currentColor" aria-hidden="true">
          <path d="M22.282 9.821a5.985 5.985 0 0 0-.516-4.91 6.046 6.046 0 0 0-6.51-2.9A6.065 6.065 0 0 0 4.981 4.18a5.985 5.985 0 0 0-3.998 2.9 6.046 6.046 0 0 0 .743 7.097 5.98 5.98 0 0 0 .51 4.911 6.051 6.051 0 0 0 6.515 2.9A5.985 5.985 0 0 0 13.26 24a6.056 6.056 0 0 0 5.772-4.206 5.99 5.99 0 0 0 3.997-2.9 6.056 6.056 0 0 0-.747-7.073zM13.26 22.43a4.476 4.476 0 0 1-2.876-1.04l.141-.081 4.779-2.758a.795.795 0 0 0 .392-.681v-6.737l2.02 1.168a.071.071 0 0 1 .038.052v5.583a4.504 4.504 0 0 1-4.494 4.494zM3.6 18.304a4.47 4.47 0 0 1-.535-3.014l.142.085 4.783 2.759a.771.771 0 0 0 .78 0l5.843-3.369v2.332a.08.08 0 0 1-.033.062L9.74 19.95a4.5 4.5 0 0 1-6.14-1.646zM2.34 7.896a4.485 4.485 0 0 1 2.366-1.973V11.6a.766.766 0 0 0 .388.676l5.815 3.355-2.02 1.168a.076.076 0 0 1-.071 0l-4.83-2.786A4.504 4.504 0 0 1 2.34 7.872zm16.597 3.855l-5.833-3.387L15.119 7.2a.076.076 0 0 1 .071 0l4.83 2.791a4.494 4.494 0 0 1-.676 8.105v-5.678a.79.79 0 0 0-.407-.667zm2.01-3.023l-.141-.085-4.774-2.782a.776.776 0 0 0-.785 0L9.409 9.23V6.897a.066.066 0 0 1 .028-.061l4.83-2.787a4.5 4.5 0 0 1 6.68 4.66zm-12.64 4.135l-2.02-1.164a.08.08 0 0 1-.038-.057V6.075a4.5 4.5 0 0 1 7.375-3.453l-.142.08L8.704 5.46a.795.795 0 0 0-.393.681zm1.097-2.365l2.602-1.5 2.607 1.5v2.999l-2.597 1.5-2.607-1.5z" />
        </svg>
      );
    case 'antigravity':
      return (
        <svg viewBox="0 0 16 16" className={cn('h-3.5 w-3.5', className)} fill="none">
          <path d="M8 2.2 13.2 13.4c-.9.3-1.8-.3-2.5-1.4L8 7.5 5.3 12c-.7 1.1-1.6 1.7-2.5 1.4L8 2.2Z" fill="url(#agy-g)" />
          <defs>
            <linearGradient id="agy-g" x1="3" y1="13" x2="13" y2="2" gradientUnits="userSpaceOnUse">
              <stop stopColor="#38bdf8" />
              <stop offset="0.55" stopColor="#818cf8" />
              <stop offset="1" stopColor="#f472b6" />
            </linearGradient>
          </defs>
        </svg>
      );
    case 'opencode':
      return (
        <svg viewBox="0 0 16 16" className={cn('h-3.5 w-3.5 text-zinc-300', className)} fill="none" stroke="currentColor" strokeWidth="1.5">
          <rect x="3.5" y="2.5" width="9" height="11" rx="1.2" />
          <rect x="6" y="5.5" width="4" height="5" fill="currentColor" stroke="none" />
        </svg>
      );
    default:
      return <span className={cn('inline-block h-2.5 w-2.5 rounded-full bg-primary', className)} />;
  }
}

function barTone(pct: number): string {
  if (pct >= 90) return 'bg-rose-500';
  if (pct >= 70) return 'bg-amber-400';
  return 'bg-emerald-400';
}

function formatPlanLabel(plan?: string): string {
  if (!plan) return '';
  return plan.charAt(0).toUpperCase() + plan.slice(1);
}

const LIVE_PROBLEM_TEXT: Record<NonNullable<HarnessQuotaSummaryDTO['live_problem']>, string> = {
  signed_out:
    'Only tokens are shown, because Claude Code is not signed in with a subscription on this computer. Run claude in a terminal and sign in, then refresh.',
  expired: 'Only tokens are shown, because the sign-in of Claude Code has expired. Send a message with Claude Code to renew it, then refresh.',
  unavailable: 'Only tokens are shown, because Anthropic did not give the usage of your subscription. Try again later.',
};

const refreshFailed = (error: unknown) => pushErrorToast(error, 'Could not refresh the usage');

export function UsageStatusBar({
  quota,
  windowKind,
  onChangeWindow,
  onRefresh,
  wsState,
  wsCursor,
  activeBranch,
  onOpenSettings,
  rightSlot,
}: UsageStatusBarProps) {
  const { state: refreshState, refresh } = useRefresh(() => onRefresh?.(), refreshFailed);
  const hoverCloseTimerRef = useRef<number | null>(null);

  const cancelHoverClose = () => {
    if (hoverCloseTimerRef.current !== null) {
      window.clearTimeout(hoverCloseTimerRef.current);
      hoverCloseTimerRef.current = null;
    }
  };

  const scheduleHoverClose = () => {
    cancelHoverClose();
    hoverCloseTimerRef.current = window.setTimeout(() => {
      hoverCloseTimerRef.current = null;
      dispatch({ type: 'select_harness', harnessId: null });
    }, 140);
  };

  useEffect(() => () => cancelHoverClose(), []);

  const rawSummaries = quota?.summaries ?? [];
  const orderedSummaries = [...rawSummaries].sort((a, b) => {
    const ai = HARNESS_ORDER.indexOf(a.harness_id);
    const bi = HARNESS_ORDER.indexOf(b.harness_id);
    return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
  });

  const { state, dispatch, activeHarness } = useUsagePopoverState(orderedSummaries);

  const visibleInStrip = orderedSummaries.filter((s) => !state.hiddenHarnesses.includes(s.harness_id));

  const formatPercentDisplay = (pct: number): string => {
    const clamped = Math.min(100, Math.max(0, Math.round(pct)));
    const shown = state.displayMode === 'left' ? Math.max(0, 100 - clamped) : clamped;
    return `${shown}%`;
  };

  const renderCompactMetric = (item: HarnessQuotaSummaryDTO): string => {
    if (typeof item.used_percent === 'number') {
      return formatPercentDisplay(item.used_percent);
    }
    const totalTok = item.input_tokens + item.output_tokens;
    if (totalTok > 0) return formatTokens(totalTok);
    if (item.event_count > 0) return `${item.event_count}t`;
    return item.installed ? '—' : 'off';
  };

  return (
    <footer
      aria-label="Usage status bar"
      className="relative z-40 flex h-7 shrink-0 items-center justify-between border-t border-border bg-rail/95 px-2.5 text-[11px] text-muted-foreground select-none"
    >
      {/* Left: Orca-style compact Usage strip */}
      <div className="flex items-center gap-1 min-w-0">
        <Popover open={state.open} onOpenChange={(open) => dispatch({ type: 'set_open', open })}>
          <PopoverTrigger
            className={cn(
              'inline-flex items-center gap-2.5 rounded px-1.5 py-0.5 transition-colors cursor-pointer',
              state.open ? 'bg-accent text-foreground' : 'hover:bg-accent/60 hover:text-foreground',
            )}
          >
            <span className="text-[11px] font-medium text-muted-foreground">
              {state.displayMode === 'left' ? 'Left' : 'Used'}
            </span>
            {visibleInStrip.length === 0 ? (
              <span className="text-[11px] text-muted-foreground/75">No harnesses</span>
            ) : (
              visibleInStrip.map((item) => (
                <span key={item.harness_id} className="inline-flex items-center gap-1 font-mono text-[11px] text-foreground/90">
                  <HarnessGlyph harnessId={item.harness_id} className="h-3 w-3" />
                  <span>{renderCompactMetric(item)}</span>
                </span>
              ))
            )}
          </PopoverTrigger>

          {/* Two-pane Orca-style Usage Popover (right detail pane appears strictly on hover) */}
          <PopoverContent
            side="top"
            sideOffset={12}
            aria-label="Usage across all agents"
            onMouseEnter={cancelHoverClose}
            onMouseLeave={scheduleHoverClose}
            className="flex items-end gap-2.5 overflow-visible rounded-none border-0 bg-transparent shadow-none"
          >
            {/* Left Pane: Usage · all agents */}
            <div className="w-[340px] rounded-xl border border-border bg-panel/98 shadow-2xl backdrop-blur-md overflow-hidden">
              <div className="flex items-center justify-between border-b border-border/70 px-3.5 py-2.5">
                <div className="flex items-center gap-1.5 text-xs">
                  <span className="font-semibold text-foreground">Usage</span>
                  <span className="text-muted-foreground">· all agents</span>
                </div>
                <div className="flex items-center gap-1">
                  {onRefresh && (
                    <button
                      type="button"
                      onClick={() => void refresh()}
                      aria-busy={refreshState === 'running'}
                      aria-label="Refresh usage"
                      className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      <RefreshIcon state={refreshState} className="h-3.5 w-3.5" />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => dispatch({ type: 'toggle_filter' })}
                    aria-label="Usage bar options"
                    className={cn(
                      'rounded p-1 cursor-pointer transition-colors',
                      state.filterOpen
                        ? 'bg-accent text-foreground'
                        : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                    )}
                  >
                    <SlidersHorizontal className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              {state.filterOpen && (
                <div className="border-b border-border/70 bg-background/60 px-3.5 py-2 space-y-2">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="text-muted-foreground">Local log window</span>
                    <div className="inline-flex rounded border border-border bg-panel p-0.5 text-[10px]">
                      <button
                        type="button"
                        onClick={() => onChangeWindow('day')}
                        className={cn(
                          'rounded px-2 py-0.5 cursor-pointer',
                          windowKind === 'day' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                        )}
                      >
                        24h
                      </button>
                      <button
                        type="button"
                        onClick={() => onChangeWindow('month')}
                        className={cn(
                          'rounded px-2 py-0.5 cursor-pointer',
                          windowKind === 'month' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                        )}
                      >
                        30d
                      </button>
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {orderedSummaries.map((s) => {
                      const hidden = state.hiddenHarnesses.includes(s.harness_id);
                      const brand = HARNESS_BRAND[s.harness_id] ?? { label: s.harness_id };
                      return (
                        <button
                          key={s.harness_id}
                          type="button"
                          onClick={() => dispatch({ type: 'toggle_harness_visibility', harnessId: s.harness_id })}
                          className={cn(
                            'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] cursor-pointer transition-colors',
                            hidden
                              ? 'border-border/60 bg-background/40 text-muted-foreground line-through'
                              : 'border-primary/40 bg-primary/10 text-foreground',
                          )}
                        >
                          <HarnessGlyph harnessId={s.harness_id} className="h-2.5 w-2.5" />
                          <span>{brand.label}</span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Agent Rows */}
              <div className="py-1.5">
                {orderedSummaries.length === 0 ? (
                  <div className="px-3.5 py-4 text-xs text-muted-foreground text-center">
                    No local harnesses detected yet.
                  </div>
                ) : (
                  orderedSummaries.map((item) => {
                    const brand = HARNESS_BRAND[item.harness_id] ?? {
                      label: item.harness_id,
                      accent: 'text-foreground',
                      barColor: 'bg-primary',
                      tokenRefCap: 2_000_000,
                    };
                    const selected = activeHarness?.harness_id === item.harness_id;
                    const countdown = formatResetCountdown(item.primary_resets_at);
                    const totalTok = item.input_tokens + item.output_tokens;
                    const hasPct = typeof item.used_percent === 'number';
                    const barPct = hasPct
                      ? Math.min(100, Math.max(0, item.used_percent!))
                      : totalTok > 0
                        ? Math.min(100, Math.max(4, Math.round((totalTok / brand.tokenRefCap) * 100)))
                        : 0;

                    return (
                      <button
                        key={item.harness_id}
                        type="button"
                        onMouseEnter={() => {
                          cancelHoverClose();
                          dispatch({ type: 'select_harness', harnessId: item.harness_id });
                        }}
                        onFocus={() => {
                          cancelHoverClose();
                          dispatch({ type: 'select_harness', harnessId: item.harness_id });
                        }}
                        onClick={() => {
                          cancelHoverClose();
                          dispatch({ type: 'select_harness', harnessId: item.harness_id });
                        }}
                        className={cn(
                          'flex w-full items-center justify-between gap-2 px-3.5 py-2 text-left transition-colors cursor-pointer',
                          selected ? 'bg-accent/80 text-foreground' : 'hover:bg-accent/45 text-foreground/90',
                        )}
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-background/80 border border-border/70">
                            <HarnessGlyph harnessId={item.harness_id} className="h-3.5 w-3.5" />
                          </span>
                          <div className="truncate text-xs">
                            <span className="font-medium text-foreground">
                              {item.harness_id === 'opencode' && item.plan_type
                                ? `${brand.label} ${formatPlanLabel(item.plan_type)}`
                                : brand.label}
                            </span>
                            {item.plan_type && item.harness_id !== 'opencode' && item.harness_id !== 'antigravity' && (
                              <span className="text-muted-foreground"> · {formatPlanLabel(item.plan_type)}</span>
                            )}
                          </div>
                        </div>

                        <div className="flex items-center gap-2 shrink-0">
                          <span className="font-mono text-[10.5px] text-muted-foreground">
                            {countdown
                              ? item.harness_id === 'antigravity' && item.plan_type
                                ? `${countdown} ${formatPlanLabel(item.plan_type)}`
                                : countdown
                              : item.event_count > 0
                                ? `${item.event_count}t`
                                : 'local'}
                          </span>
                          <div className="h-1 w-9 overflow-hidden rounded-full bg-secondary">
                            <div
                              className={cn('h-full rounded-full transition-all', hasPct ? barTone(barPct) : brand.barColor)}
                              style={{ width: `${barPct}%` }}
                            />
                          </div>
                          <span className="w-10 text-right font-mono text-[11px] font-medium text-foreground/90">
                            {renderCompactMetric(item)}
                          </span>
                          <ChevronRight className="h-3.5 w-3.5 text-muted-foreground/70" />
                        </div>
                      </button>
                    );
                  })
                )}
              </div>

              {/* Popover Footer Links */}
              <div
                className="border-t border-border/70 py-1"
                onMouseEnter={() => dispatch({ type: 'select_harness', harnessId: null })}
              >
                <button
                  type="button"
                  onClick={() => {
                    dispatch({ type: 'set_open', open: false });
                    onOpenSettings?.('accounts');
                  }}
                  className="flex w-full items-center justify-between px-3.5 py-2 text-xs text-foreground/90 hover:bg-accent/55 cursor-pointer transition-colors"
                >
                  <span>Usage details & history</span>
                  <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />
                </button>
                <button
                  type="button"
                  onClick={() => {
                    dispatch({ type: 'set_open', open: false });
                    onOpenSettings?.('accounts');
                  }}
                  className="flex w-full items-center justify-between px-3.5 py-2 text-xs text-foreground/90 hover:bg-accent/55 cursor-pointer transition-colors"
                >
                  <span>Manage Accounts...</span>
                  <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />
                </button>
              </div>
            </div>

            {/* Right Flyout Pane: Selected Harness Breakdown (shown strictly on hover) */}
            {activeHarness && (
              <div
                data-testid="usage-detail-flyout"
                onMouseEnter={cancelHoverClose}
                className="w-[330px] rounded-xl border border-border bg-panel/98 shadow-2xl backdrop-blur-md overflow-hidden"
              >
                <div className="flex items-center justify-between border-b border-border/70 px-3.5 py-2.5">
                  <div className="flex items-center gap-2 text-xs font-semibold text-foreground">
                    <HarnessGlyph harnessId={activeHarness.harness_id} className="h-3.5 w-3.5" />
                    <span>
                      {activeHarness.harness_id === 'opencode' && activeHarness.plan_type
                        ? `${HARNESS_BRAND[activeHarness.harness_id]?.label ?? activeHarness.harness_id} ${formatPlanLabel(activeHarness.plan_type)}`
                        : HARNESS_BRAND[activeHarness.harness_id]?.label ?? activeHarness.harness_id}
                    </span>
                  </div>
                  <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground">
                    <span>Updated {formatUpdatedAgo(activeHarness.updated_at)}</span>
                    {onRefresh && (
                      <button
                        type="button"
                        onClick={() => void refresh()}
                        aria-busy={refreshState === 'running'}
                        aria-label="Refresh selected harness usage"
                        className="rounded p-0.5 hover:bg-accent hover:text-foreground cursor-pointer"
                      >
                        <RefreshIcon state={refreshState} className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>

                <div className="p-3">
                  <div className="rounded-lg border border-border/80 bg-background/70 p-3 space-y-3">
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-semibold text-foreground">
                        {activeHarness.plan_type
                          ? `System default · ${formatPlanLabel(activeHarness.plan_type)}`
                          : 'System default'}
                      </span>
                      <button
                        type="button"
                        onClick={() => dispatch({ type: 'toggle_display_mode' })}
                        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                      >
                        <span>{state.displayMode === 'left' ? 'Left' : 'Used'}</span>
                        <ArrowUpDown className="h-3 w-3" />
                      </button>
                    </div>

                    {/* Rolling Windows (5h, Weekly, etc.) */}
                    {activeHarness.windows && activeHarness.windows.length > 0 ? (
                      <div className="space-y-2.5">
                        {activeHarness.windows.map((win) => {
                          const hasWinPct = typeof win.used_percent === 'number';
                          const resetLabel = formatResetCountdown(win.resets_at);
                          const tokTotal = (win.input_tokens ?? 0) + (win.output_tokens ?? 0);
                          const refCap =
                            win.id === '5h' ? 250_000 : HARNESS_BRAND[activeHarness.harness_id]?.tokenRefCap ?? 2_000_000;
                          const pct = hasWinPct
                            ? Math.min(100, Math.max(0, win.used_percent!))
                            : tokTotal > 0
                              ? Math.min(100, Math.max(4, Math.round((tokTotal / refCap) * 100)))
                              : 0;
                          return (
                            <div key={win.id} className="space-y-1">
                              <div className="flex items-center justify-between text-[11px]">
                                <div>
                                  <span className="font-medium text-foreground">{win.label}</span>
                                  <span className="text-muted-foreground">
                                    {resetLabel
                                      ? ` · resets in ${resetLabel}`
                                      : win.event_count
                                        ? ` · ${win.event_count} turns`
                                        : ' · local CLI'}
                                  </span>
                                </div>
                                <span className="font-mono text-[11px] font-medium text-foreground">
                                  {hasWinPct ? formatPercentDisplay(win.used_percent!) : formatTokens(tokTotal)}
                                </span>
                              </div>
                              <div className="h-1.5 w-full overflow-hidden rounded-full bg-secondary">
                                <div
                                  className={cn(
                                    'h-full rounded-full transition-all',
                                    hasWinPct
                                      ? barTone(pct)
                                      : HARNESS_BRAND[activeHarness.harness_id]?.barColor ?? 'bg-primary',
                                  )}
                                  style={{ width: `${pct}%` }}
                                />
                              </div>
                              {(tokTotal > 0 || (win.cache_tokens ?? 0) > 0) && (
                                <div className="flex items-center justify-between font-mono text-[10px] text-muted-foreground/80">
                                  <span>
                                    in {formatTokens(win.input_tokens ?? 0)} · out {formatTokens(win.output_tokens ?? 0)}
                                  </span>
                                  {(win.cache_tokens ?? 0) > 0 && (
                                    <span>cache {formatTokens(win.cache_tokens ?? 0)}</span>
                                  )}
                                </div>
                              )}
                            </div>
                          );
                        })}
                      </div>
                    ) : (
                      <div className="rounded-md border border-border/60 bg-panel/60 px-2.5 py-2 text-[11px] text-muted-foreground">
                        Installed locally. Run turns through Conduit or connect a provider account for live quota %.
                      </div>
                    )}

                    {/* Extra Usage Credits (Claude Max overage spend) */}
                    {activeHarness.extra_usage?.enabled && (
                      <div className="space-y-1 pt-1 border-t border-border/60">
                        <div className="text-[11px] font-medium text-foreground">Usage credits</div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-secondary">
                          <div
                            className={cn(
                              'h-full rounded-full transition-all',
                              barTone(activeHarness.extra_usage.used_percent ?? 0),
                            )}
                            style={{
                              width: `${Math.min(100, Math.max(0, activeHarness.extra_usage.used_percent ?? 0))}%`,
                            }}
                          />
                        </div>
                        <div className="flex items-center justify-between font-mono text-[10.5px] text-muted-foreground">
                          <span>
                            ${activeHarness.extra_usage.spent.toFixed(2)}
                            {typeof activeHarness.extra_usage.spend_limit === 'number'
                              ? ` / $${activeHarness.extra_usage.spend_limit.toFixed(2)}`
                              : ''}
                          </span>
                          {typeof activeHarness.extra_usage.used_percent === 'number' && (
                            <span>{Math.round(activeHarness.extra_usage.used_percent)}% used</span>
                          )}
                        </div>
                      </div>
                    )}

                    {/* Credits Balance (Codex credits) */}
                    {typeof activeHarness.credits_balance === 'number' && (
                      <div className="space-y-0.5 pt-1 border-t border-border/60">
                        <div className="text-[11px] font-medium text-foreground">Credits</div>
                        <div className="font-mono text-[11px] text-muted-foreground">
                          {Math.round(activeHarness.credits_balance)} credits available
                        </div>
                      </div>
                    )}

                    {/* Summary Totals for Selected Window */}
                    {(activeHarness.event_count > 0 || activeHarness.cost_micro_usd > 0) && (
                      <div className="flex items-center justify-between pt-1.5 border-t border-border/60 font-mono text-[10px] text-muted-foreground">
                        <span>
                          {windowKind === 'month' ? '30d' : '24h'}: {activeHarness.event_count} turns ·{' '}
                          {formatTokens(activeHarness.input_tokens + activeHarness.output_tokens)} tok
                        </span>
                        {activeHarness.cost_micro_usd > 0 && (
                          <span>{formatCostUSD(activeHarness.cost_micro_usd)}</span>
                        )}
                      </div>
                    )}

                    {typeof activeHarness.used_percent !== 'number' && (
                      <div className="text-[10.5px] text-muted-foreground/80 leading-relaxed">
                        {activeHarness.live_problem
                          ? LIVE_PROBLEM_TEXT[activeHarness.live_problem]
                          : 'Showing local CLI telemetry. Connect your provider account in Settings for live subscription %.'}
                      </div>
                    )}
                  </div>
                </div>

                <div className="border-t border-border/70">
                  <button
                    type="button"
                    onClick={() => {
                      dispatch({ type: 'set_open', open: false });
                      onOpenSettings?.('accounts');
                    }}
                    className="flex w-full items-center gap-2 px-3.5 py-2.5 text-xs text-muted-foreground hover:bg-accent/55 hover:text-foreground cursor-pointer transition-colors"
                  >
                    <KeyRound className="h-3.5 w-3.5" />
                    <span>Manage provider accounts & quotas...</span>
                  </button>
                </div>
              </div>
            )}
          </PopoverContent>
        </Popover>

        {onRefresh && (
          <button
            type="button"
            onClick={() => void refresh()}
            aria-busy={refreshState === 'running'}
            title="Refresh harness usage"
            aria-label="Refresh harness usage"
            className="rounded p-1 text-muted-foreground hover:bg-accent/60 hover:text-foreground cursor-pointer transition-colors"
          >
            <RefreshIcon state={refreshState} className="h-3 w-3" />
          </button>
        )}
      </div>

      {/* Right: Branch, resource monitor slot, live daemon state & quick Settings trigger */}
      <div className="flex items-center gap-2.5 shrink-0">
        {activeBranch && (
          <span className="hidden md:inline-flex items-center gap-1 font-mono text-[10.5px] text-muted-foreground">
            <GitBranch className="h-3 w-3 text-sky-400" />
            <span className="max-w-[160px] truncate">{activeBranch}</span>
          </span>
        )}
        {rightSlot}
        <span className="inline-flex items-center gap-1.5 font-mono text-[10.5px]">
          <span
            className={cn(
              'h-1.5 w-1.5 rounded-full',
              wsState === 'connected' && 'bg-emerald-400',
              wsState === 'reconnecting' && 'bg-amber-400 animate-pulse',
              wsState === 'connecting' && 'bg-sky-400 animate-pulse',
              wsState === 'disconnected' && 'bg-rose-500',
            )}
          />
          <span className="text-muted-foreground">
            {wsState === 'connected' ? `Daemon #${wsCursor}` : wsState}
          </span>
        </span>
        {onOpenSettings && (
          <button
            type="button"
            onClick={() => onOpenSettings('general')}
            title="Settings (⌘,)"
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:bg-accent/60 hover:text-foreground cursor-pointer transition-colors"
          >
            <Settings className="h-3 w-3" />
            <span className="hidden sm:inline font-mono text-[10px]">⌘,</span>
          </button>
        )}
      </div>
    </footer>
  );
}
