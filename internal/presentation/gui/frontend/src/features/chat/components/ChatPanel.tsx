import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  AlertCircle,
  Check,
  ChevronDown,
  ChevronRight,
  Globe,
  Loader2,
  Lock,
  Pause,
  PenLine,
  Play,
  ShieldCheck,
  Sparkles,
  Users,
  Wrench,
  X,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { HintTooltip } from '@/shared/ui/tooltip';
import { Composer, type PendingAttachment } from './Composer';
import { ActivityTraceGroup } from './ActivityTraceGroup';
import { AttachmentList } from './AttachmentList';
import { ChatMarkdown } from './ChatMarkdown';
import { ChatMembersPopover } from './ChatMembersPopover';
import { hasVisualDirective } from '../lib/visualShell';
import { splitBrowserContext } from '../lib/parseBrowserContext';
import type { ActiveBotTurn } from '../hooks/useBotTurnActivity';
import type { DaemonTransport } from '@/shared/api/http';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import {
  isBotEnabledForProject,
  type ApprovalCardDTO,
  type BotGroupDTO,
  type ChatMessageDTO,
  type EffectiveBotProfile,
  type Locale,
  type SlashCommandItem,
  type ThreadSettingsDTO,
  type UpdateThreadSettingsPayload,
} from '@/shared/api/types';

export interface ChatPanelProps {
  mode: 'group' | 'thread_dm' | 'global_home';
  projectId?: string;
  projectName?: string;
  activeDMBotId?: string;
  onSelectMode?: (mode: 'group' | 'thread_dm', botId?: string) => void;
  messages: ChatMessageDTO[];
  hasMoreMessages?: boolean;
  loadingOlderMessages?: boolean;
  onLoadOlderMessages?: () => void;
  approvals?: ApprovalCardDTO[];
  bots: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  slashCommands: SlashCommandItem[];
  threadSettings?: ThreadSettingsDTO | null;
  onUpdateThreadSettings?: (payload: UpdateThreadSettingsPayload) => void | Promise<unknown>;
  onToggleBotInProject?: (bot: EffectiveBotProfile, projectId: string, include: boolean) => void | Promise<unknown>;
  pendingAttachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSendMessage: (content: string) => void;
  onPauseThread?: () => void;
  onResumeThread?: () => void;
  onApproveCard?: (approvalId: string) => void;
  onDismissCard?: (approvalId: string) => void;
  activeBots?: ActiveBotTurn[];
  transport?: DaemonTransport | null;
  errorBanner?: string | null;
  onDismissError?: () => void;
  sending?: boolean;
  locale: Locale;
}

const BOT_ACCENTS: Record<string, string> = {
  assistant: 'bg-violet-500/20 text-violet-200',
  backend: 'bg-sky-500/20 text-sky-200',
  frontend: 'bg-fuchsia-500/20 text-fuchsia-200',
  reviewer: 'bg-emerald-500/20 text-emerald-200',
};

type TimelineRow =
  | { kind: 'message'; key: string; msg: ChatMessageDTO }
  | { kind: 'approval'; key: string; card: ApprovalCardDTO }
  | { kind: 'bot_activity'; key: string; turn: ActiveBotTurn };

