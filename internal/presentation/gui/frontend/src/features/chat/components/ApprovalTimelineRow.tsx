import { useMemo, useState } from 'react';
import {
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  ShieldAlert,
  ShieldCheck,
  X,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { approvalLabel, isHarnessPermission } from '@/shared/lib/approvals';
import { suggestAutoApproveRulesForCard } from '@/shared/lib/autoApprovePresets';
import { formatApprovalArgsForDisplay } from '@/shared/lib/format-approval-args';
import { t } from '@/shared/lib/i18n';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import type { ApprovalCardDTO, AutoApproveRuleDTO, Locale } from '@/shared/api/types';
import type { MergedApprovalEntry } from '../lib/approvalTimeline';

export interface ApprovalTimelineRowProps {
  entry: MergedApprovalEntry;
  locale: Locale;
  onApprove?: (approvalId: string) => void;
  onDismiss?: (approvalId: string) => void;
  onAlwaysAllow?: (card: ApprovalCardDTO, rule: AutoApproveRuleDTO) => void | Promise<unknown>;
}

const PENDING_SUMMARY_TRUNCATE_LEN = 220;

export function ApprovalTimelineRow({
  entry,
  locale,
  onApprove,
  onDismiss,
  onAlwaysAllow,
}: ApprovalTimelineRowProps) {
  const [expanded, setExpanded] = useState(false);

  const isPending = entry.state === 'pending';
  const isApproved = entry.state === 'approved' || entry.state === 'auto_approved';
  const isDenied = entry.state === 'dismissed' || entry.state === 'failed' || entry.state === 'expired';

  const card = entry.card;
  const canAct = Boolean(isPending && card && card.status === 'pending' && (onApprove || onDismiss));
  const autoAllowOptions = useMemo(
    () => (canAct && card && onAlwaysAllow ? suggestAutoApproveRulesForCard(card) : []),
    [canAct, card, onAlwaysAllow],
  );

  // Pending approval card (Yellow/Amber): compact summary + Approve / Dismiss actions in ONE card.
  if (isPending) {
    const isLongSummary = entry.summary.length > PENDING_SUMMARY_TRUNCATE_LEN;
    const shownSummary =
      isLongSummary && !expanded
        ? `${entry.summary.slice(0, PENDING_SUMMARY_TRUNCATE_LEN).trimEnd()}…`
        : entry.summary;

    return (
      <div className="flex justify-center py-0.5">
        <div className="w-full max-w-2xl rounded-lg border border-amber-500/40 bg-amber-500/[0.07] px-3 py-2.5 space-y-2 shadow-sm">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 min-w-0">
              <ShieldAlert className="h-3.5 w-3.5 shrink-0 text-amber-400" />
              <span className="text-xs font-semibold text-amber-100">Approval Required</span>
              {card ? (
                <Badge variant="warning" className="font-mono text-[9.5px] py-0">
                  {approvalLabel(card)}
                </Badge>
              ) : (
                <Badge variant="warning" className="font-mono text-[9.5px] py-0">
                  {entry.stateLabel}
                </Badge>
              )}
            </div>
            <div className="flex items-center gap-2 shrink-0 text-[10px] text-muted-foreground">
              {entry.botId && <span className="font-mono">@{entry.botId}</span>}
              <span>{formatRelativeTime(entry.createdAt)}</span>
            </div>
          </div>

          <div className="space-y-1">
            <p className="font-mono text-[11px] leading-relaxed text-foreground/95 whitespace-pre-wrap [overflow-wrap:anywhere]">
              {shownSummary}
            </p>
            {isLongSummary && (
              <button
                type="button"
                onClick={() => setExpanded((prev) => !prev)}
                className="text-[10.5px] font-medium text-amber-300 hover:underline cursor-pointer"
              >
                {expanded ? 'Hide full command' : 'Show full command'}
              </button>
            )}
          </div>

          {card && !isHarnessPermission(card) && card.canonical_args_json && (
            <pre className="max-h-40 overflow-auto rounded border border-border/60 bg-background/70 px-2.5 py-1.5 font-mono text-[10.5px] text-foreground/85 whitespace-pre-wrap [overflow-wrap:anywhere]">
              {formatApprovalArgsForDisplay(card.canonical_args_json)}
            </pre>
          )}

          {entry.rationale && (
            <p className="text-[11px] text-muted-foreground [overflow-wrap:anywhere]">{entry.rationale}</p>
          )}

          {canAct && card && (
            <div className="flex flex-wrap items-center gap-2 pt-0.5">
              {onApprove && (
                <Button
                  size="sm"
                  variant="success"
                  className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                  onClick={() => onApprove(card.id)}
                >
                  <Check className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                  <span>{t(locale, 'action.approve')}</span>
                </Button>
              )}
              {onAlwaysAllow && autoAllowOptions.length > 0 && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-11 text-xs sm:h-7 gap-1 border-emerald-500/40 text-emerald-200 hover:bg-emerald-500/15"
                    >
                      <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" />
                      <span>Always allow</span>
                      <ChevronDown className="h-3 w-3 opacity-75" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" className="min-w-[260px]">
                    <DropdownMenuLabel>Save rule &amp; approve</DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    {autoAllowOptions.map((opt) => (
                      <DropdownMenuItem
                        key={`${opt.rule.kind}-${opt.rule.bot_id ?? ''}-${opt.rule.pattern}`}
                        onSelect={() => void onAlwaysAllow(card, opt.rule)}
                        className="font-mono text-[11px]"
                      >
                        {opt.label}
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
              {onDismiss && (
                <Button
                  size="sm"
                  variant="destructive"
                  className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                  onClick={() => onDismiss(card.id)}
                >
                  <X className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                  <span>{t(locale, 'action.dismiss')}</span>
                </Button>
              )}
              <span className="hidden sm:inline ml-auto font-mono text-[9.5px] text-muted-foreground/70">
                {card.binding_hash.slice(0, 16)}
              </span>
            </div>
          )}
        </div>
      </div>
    );
  }

  // Resolved approval row: compact 1-line color-coded pill (Green = Approved, Red = Dismissed/Failed/Expired),
  // expandable on click to view full command / arguments / rationale.
  const hasDetails = Boolean(
    entry.summary.length > entry.shortSummary.length ||
      entry.rationale ||
      entry.argumentsText ||
      entry.resolutionNote ||
      (card && !isHarnessPermission(card) && card.canonical_args_json),
  );

  const toneClasses = isApproved
    ? 'border-emerald-500/35 bg-emerald-500/[0.06] text-emerald-100'
    : isDenied
      ? 'border-rose-500/35 bg-rose-500/[0.06] text-rose-100'
      : 'border-amber-500/35 bg-amber-500/[0.06] text-amber-100';

  const statusIcon = isApproved ? (
    <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
  ) : entry.state === 'expired' ? (
    <Clock className="h-3.5 w-3.5 shrink-0 text-rose-400" />
  ) : (
    <XCircle className="h-3.5 w-3.5 shrink-0 text-rose-400" />
  );

  const badgeClass = isApproved
    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
    : 'border-rose-500/40 bg-rose-500/15 text-rose-300';

  return (
    <div className="flex justify-center py-0.5">
      <div className={cn('w-full max-w-2xl rounded-lg border transition-colors', toneClasses)}>
        <button
          type="button"
          onClick={() => hasDetails && setExpanded((prev) => !prev)}
          aria-expanded={hasDetails ? expanded : undefined}
          className={cn(
            'w-full flex items-center gap-2 px-2.5 py-1.5 text-left text-[11px]',
            hasDetails ? 'cursor-pointer hover:bg-white/[0.03]' : 'cursor-default',
          )}
        >
          {statusIcon}
          <Badge variant="outline" className={cn('shrink-0 px-1.5 py-0 text-[9.5px] font-medium', badgeClass)}>
            {entry.stateLabel}
          </Badge>
          {entry.botId && (
            <span className="shrink-0 font-mono text-[10px] text-muted-foreground">@{entry.botId}</span>
          )}
          <span className="min-w-0 flex-1 truncate font-mono text-[10.5px] text-foreground/90">
            {entry.shortSummary}
          </span>
          <span className="shrink-0 text-[10px] text-muted-foreground/75">
            {formatRelativeTime(entry.resolvedAt || entry.createdAt)}
          </span>
          {hasDetails && (
            <span className="shrink-0 text-muted-foreground/80">
              {expanded ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
            </span>
          )}
        </button>

        {expanded && hasDetails && (
          <div className="border-t border-border/50 px-3 py-2 space-y-1.5 text-[10.5px] bg-background/40 rounded-b-lg">
            {entry.summary && (
              <pre className="max-h-56 overflow-auto rounded bg-black/25 px-2 py-1.5 font-mono text-[10.5px] leading-relaxed text-foreground/90 whitespace-pre-wrap [overflow-wrap:anywhere]">
                {entry.summary}
              </pre>
            )}
            {card && !isHarnessPermission(card) && card.canonical_args_json ? (
              <pre className="max-h-48 overflow-auto rounded bg-black/25 px-2 py-1.5 font-mono text-[10px] text-foreground/80 whitespace-pre-wrap [overflow-wrap:anywhere]">
                {formatApprovalArgsForDisplay(card.canonical_args_json)}
              </pre>
            ) : entry.argumentsText ? (
              <pre className="max-h-48 overflow-auto rounded bg-black/25 px-2 py-1.5 font-mono text-[10px] text-foreground/80 whitespace-pre-wrap [overflow-wrap:anywhere]">
                {entry.argumentsText}
              </pre>
            ) : null}
            {entry.rationale && (
              <div className="text-muted-foreground [overflow-wrap:anywhere]">
                <span className="font-medium text-foreground/75">Reason: </span>
                {entry.rationale}
              </div>
            )}
            {entry.resolutionNote && (
              <div className="text-muted-foreground/90 [overflow-wrap:anywhere]">{entry.resolutionNote}</div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
