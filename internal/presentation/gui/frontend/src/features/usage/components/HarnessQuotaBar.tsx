import { Activity, RefreshCw } from 'lucide-react';
import { Progress } from '@/shared/ui/primitives';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { cn, formatCostUSD, formatTokens } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import type { HarnessQuotaViewDTO, Locale } from '@/shared/api/types';

export interface HarnessQuotaBarProps {
  quota: HarnessQuotaViewDTO | null;
  windowKind: 'day' | 'month';
  onChangeWindow: (window: 'day' | 'month') => void;
  onRefresh?: () => void;
  locale: Locale;
}

const HARNESS_META: Record<string, { label: string; tokenCap: number; barColor: string; dot: string }> = {
  claude: { label: 'Claude', tokenCap: 250_000, barColor: 'bg-violet-400', dot: 'bg-violet-400' },
  codex: { label: 'Codex', tokenCap: 250_000, barColor: 'bg-emerald-400', dot: 'bg-emerald-400' },
  opencode: { label: 'OpenCode', tokenCap: 150_000, barColor: 'bg-sky-400', dot: 'bg-sky-400' },
  antigravity: { label: 'Antigravity', tokenCap: 200_000, barColor: 'bg-amber-400', dot: 'bg-amber-400' },
};

export function HarnessQuotaBar({
  quota,
  windowKind,
  onChangeWindow,
  onRefresh,
  locale,
}: HarnessQuotaBarProps) {
  const summaries = quota?.summaries ?? [];
  const totalCost = summaries.reduce((acc, s) => acc + s.cost_micro_usd, 0);

  return (
    <div className="border-t border-border bg-rail/70 px-2.5 py-2 space-y-1.5">
      <div className="flex items-center justify-between gap-1">
        <div className="flex items-center gap-1.5 text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
          <Activity className="h-3 w-3 text-violet-400" />
          <span>{t(locale, 'sidebar.quota')}</span>
        </div>
        <div className="flex items-center gap-1">
          <div className="inline-flex rounded border border-border bg-background/70 p-0.5 text-[10px]">
            <button
              type="button"
              onClick={() => onChangeWindow('day')}
              className={cn(
                'rounded px-1.5 py-0.5 cursor-pointer transition-colors',
                windowKind === 'day' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              24h
            </button>
            <button
              type="button"
              onClick={() => onChangeWindow('month')}
              className={cn(
                'rounded px-1.5 py-0.5 cursor-pointer transition-colors',
                windowKind === 'month' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              30d
            </button>
          </div>
          {onRefresh && (
            <button
              type="button"
              onClick={onRefresh}
              className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              aria-label="Refresh quota"
            >
              <RefreshCw className="h-3 w-3" />
            </button>
          )}
        </div>
      </div>

      {summaries.length === 0 ? (
        <div className="text-[11px] text-muted-foreground/70 py-1">No harness telemetry in window</div>
      ) : (
        <div className="space-y-1.5">
          {summaries.map((item) => {
            const meta = HARNESS_META[item.harness_id] ?? {
              label: item.harness_id,
              tokenCap: 200_000,
              barColor: 'bg-primary',
              dot: 'bg-primary',
            };
            const cap = windowKind === 'month' ? meta.tokenCap * 20 : meta.tokenCap;
            const totalTok = item.input_tokens + item.output_tokens;
            const hasRateLimit = typeof item.used_percent === 'number';
            const pct = hasRateLimit
              ? Math.min(100, Math.max(0, Math.round(item.used_percent!)))
              : Math.min(100, Math.round((totalTok / cap) * 100));
            const rightLabel = hasRateLimit
              ? `${Math.round(item.used_percent!)}%${item.plan_type ? ` · ${item.plan_type}` : ''}`
              : item.cost_micro_usd > 0
                ? `${formatTokens(totalTok)} · ${formatCostUSD(item.cost_micro_usd)}`
                : `${formatTokens(totalTok)} tok`;
            return (
              <Tooltip key={item.harness_id}>
                <TooltipTrigger asChild>
                  <div className="space-y-0.5 cursor-default">
                    <div className="flex items-center justify-between text-[11px]">
                      <span className="flex items-center gap-1.5 text-foreground/90 font-medium">
                        <span className={cn('h-1.5 w-1.5 rounded-full', meta.dot)} />
                        {meta.label}
                      </span>
                      <span className="font-mono text-[10px] text-muted-foreground">{rightLabel}</span>
                    </div>
                    <Progress value={pct} className="h-1" indicatorClassName={meta.barColor} />
                  </div>
                </TooltipTrigger>
                <TooltipContent side="right" className="font-mono text-[10px] space-y-0.5">
                  <div>
                    {meta.label}: {item.event_count} turns ({item.source === 'local_cli' ? 'local CLI' : 'conduit'})
                  </div>
                  <div>
                    in {formatTokens(item.input_tokens)} / out {formatTokens(item.output_tokens)}
                  </div>
                  <div>cache read {formatTokens(item.cache_read_tokens)}</div>
                  {typeof item.credits_balance === 'number' && (
                    <div>credits balance: ${item.credits_balance.toFixed(2)}</div>
                  )}
                </TooltipContent>
              </Tooltip>
            );
          })}
          <div className="flex items-center justify-between pt-0.5 text-[10px] text-muted-foreground/80 font-mono">
            <span>Total ({windowKind})</span>
            <span>{formatCostUSD(totalCost)}</span>
          </div>
        </div>
      )}
    </div>
  );
}