export function ChatPanel({
  mode,
  projectId,
  projectName,
  activeDMBotId,
  onSelectMode,
  messages,
  hasMoreMessages = false,
  loadingOlderMessages = false,
  onLoadOlderMessages,
  approvals = [],
  bots,
  groups = [],
  slashCommands,
  threadSettings,
  onUpdateThreadSettings,
  onToggleBotInProject,
  pendingAttachments = [],
  onAttachFile,
  onRemoveAttachment,
  onSendMessage,
  onPauseThread,
  onResumeThread,
  onApproveCard,
  onDismissCard,
  activeBots = [],
  transport = null,
  errorBanner = null,
  onDismissError,
  sending = false,
  locale,
}: ChatPanelProps) {
  const [expandedBlocks, setExpandedBlocks] = useState<Record<string, boolean>>({});
  const [dmMenuOpen, setDmMenuOpen] = useState(false);
  const dmMenuRef = useRef<HTMLDivElement>(null);
  const [nowTick, setNowTick] = useState(() => Date.now());
  const scrollRef = useRef<HTMLDivElement>(null);
  const stickToBottomRef = useRef(true);
  const prependAnchorRef = useRef<{ prevScrollHeight: number; prevScrollTop: number } | null>(null);
  const prevFirstIdRef = useRef<string | undefined>(undefined);
  const prevLastIdRef = useRef<string | undefined>(undefined);

  const botById = useMemo(() => Object.fromEntries(bots.map((b) => [b.id, b])), [bots]);
  const projectVisibleBots = useMemo(
    () => (mode === 'global_home' ? bots : bots.filter((b) => isBotEnabledForProject(b, projectId))),
    [bots, mode, projectId],
  );
  const isPaused = threadSettings?.paused ?? false;

  const pendingApprovals = useMemo(
    () => approvals.filter((a) => a.status === 'pending'),
    [approvals],
  );

  // Tick every second while any bot is active so the live activity bubble shows elapsed time.
  useEffect(() => {
    if (activeBots.length === 0) return;
    setNowTick(Date.now());
    const id = window.setInterval(() => setNowTick(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [activeBots.length]);

  const rows = useMemo<TimelineRow[]>(() => {
    const out: TimelineRow[] = messages.map((msg) => ({
      kind: 'message',
      key: `msg:${msg.id}`,
      msg,
    }));
    for (const card of pendingApprovals) {
      out.push({ kind: 'approval', key: `apr:${card.id}`, card });
    }
    for (const turn of activeBots) {
      // Defensive guard: hide stale activity bubble if a reply from this bot
      // already arrived after turn.startedAt.
      const alreadyReplied = messages.some(
        (m) =>
          m.author_kind === 'bot' &&
          m.author_id === turn.botId &&
          Date.parse(m.created_at) >= turn.startedAt - 2000,
      );
      if (!alreadyReplied) {
        out.push({ kind: 'bot_activity', key: `act:${turn.botId}`, turn });
      }
    }
    return out;
  }, [messages, pendingApprovals, activeBots]);

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 88,
    overscan: 8,
    initialRect: { width: 800, height: 600 },
    getItemKey: (index) => rows[index]?.key ?? index,
  });

  const toggleBlock = useCallback((key: string) => {
    setExpandedBlocks((prev) => ({ ...prev, [key]: !prev[key] }));
  }, []);

  const triggerLoadOlder = useCallback(() => {
    if (!hasMoreMessages || loadingOlderMessages || !onLoadOlderMessages) return;
    const scroller = scrollRef.current;
    if (scroller) {
      prependAnchorRef.current = {
        prevScrollHeight: scroller.scrollHeight,
        prevScrollTop: scroller.scrollTop,
      };
    }
    onLoadOlderMessages();
  }, [hasMoreMessages, loadingOlderMessages, onLoadOlderMessages]);

  const handleScroll = useCallback(() => {
    const scroller = scrollRef.current;
    if (!scroller) return;
    const distanceFromBottom = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight;
    stickToBottomRef.current = distanceFromBottom < 120;
    if (scroller.scrollTop < 80 && hasMoreMessages && !loadingOlderMessages && onLoadOlderMessages) {
      triggerLoadOlder();
    }
  }, [hasMoreMessages, loadingOlderMessages, onLoadOlderMessages, triggerLoadOlder]);

  // Preserve scroll position when older messages are prepended, and reliably
  // auto-scroll to the bottom whenever new messages, live bot bubbles, or
  // asynchronously measured virtual row heights grow the timeline.
  const firstMsgId = messages[0]?.id;
  const lastRowKey = rows[rows.length - 1]?.key;
  const totalSize = virtualizer.getTotalSize();

  const scrollToBottom = useCallback(() => {
    const scroller = scrollRef.current;
    if (!scroller) return;
    if (rows.length > 0) {
      try {
        virtualizer.scrollToIndex(rows.length - 1, { align: 'end' });
      } catch {
        // fallback below
      }
    }
    scroller.scrollTop = scroller.scrollHeight;
  }, [rows.length, virtualizer]);

  useLayoutEffect(() => {
    const scroller = scrollRef.current;
    if (!scroller) return;

    const prepended =
      prependAnchorRef.current !== null &&
      prevFirstIdRef.current !== undefined &&
      firstMsgId !== prevFirstIdRef.current;

    if (prepended && prependAnchorRef.current) {
      const { prevScrollHeight, prevScrollTop } = prependAnchorRef.current;
      const delta = scroller.scrollHeight - prevScrollHeight;
      if (delta > 0) {
        scroller.scrollTop = prevScrollTop + delta;
      }
      prependAnchorRef.current = null;
    } else if (stickToBottomRef.current && rows.length > 0) {
      scrollToBottom();
      const raf = window.requestAnimationFrame(() => {
        if (stickToBottomRef.current && scrollRef.current) {
          scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
        }
      });
      prevFirstIdRef.current = firstMsgId;
      prevLastIdRef.current = lastRowKey;
      return () => window.cancelAnimationFrame(raf);
    }

    prevFirstIdRef.current = firstMsgId;
    prevLastIdRef.current = lastRowKey;
  }, [firstMsgId, lastRowKey, rows.length, totalSize, scrollToBottom]);

  const handleSendFromComposer = useCallback(
    (content: string) => {
      stickToBottomRef.current = true;
      onSendMessage(content);
      window.requestAnimationFrame(() => {
        if (scrollRef.current) {
          scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
        }
      });
    },
    [onSendMessage],
  );

  useEffect(() => {
    if (!dmMenuOpen) return;
    const onOutside = (e: MouseEvent) => {
      if (dmMenuRef.current && !dmMenuRef.current.contains(e.target as Node)) {
        setDmMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDmMenuOpen(false);
    };
    document.addEventListener('mousedown', onOutside);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onOutside);
      document.removeEventListener('keydown', onKey);
    };
  }, [dmMenuOpen]);

  // Reset scroll stickiness when switching chat target/mode.
  useEffect(() => {
    stickToBottomRef.current = true;
    prependAnchorRef.current = null;
    prevFirstIdRef.current = undefined;
    prevLastIdRef.current = undefined;
  }, [mode, activeDMBotId]);

  const virtualItems = virtualizer.getVirtualItems();

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Sub-header: Clean Group Chat / Private DM dropdown + compact Members avatar stack + Pause */}
      {mode !== 'global_home' && (
        <div className="flex items-center justify-between gap-2 border-b border-border/80 bg-panel/40 px-3 py-1.5">
          <div className="flex items-center gap-1.5 min-w-0">
            <button
              type="button"
              onClick={() => onSelectMode?.('group')}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer shrink-0',
                mode === 'group'
                  ? 'bg-accent text-foreground'
                  : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
              )}
            >
              <Users className="h-3 w-3 text-violet-400" />
              <span>{t(locale, 'tabs.chat')}</span>
            </button>

            <span className="h-3.5 w-[1px] bg-border shrink-0" />

            {/* Compact Private DM Switcher Dropdown (keeps header uncluttered even with many bots) */}
            <div ref={dmMenuRef} className="relative">
              <button
                type="button"
                onClick={() => setDmMenuOpen((v) => !v)}
                aria-expanded={dmMenuOpen}
                aria-label="Private thread DM switcher"
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-[11px] transition-colors cursor-pointer shrink-0',
                  mode === 'thread_dm'
                    ? 'bg-primary/20 text-violet-200 ring-1 ring-primary/35 font-medium'
                    : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                )}
              >
                <Lock className="h-2.5 w-2.5 opacity-75" />
                <span>
                  {mode === 'thread_dm' && activeDMBotId
                    ? botById[activeDMBotId]?.handle || `@${activeDMBotId}`
                    : 'Private DM'}
                </span>
                <ChevronDown className="h-3 w-3 opacity-70" />
              </button>

              {dmMenuOpen && (
                <div
                  role="menu"
                  aria-label="Private DM bots"
                  className="absolute left-0 top-full z-50 mt-1 w-56 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-xl"
                >
                  <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                    Private 1:1 DM (isolated)
                  </div>
                  {projectVisibleBots.length === 0 ? (
                    <div className="px-2 py-2 text-[11px] text-muted-foreground">
                      No enabled bots in this project.
                    </div>
                  ) : (
                    projectVisibleBots.map((bot) => {
                      const selected = mode === 'thread_dm' && activeDMBotId === bot.id;
                      return (
                        <button
                          key={bot.id}
                          type="button"
                          role="menuitem"
                          onClick={() => {
                            onSelectMode?.('thread_dm', bot.id);
                            setDmMenuOpen(false);
                          }}
                          className={cn(
                            'w-full flex items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-[11.5px] transition-colors cursor-pointer',
                            selected
                              ? 'bg-primary/15 text-foreground font-medium'
                              : 'text-foreground/90 hover:bg-accent/60',
                          )}
                        >
                          <span className="flex items-center gap-2 min-w-0">
                            <Avatar
                              label={bot.avatar || bot.name}
                              src={bot.avatar_image || undefined}
                              size="xs"
                            />
                            <span className="truncate">{bot.name}</span>
                          </span>
                          <span className="font-mono text-[10px] text-muted-foreground shrink-0">
                            {bot.handle}
                          </span>
                        </button>
                      );
                    })
                  )}
                </div>
              )}
            </div>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <ChatMembersPopover
              projectId={projectId}
              projectName={projectName}
              bots={bots}
              threadSettings={threadSettings}
              onUpdateThreadSettings={onUpdateThreadSettings}
              onToggleBotInProject={onToggleBotInProject}
            />
            {isPaused ? (
              <Button size="sm" variant="success" onClick={onResumeThread}>
                <Play className="h-3 w-3" />
                <span>{t(locale, 'action.resume')}</span>
              </Button>
            ) : (
              onPauseThread && (
                <HintTooltip label="Pause autonomous bot hops">
                  <Button size="sm" variant="ghost" onClick={onPauseThread}>
                    <Pause className="h-3 w-3" />
                    <span className="hidden sm:inline">{t(locale, 'action.pause')}</span>
                  </Button>
                </HintTooltip>
              )
            )}
          </div>
        </div>
      )}

      {isPaused && (
        <div className="flex items-center justify-between bg-amber-500/10 border-b border-amber-500/25 px-3 py-1.5 text-[11px] text-amber-200">
          <span>Thread chat is paused ({threadSettings?.pause_reason || 'manual pause'}). Bot hops are halted.</span>
          {onResumeThread && (
            <Button size="sm" variant="outline" onClick={onResumeThread}>
              {t(locale, 'action.resume')}
            </Button>
          )}
        </div>
      )}

      {/* Virtualized Messages + Inline Approval Cards */}
      <div
        ref={scrollRef}
        onScroll={handleScroll}
        className="flex-1 overflow-y-auto px-4 py-3"
      >
        {hasMoreMessages && (
          <div className="mb-3 flex justify-center">
            <button
              type="button"
              disabled={loadingOlderMessages}
              onClick={triggerLoadOlder}
              className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-panel/80 px-3 py-1 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors disabled:opacity-60"
            >
              {loadingOlderMessages && <Loader2 className="h-3 w-3 animate-spin" />}
              <span>{loadingOlderMessages ? 'Loading older messages...' : 'Load older messages'}</span>
            </button>
          </div>
        )}

        {rows.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center text-center text-muted-foreground py-12">
            <p className="text-xs font-medium text-foreground/80">No messages yet</p>
            <p className="text-[11px] mt-1 max-w-xs">
              Mention a bot like <code className="font-mono text-violet-300">@backend</code> or type{' '}
              <code className="font-mono text-sky-300">/</code> for slash commands.
            </p>
          </div>
        ) : (
          <div
            style={{
              height: `${virtualizer.getTotalSize()}px`,
              width: '100%',
              position: 'relative',
            }}
          >
            {virtualItems.map((vItem) => {
              const row = rows[vItem.index];
              if (!row) return null;

              return (
                <div
                  key={row.key}
                  data-index={vItem.index}
                  ref={virtualizer.measureElement}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    transform: `translateY(${vItem.start}px)`,
                  }}
                  className="pb-3.5"
                >
                  {row.kind === 'message' ? (
                    (() => {
                      const msg = row.msg;
                      const isHuman = msg.author_kind === 'human';
                      const bot = !isHuman ? botById[msg.author_id] : undefined;
                      const displayName = isHuman ? 'You' : bot?.name ?? `@${msg.author_id}`;
                      const parsed = isHuman ? splitBrowserContext(msg.content) : null;
                      const visibleText = parsed ? parsed.note : msg.content;
                      const browserCtx = parsed?.browserContext ?? null;
                      const browserCtxKey = `${msg.id}-browser-ctx`;
                      const browserCtxOpen = Boolean(expandedBlocks[browserCtxKey]);
                      return (
                        <div className="group flex items-start gap-2.5">
                          <Avatar
                            label={isHuman ? 'ME' : bot?.avatar || msg.author_id}
                            src={!isHuman ? bot?.avatar_image || undefined : undefined}
                            accent={isHuman ? 'bg-secondary text-foreground' : BOT_ACCENTS[msg.author_id]}
                            size="md"
                          />
                          <div className="min-w-0 flex-1 space-y-1.5">
                            <div className="flex items-center gap-2">
                              <span className="text-xs font-semibold text-foreground">{displayName}</span>
                              {!isHuman && bot?.mapping?.harness && (
                                <Badge variant="outline" className="text-[9px] font-mono py-0">
                                  {bot.mapping.harness}
                                </Badge>
                              )}
                              <span className="text-[10px] text-muted-foreground/80">
                                {formatRelativeTime(msg.created_at)}
                              </span>
                            </div>

                            {/* Compact, readable message bubble (widens automatically for inline visuals & tables) */}
                            {visibleText && (
                              <div
                                className={cn(
                                  'inline-block rounded-xl px-3 py-2 text-[12.5px] leading-relaxed break-words',
                                  hasVisualDirective(visibleText) || /\n\|[\s:|-]+\|/.test(visibleText)
                                    ? 'w-full max-w-[min(920px,94%)]'
                                    : 'w-fit max-w-[min(68ch,82%)]',
                                  isHuman
                                    ? 'bg-primary/14 border border-primary/30 text-foreground'
                                    : 'bg-card border border-border/80 text-foreground/95',
                                )}
                              >
                                <ChatMarkdown content={visibleText} transport={transport} />
                              </div>
                            )}

                            {/* Attachments (inline image thumbnails + lightbox, file chips) + collapsed browser context */}
                            {((msg.attachments && msg.attachments.length > 0) || browserCtx) && (
                              <div className="space-y-1.5 max-w-3xl">
                                {msg.attachments && msg.attachments.length > 0 && (
                                  <AttachmentList attachments={msg.attachments} transport={transport} />
                                )}
                                {browserCtx && (
                                  <div>
                                    <button
                                      type="button"
                                      onClick={() => toggleBlock(browserCtxKey)}
                                      className="inline-flex items-center gap-1.5 rounded border border-primary/25 bg-primary/10 px-2 py-0.5 text-[11px] text-muted-foreground hover:text-foreground hover:border-primary/45 transition-colors cursor-pointer"
                                    >
                                      {browserCtxOpen ? (
                                        <ChevronDown className="h-3 w-3 text-violet-400" />
                                      ) : (
                                        <ChevronRight className="h-3 w-3 text-violet-400" />
                                      )}
                                      <Globe className="h-3 w-3 text-violet-400/90" />
                                      <span className="text-foreground/90">
                                        {browserCtx.kind === 'annotation' ? 'Element context' : 'Page context'}
                                      </span>
                                      <span className="font-mono text-[10px] text-muted-foreground">
                                        {browserCtx.host}
                                      </span>
                                    </button>
                                  </div>
                                )}
                                {browserCtx && browserCtxOpen && (
                                  <pre className="rounded-md border border-border/70 bg-panel/70 px-2.5 py-2 font-mono text-[10.5px] leading-relaxed text-muted-foreground overflow-x-auto whitespace-pre-wrap break-words max-h-60 overflow-y-auto">
                                    {browserCtx.raw}
                                  </pre>
                                )}
                              </div>
                            )}

                            {/* Collapsible Reasoning / MCP tool calls (compact Orca-style group) */}
                            {msg.collapsible && msg.collapsible.length > 0 && (
                              <ActivityTraceGroup messageId={msg.id} entries={msg.collapsible} />
                            )}
                          </div>
                        </div>
                      );
                    })()
                  ) : row.kind === 'bot_activity' ? (
                    (() => {
                      const turn = row.turn;
                      const bot = botById[turn.botId];
                      const displayName = bot?.name ?? `@${turn.botId}`;
                      const statusLabel =
                        turn.phase === 'writing'
                          ? 'Writing'
                          : turn.phase === 'tool'
                            ? turn.detail
                              ? `Using ${turn.detail}`
                              : 'Running tool'
                            : 'Thinking';
                      return (
                        <div className="flex items-start gap-2.5" role="status" aria-live="polite">
                          <div className="relative shrink-0">
                            <Avatar
                              label={bot?.avatar || turn.botId}
                              src={bot?.avatar_image || undefined}
                              accent={BOT_ACCENTS[turn.botId] ?? 'bg-violet-500/20 text-violet-200'}
                              size="md"
                              status="online"
                            />
                            <span className="pointer-events-none absolute -inset-0.5 rounded-lg ring-1 ring-primary/50 animate-pulse" />
                          </div>
                          <div className="min-w-0 flex-1 space-y-1">
                            <div className="flex items-center gap-2">
                              <span className="text-xs font-semibold text-foreground">{displayName}</span>
                              {bot?.mapping?.harness && (
                                <Badge variant="outline" className="text-[9px] font-mono py-0">
                                  {bot.mapping.harness}
                                </Badge>
                              )}
                            </div>
                            <div className="inline-flex items-center gap-2 rounded-xl border border-primary/30 bg-card/90 px-3 py-2 text-xs text-muted-foreground shadow-sm">
                              {turn.phase === 'writing' ? (
                                <PenLine className="h-3.5 w-3.5 text-violet-400 animate-pulse" />
                              ) : turn.phase === 'tool' ? (
                                <Wrench className="h-3.5 w-3.5 text-sky-400 animate-spin" />
                              ) : (
                                <Sparkles className="h-3.5 w-3.5 text-violet-400 animate-pulse" />
                              )}
                              <span className="text-foreground/90 font-medium">{statusLabel}</span>
                              {(() => {
                                const elapsedSec = Math.max(0, Math.floor((nowTick - turn.startedAt) / 1000));
                                return elapsedSec >= 2 ? (
                                  <span className="font-mono text-[10px] text-muted-foreground/80">
                                    {elapsedSec >= 60
                                      ? `${Math.floor(elapsedSec / 60)}m ${elapsedSec % 60}s`
                                      : `${elapsedSec}s`}
                                  </span>
                                ) : null;
                              })()}
                              <span className="inline-flex items-center gap-0.5 pt-0.5" aria-hidden="true">
                                <span className="h-1 w-1 rounded-full bg-violet-400 animate-bounce [animation-delay:-0.3s]" />
                                <span className="h-1 w-1 rounded-full bg-violet-400 animate-bounce [animation-delay:-0.15s]" />
                                <span className="h-1 w-1 rounded-full bg-violet-400 animate-bounce" />
                              </span>
                            </div>
                          </div>
                        </div>
                      );
                    })()
                  ) : (
                    <div className="max-w-2xl rounded-lg border border-amber-500/35 bg-amber-500/[0.06] p-3 space-y-2">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5">
                          <ShieldCheck className="h-4 w-4 text-amber-400" />
                          <span className="text-xs font-semibold text-amber-100">Approval Required</span>
                          <Badge variant="warning" className="font-mono text-[10px]">
                            {row.card.tool_name}
                          </Badge>
                        </div>
                        <span className="font-mono text-[10px] text-muted-foreground">@{row.card.bot_id}</span>
                      </div>
                      <p className="text-xs text-foreground/95">{row.card.summary}</p>
                      {row.card.agent_rationale && (
                        <p className="text-[11px] text-muted-foreground">{row.card.agent_rationale}</p>
                      )}
                      <div className="flex items-center gap-2 pt-1">
                        <Button size="sm" variant="success" onClick={() => onApproveCard?.(row.card.id)}>
                          <Check className="h-3.5 w-3.5" />
                          <span>{t(locale, 'action.approve')}</span>
                        </Button>
                        <Button size="sm" variant="destructive" onClick={() => onDismissCard?.(row.card.id)}>
                          <X className="h-3.5 w-3.5" />
                          <span>{t(locale, 'action.dismiss')}</span>
                        </Button>
                        <span className="ml-auto font-mono text-[9.5px] text-muted-foreground/70">
                          {row.card.binding_hash.slice(0, 16)}
                        </span>
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Surface bot turn / send errors visibly instead of failing silently */}
      {errorBanner && (
        <div
          role="alert"
          className="flex items-start justify-between gap-2 border-t border-rose-500/35 bg-rose-500/10 px-3.5 py-2 text-[11.5px] text-rose-200"
        >
          <span className="flex items-start gap-2 min-w-0">
            <AlertCircle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-rose-400" />
            <span className="break-words">{errorBanner}</span>
          </span>
          {onDismissError && (
            <button
              type="button"
              onClick={onDismissError}
              aria-label="Dismiss error"
              className="rounded p-0.5 text-rose-300/80 hover:bg-rose-500/20 hover:text-rose-100 cursor-pointer shrink-0"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      )}

      {/* Rich Composer */}
      <Composer
        bots={projectVisibleBots}
        groups={groups}
        slashCommands={slashCommands}
        attachments={pendingAttachments}
        onAttachFile={onAttachFile}
        onRemoveAttachment={onRemoveAttachment}
        onSend={handleSendFromComposer}
        sending={sending}
        disabled={isPaused}
        locale={locale}
        placeholder={
          mode === 'thread_dm' && activeDMBotId
            ? `Private thread DM with @${activeDMBotId} (isolated from group chat)...`
            : mode === 'global_home' && activeDMBotId
              ? `Global Home Chat with @${activeDMBotId}...`
              : undefined
        }
      />
    </div>
  );
}
