import { useState } from 'react';
import { Bell, Check, CheckCheck, ChevronDown, ShieldAlert, ShieldCheck, Trash2, X } from 'lucide-react';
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
import { formatApprovalArgsForDisplay } from '@/shared/lib/format-approval-args';
import { suggestAutoApproveRulesForCard } from '@/shared/lib/autoApprovePresets';
import { formatRelativeTime } from '@/shared/lib/utils';
import { approvalLabel, isHarnessPermission } from '@/shared/lib/approvals';
import { t } from '@/shared/lib/i18n';
import type { ApprovalCardDTO, AutoApproveRuleDTO, Locale, NotificationDTO } from '@/shared/api/types';

export interface NotificationsViewProps {
  approvals: ApprovalCardDTO[];
  notifications: NotificationDTO[];
  onApproveCard: (id: string) => void;
  onDismissCard: (id: string) => void;
  onAlwaysAllowCard?: (card: ApprovalCardDTO, rule: AutoApproveRuleDTO) => void | Promise<unknown>;
  onMarkRead: (id: string) => void;
  onDismissNotification: (id: string) => void;
  onMarkAllRead?: () => void;
  onClearAllNotifications?: () => void;
  locale: Locale;
}

export function NotificationsView({
  approvals,
  notifications,
  onApproveCard,
  onDismissCard,
  onAlwaysAllowCard,
  onMarkRead,
  onDismissNotification,
  onMarkAllRead,
  onClearAllNotifications,
  locale,
}: NotificationsViewProps) {
  const [expandedNotifIds, setExpandedNotifIds] = useState<Record<string, boolean>>({});
  const pending = approvals.filter((a) => a.status === 'pending');
  const resolved = approvals.filter((a) => a.status !== 'pending');
  const unreadNotifications = notifications.filter((n) => !n.read_at);

  const handleMarkAllRead = () => {
    if (unreadNotifications.length === 0) return;
    if (onMarkAllRead) {
      onMarkAllRead();
      return;
    }
    for (const n of unreadNotifications) {
      onMarkRead(n.id);
    }
  };

  const handleClearAll = () => {
    if (notifications.length === 0) return;
    if (onClearAllNotifications) {
      onClearAllNotifications();
      return;
    }
    for (const n of notifications) {
      onDismissNotification(n.id);
    }
  };

  return (
    <div className="flex h-full flex-col bg-background overflow-y-auto">
      <div className="border-b border-border bg-panel/50 px-3.5 py-3 sm:px-5 flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-foreground">{t(locale, 'rail.notifications')}</h1>
          <p className="text-[11px] text-muted-foreground">
            Durable hash-bound 1-click approvals & live daemon inbox
          </p>
        </div>
        <Badge variant={pending.length > 0 ? 'warning' : 'success'} className="shrink-0">
          {pending.length} pending approvals
        </Badge>
      </div>

      <div className="p-3.5 sm:p-5 max-w-4xl space-y-6">
        {/* Pending Approvals */}
        <section className="space-y-2.5">
          <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            <ShieldAlert className="h-3.5 w-3.5 text-amber-400" />
            <span>Action Required ({pending.length})</span>
          </div>
          {pending.length === 0 ? (
            <div className="rounded-lg border border-border/70 bg-card/50 p-4 text-xs text-muted-foreground">
              No pending approval cards.
            </div>
          ) : (
            pending.map((card) => (
              <div
                key={card.id}
                className="rounded-lg border border-amber-500/35 bg-amber-500/[0.06] p-3.5 space-y-2"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Badge variant="warning" className="font-mono">
                      {approvalLabel(card)}
                    </Badge>
                    <span className="font-mono text-[11px] text-violet-300">@{card.bot_id}</span>
                  </div>
                  <span className="text-[10.5px] text-muted-foreground">
                    {formatRelativeTime(card.created_at)}
                  </span>
                </div>
                <div className="text-xs font-medium text-foreground">{card.summary}</div>
                {card.agent_rationale && (
                  <p className="text-[11.5px] text-muted-foreground">{card.agent_rationale}</p>
                )}
                {!isHarnessPermission(card) && (
                  <pre className="max-h-48 overflow-auto rounded border border-border/60 bg-background/70 px-2.5 py-1.5 font-mono text-[10.5px] text-muted-foreground whitespace-pre-wrap [overflow-wrap:anywhere]">
                    {formatApprovalArgsForDisplay(card.canonical_args_json)}
                  </pre>
                )}
                <div className="flex flex-wrap items-center gap-2 pt-1">
                  <Button
                    size="sm"
                    variant="success"
                    onClick={() => onApproveCard(card.id)}
                    className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                  >
                    <Check className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                    <span>{t(locale, 'action.approve')}</span>
                  </Button>
                  {onAlwaysAllowCard &&
                    (() => {
                      const opts = suggestAutoApproveRulesForCard(card);
                      if (opts.length === 0) return null;
                      return (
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
                            {opts.map((opt) => (
                              <DropdownMenuItem
                                key={`${opt.rule.kind}-${opt.rule.bot_id ?? ''}-${opt.rule.pattern}`}
                                onSelect={() => void onAlwaysAllowCard(card, opt.rule)}
                                className="font-mono text-[11px]"
                              >
                                {opt.label}
                              </DropdownMenuItem>
                            ))}
                          </DropdownMenuContent>
                        </DropdownMenu>
                      );
                    })()}
                  <Button
                    size="sm"
                    variant="destructive"
                    onClick={() => onDismissCard(card.id)}
                    className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                  >
                    <X className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                    <span>{t(locale, 'action.dismiss')}</span>
                  </Button>
                </div>
              </div>
            ))
          )}
        </section>

        {/* Notifications Feed */}
        <section className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              <Bell className="h-3.5 w-3.5 text-violet-400" />
              <span>Notifications ({notifications.length})</span>
            </div>
            {notifications.length > 0 && (
              <div className="flex items-center gap-1.5">
                {unreadNotifications.length > 0 && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6.5 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                    onClick={handleMarkAllRead}
                  >
                    <CheckCheck className="h-3.5 w-3.5" />
                    <span>Mark all as read</span>
                  </Button>
                )}
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6.5 gap-1 px-2 text-[11px] text-muted-foreground hover:text-rose-300"
                  onClick={handleClearAll}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>Clear all</span>
                </Button>
              </div>
            )}
          </div>
          <div className="space-y-1.5">
            {notifications.length === 0 ? (
              <div className="rounded-lg border border-border/70 bg-card/50 p-4 text-xs text-muted-foreground">
                You're all caught up — no notifications yet.
              </div>
            ) : (
              notifications.map((n) => {
                const isExpanded = Boolean(expandedNotifIds[n.id]);
                const isLongBody = (n.body?.length ?? 0) > 180 || (n.title?.length ?? 0) > 120;
                return (
                  <div
                    key={n.id}
                    className="flex items-start justify-between gap-3 rounded-lg border border-border/70 bg-card/80 p-2.5"
                  >
                    <div className="space-y-1 min-w-0 flex-1">
                      <div className="flex items-center gap-2 min-w-0">
                        {!n.read_at && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-primary" />}
                        <span
                          title={n.title}
                          className="min-w-0 truncate text-xs font-medium text-foreground"
                        >
                          {n.title}
                        </span>
                        <Badge
                          className="shrink-0"
                          variant={
                            n.severity === 'action_required'
                              ? 'warning'
                              : n.severity === 'warning'
                                ? 'destructive'
                                : 'info'
                          }
                        >
                          {n.severity}
                        </Badge>
                      </div>
                      {n.body && (
                        <p
                          className={
                            isExpanded
                              ? 'text-[11px] text-muted-foreground whitespace-pre-wrap [overflow-wrap:anywhere]'
                              : 'text-[11px] text-muted-foreground line-clamp-2 [overflow-wrap:anywhere]'
                          }
                        >
                          {n.body}
                        </p>
                      )}
                      {isLongBody && (
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedNotifIds((prev) => ({ ...prev, [n.id]: !prev[n.id] }))
                          }
                          className="text-[10.5px] font-medium text-sky-300 hover:underline cursor-pointer"
                        >
                          {isExpanded ? 'Show less' : 'Show more'}
                        </button>
                      )}
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      {!n.read_at && (
                        <Button size="icon-sm" variant="ghost" onClick={() => onMarkRead(n.id)} title="Mark read">
                          <CheckCheck className="h-3.5 w-3.5" />
                        </Button>
                      )}
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        onClick={() => onDismissNotification(n.id)}
                        title="Dismiss"
                      >
                        <X className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </section>

        {/* Resolved Approvals History */}
        {resolved.length > 0 && (
          <section className="space-y-2">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              Recent Decisions ({resolved.length})
            </div>
            <div className="space-y-1.5">
              {resolved.map((card) => (
                <div
                  key={card.id}
                  className="flex items-center justify-between gap-2 rounded-md border border-border/60 bg-card/40 px-3 py-2 text-xs"
                >
                  <div className="min-w-0 truncate">
                    <span className="font-mono text-[11px] text-muted-foreground mr-2">{approvalLabel(card)}</span>
                    <span className="text-foreground/85">{card.summary}</span>
                  </div>
                  <Badge variant={card.status === 'executed' ? 'success' : 'secondary'}>{card.status}</Badge>
                </div>
              ))}
            </div>
          </section>
        )}
      </div>
    </div>
  );
}
