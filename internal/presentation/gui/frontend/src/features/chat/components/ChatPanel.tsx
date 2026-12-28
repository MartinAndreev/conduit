import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  AlertCircle,
  ArrowLeftRight,
  Check,
  ChevronDown,
  ChevronRight,
  Globe,
  Loader2,
  Lock,
  Minimize2,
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
import { NewChatTabPopover } from './NewChatTabPopover';
import { hasVisualDirective } from '../lib/visualShell';
import { splitBrowserContext } from '../lib/parseBrowserContext';
import type { ActiveBotTurn, ObservedBotTask } from '../hooks/useBotTurnActivity';
import { usePromptSuggestion } from '../hooks/usePromptSuggestion';
import { BotTasksTray } from './BotTasksTray';
import type { DaemonTransport } from '@/shared/api/http';
import { formatApprovalArgsForDisplay } from '@/shared/lib/format-approval-args';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import { approvalLabel, isHarnessPermission } from '@/shared/lib/approvals';
import { t } from '@/shared/lib/i18n';
import {
  isBotEnabledForProject,
  type ApprovalCardDTO,
  type BotGroupDTO,
  type ChatMessageDTO,
  type ConversationContextViewDTO,
  type ConversationModelViewDTO,
  type EffectiveBotProfile,
  type HarnessCatalogItemDTO,
  type Locale,
  type ModelSelectionDTO,
  type SlashCommandItem,
  type ThreadSettingsDTO,
  type UpdateThreadSettingsPayload,
} from '@/shared/api/types';

export interface ChatSubTab {
  id: string;
  title: string;
  botIds: string[];
}

interface StoredChatTabs {
  dmTabs: string[];
  subChats: ChatSubTab[];
}

function loadStoredChatTabs(scopeKey: string): StoredChatTabs {
  if (!scopeKey) return { dmTabs: [], subChats: [] };
  try {
    const raw = window.localStorage.getItem(`conduit:chat-tabs:${scopeKey}`);
    if (!raw) return { dmTabs: [], subChats: [] };
    const parsed = JSON.parse(raw) as Partial<StoredChatTabs>;
    return {
      dmTabs: Array.isArray(parsed.dmTabs) ? parsed.dmTabs.filter((x): x is string => typeof x === 'string') : [],
      subChats: Array.isArray(parsed.subChats)
        ? parsed.subChats.filter(
            (x): x is ChatSubTab =>
              Boolean(x) && typeof x.id === 'string' && typeof x.title === 'string' && Array.isArray(x.botIds),
          )
        : [],
    };
  } catch {
    return { dmTabs: [], subChats: [] };
  }
}

function saveStoredChatTabs(scopeKey: string, data: StoredChatTabs) {
  if (!scopeKey) return;
  try {
    window.localStorage.setItem(`conduit:chat-tabs:${scopeKey}`, JSON.stringify(data));
  } catch {
    // ignore quota/private-mode storage errors
  }
}

export interface ChatPanelProps {
  mode: 'group' | 'thread_dm' | 'global_home';
  projectId?: string;
  threadId?: string;
  projectName?: string;
  activeDMBotId?: string;
  activeSubChatId?: string;
  onSelectMode?: (mode: 'group' | 'thread_dm', botId?: string, subChatId?: string) => void;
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
  onCreateSubChat?: (title: string, botIds: string[]) => Promise<ChatSubTab | void> | ChatSubTab | void;
  pendingAttachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSendMessage: (content: string) => void;
  onStopGeneration?: () => void;
  stopping?: boolean;
  conversationModel?: ConversationModelViewDTO | null;
  harnessesCatalog?: HarnessCatalogItemDTO[];
  switchingModel?: boolean;
  onSelectConversationModel?: (selection: ModelSelectionDTO) => void | Promise<unknown>;
  onResetConversationModel?: () => void | Promise<unknown>;
  onRefreshHarnesses?: () => void | Promise<unknown>;
  conversationContext?: ConversationContextViewDTO | null;
  compactingTarget?: string | null;
  onCompactConversation?: (botId?: string) => void | Promise<unknown>;
  onPauseThread?: () => void;
  onResumeThread?: () => void;
  onApproveCard?: (approvalId: string) => void;
  onDismissCard?: (approvalId: string) => void;
  activeBots?: ActiveBotTurn[];
  activeTasks?: ObservedBotTask[];
  onClearCompletedTasks?: () => void;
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
  threadId,
  projectName,
  activeDMBotId,
  activeSubChatId,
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
  onCreateSubChat,
  pendingAttachments = [],
  onAttachFile,
  onRemoveAttachment,
  onSendMessage,
  onStopGeneration,
  stopping = false,
  conversationModel = null,
  harnessesCatalog = [],
  switchingModel = false,
  onSelectConversationModel,
  onResetConversationModel,
  onRefreshHarnesses,
  conversationContext = null,
  compactingTarget = null,
  onCompactConversation,
  onPauseThread,
  onResumeThread,
  onApproveCard,
  onDismissCard,
  activeBots = [],
  activeTasks = [],
  onClearCompletedTasks,
  transport = null,
  errorBanner = null,
  onDismissError,
  sending = false,
  locale,
}: ChatPanelProps) {
  const tabScopeKey = projectId && threadId ? `${projectId}:${threadId}` : '';
  const [expandedBlocks, setExpandedBlocks] = useState<Record<string, boolean>>({});
  const [openDMTabs, setOpenDMTabs] = useState<string[]>(() => loadStoredChatTabs(tabScopeKey).dmTabs);
  const [openSubChats, setOpenSubChats] = useState<ChatSubTab[]>(() => loadStoredChatTabs(tabScopeKey).subChats);
  const loadedScopeRef = useRef(tabScopeKey);
  const [nowTick, setNowTick] = useState(() => Date.now());
  const scrollRef = useRef<HTMLDivElement>(null);
  const stickToBottomRef = useRef(true);
  const prependAnchorRef = useRef<{ prevScrollHeight: number; prevScrollTop: number } | null>(null);
  const prevFirstIdRef = useRef<string | undefined>(undefined);
  const prevLastIdRef = useRef<string | undefined>(undefined);

  const botById = useMemo(() => Object.fromEntries(bots.map((b) => [b.id, b])), [bots]);
  const directModelSwitcher = useMemo(() => {
    if ((mode !== 'thread_dm' && mode !== 'global_home') || !onSelectConversationModel) {
      return undefined;
    }
    const dmBot = activeDMBotId ? botById[activeDMBotId] : undefined;
    const fallbackDefault: ModelSelectionDTO | null =
      dmBot?.mapping?.Target?.ModelID || dmBot?.mapping?.model
        ? {
            harness_id: dmBot.mapping.Target?.HarnessID || dmBot.mapping.harness || '',
            provider_id: dmBot.mapping.Target?.ProviderID || undefined,
            model_id: dmBot.mapping.Target?.ModelID || dmBot.mapping.model || '',
            variant: dmBot.mapping.Target?.Variant || dmBot.mapping.variant || undefined,
          }
        : null;
    const activeSel = conversationModel?.active?.model_id
      ? conversationModel.active
      : fallbackDefault;
    const defaultSel = conversationModel?.default?.model_id
      ? conversationModel.default
      : fallbackDefault;
    return {
      active: activeSel,
      defaultModel: defaultSel,
      overridden: Boolean(conversationModel?.overridden),
      harnessesCatalog,
      switching: switchingModel,
      onSelectModel: onSelectConversationModel,
      onResetModel: onResetConversationModel,
      onRefreshHarnesses,
    };
  }, [
    mode,
    activeDMBotId,
    botById,
    conversationModel,
    harnessesCatalog,
    switchingModel,
    onSelectConversationModel,
    onResetConversationModel,
    onRefreshHarnesses,
  ]);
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

  // The tasks tray and the composer change the height left for the timeline;
  // keep the last message in view when that happens.
  useEffect(() => {
    const scroller = scrollRef.current;
    if (!scroller || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(() => {
      if (stickToBottomRef.current) scroller.scrollTop = scroller.scrollHeight;
    });
    observer.observe(scroller);
    return () => observer.disconnect();
  }, []);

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

  // Load persisted open DM & sub-chat tabs whenever the user switches threads.
  useEffect(() => {
    if (loadedScopeRef.current === tabScopeKey) return;
    loadedScopeRef.current = tabScopeKey;
    const stored = loadStoredChatTabs(tabScopeKey);
    setOpenDMTabs(stored.dmTabs);
    setOpenSubChats(stored.subChats);
  }, [tabScopeKey]);

  // Persist open tabs for the active thread.
  useEffect(() => {
    if (!tabScopeKey || loadedScopeRef.current !== tabScopeKey) return;
    saveStoredChatTabs(tabScopeKey, { dmTabs: openDMTabs, subChats: openSubChats });
  }, [tabScopeKey, openDMTabs, openSubChats]);

  // Keep active DM bot pinned in the open chat tab strip.
  useEffect(() => {
    if (mode === 'thread_dm' && activeDMBotId) {
      setOpenDMTabs((prev) => (prev.includes(activeDMBotId) ? prev : [...prev, activeDMBotId]));
    }
  }, [mode, activeDMBotId]);

  const handleCloseDMTab = useCallback(
    (botId: string) => {
      setOpenDMTabs((prev) => {
        const next = prev.filter((id) => id !== botId);
        if (mode === 'thread_dm' && activeDMBotId === botId) {
          if (next.length > 0) {
            onSelectMode?.('thread_dm', next[next.length - 1]);
          } else {
            onSelectMode?.('group');
          }
        }
        return next;
      });
    },
    [mode, activeDMBotId, onSelectMode],
  );

  const handleCloseSubChatTab = useCallback(
    (subId: string) => {
      setOpenSubChats((prev) => {
        const next = prev.filter((t) => t.id !== subId);
        if (mode === 'group' && activeSubChatId === subId) {
          if (next.length > 0) {
            onSelectMode?.('group', undefined, next[next.length - 1].id);
          } else {
            onSelectMode?.('group');
          }
        }
        return next;
      });
    },
    [mode, activeSubChatId, onSelectMode],
  );

  const handleCreateSubChat = useCallback(
    async (title: string, botIds: string[]) => {
      if (!onCreateSubChat) return;
      const created = await Promise.resolve(onCreateSubChat(title, botIds));
      if (created && created.id) {
        setOpenSubChats((prev) => (prev.some((x) => x.id === created.id) ? prev : [...prev, created]));
        onSelectMode?.('group', undefined, created.id);
      }
    },
    [onCreateSubChat, onSelectMode],
  );

  // Reset scroll stickiness when switching chat target/mode/tab.
  useEffect(() => {
    stickToBottomRef.current = true;
    prependAnchorRef.current = null;
    prevFirstIdRef.current = undefined;
    prevLastIdRef.current = undefined;
  }, [mode, activeDMBotId, activeSubChatId]);

  const virtualItems = virtualizer.getVirtualItems();

  const resolvedConversationId =
    conversationModel?.conversation_id ||
    conversationContext?.conversation_id ||
    messages[messages.length - 1]?.conversation_id ||
    '';
  const promptSuggestion = usePromptSuggestion({
    transport,
    conversationId: resolvedConversationId,
    messages,
    isGenerating: activeBots.length > 0,
    disabled: isPaused,
  });

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Sub-header: True Tabbed Chat Bar (Group Chat + multi-bot tabs + closeable DM tabs + Slack-style '+') */}
      {mode !== 'global_home' && (
        <div className="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-border/80 bg-panel/60 px-2">
          <div className="flex items-center gap-1 min-w-0">
            <div role="tablist" aria-label="Chat tabs" className="flex items-center gap-1 min-w-0 overflow-x-auto">
              <button
                type="button"
                role="tab"
                aria-selected={mode === 'group' && !activeSubChatId}
                onClick={() => onSelectMode?.('group')}
                className={cn(
                  'inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-[11px] font-medium transition-colors cursor-pointer',
                  mode === 'group' && !activeSubChatId
                    ? 'border-border bg-background text-foreground shadow-xs'
                    : 'border-transparent text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                )}
              >
                <Users className="h-3 w-3 text-violet-400" />
                <span>{t(locale, 'tabs.chat')}</span>
              </button>

              {openSubChats.map((sub) => {
                const active = mode === 'group' && activeSubChatId === sub.id;
                const liveCount =
                  active && threadSettings?.active_bots && threadSettings.active_bots.length > 0
                    ? threadSettings.active_bots.length
                    : sub.botIds.length;
                return (
                  <div
                    key={sub.id}
                    role="tab"
                    aria-selected={active}
                    onClick={() => onSelectMode?.('group', undefined, sub.id)}
                    title={`${sub.title} (${sub.botIds.map((id) => `@${id}`).join(', ')})`}
                    className={cn(
                      'group inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md border pl-2 pr-1 text-[11px] transition-colors cursor-pointer',
                      active
                        ? 'border-primary/40 bg-background text-foreground font-medium shadow-xs'
                        : 'border-transparent text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                    )}
                  >
                    <Users className="h-3 w-3 text-violet-400 shrink-0" />
                    <span className="max-w-[120px] truncate">{sub.title}</span>
                    <span className="rounded bg-accent/80 px-1 text-[9.5px] font-mono text-muted-foreground">
                      {liveCount}
                    </span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        handleCloseSubChatTab(sub.id);
                      }}
                      aria-label={`Close ${sub.title} group tab`}
                      className="rounded p-0.5 text-muted-foreground/70 hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </div>
                );
              })}

              {openDMTabs
                .map((id) => botById[id])
                .filter((b): b is EffectiveBotProfile => Boolean(b))
                .map((bot) => {
                  const active = mode === 'thread_dm' && activeDMBotId === bot.id;
                  return (
                    <div
                      key={bot.id}
                      role="tab"
                      aria-selected={active}
                      onClick={() => onSelectMode?.('thread_dm', bot.id)}
                      className={cn(
                        'group inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md border pl-2 pr-1 text-[11px] transition-colors cursor-pointer',
                        active
                          ? 'border-primary/40 bg-background text-foreground font-medium shadow-xs'
                          : 'border-transparent text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                      )}
                    >
                      <Avatar
                        label={bot.avatar || bot.name}
                        src={bot.avatar_image || undefined}
                        size="xs"
                      />
                      <Lock className="h-2.5 w-2.5 opacity-60" />
                      <span className="max-w-[100px] truncate">{bot.handle}</span>
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          handleCloseDMTab(bot.id);
                        }}
                        aria-label={`Close ${bot.handle} DM tab`}
                        className="rounded p-0.5 text-muted-foreground/70 hover:bg-accent hover:text-foreground cursor-pointer"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </div>
                  );
                })}
            </div>

            {/* Slack-style '+' button: open 1-bot DM tab OR start new 2+ bot Group Chat tab in this thread */}
            <NewChatTabPopover
              bots={projectVisibleBots}
              onOpenDM={(botId) => {
                setOpenDMTabs((prev) => (prev.includes(botId) ? prev : [...prev, botId]));
                onSelectMode?.('thread_dm', botId);
              }}
              onCreateMultiBotChat={onCreateSubChat ? handleCreateSubChat : undefined}
            />
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            {mode === 'group' && (
              <ChatMembersPopover
                projectId={projectId}
                projectName={projectName}
                bots={bots}
                threadSettings={threadSettings}
                onUpdateThreadSettings={onUpdateThreadSettings}
                onToggleBotInProject={onToggleBotInProject}
              />
            )}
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
                      if (msg.author_kind === 'system') {
                        const lower = msg.content.toLowerCase();
                        const isCompactNotice = lower.includes('compact');
                        const isSwitchNotice =
                          lower.includes('switched to') || lower.includes('reset to bot default');
                        const isMultiLine = msg.content.includes('\n') || msg.content.length > 120;
                        const icon = isCompactNotice ? (
                          <Minimize2 className="h-3 w-3 shrink-0 text-sky-400" />
                        ) : isSwitchNotice ? (
                          <ArrowLeftRight className="h-3 w-3 shrink-0 text-violet-400" />
                        ) : (
                          <Sparkles className="h-3 w-3 shrink-0 text-amber-400" />
                        );
                        if (isMultiLine) {
                          return (
                            <div className="flex justify-center py-0.5">
                              <div className="flex w-full max-w-2xl items-start gap-2 rounded-xl border border-border/70 bg-panel/85 px-3.5 py-2.5 text-[11px] leading-relaxed text-muted-foreground shadow-sm">
                                <span className="mt-0.5 shrink-0">{icon}</span>
                                <div className="min-w-0 flex-1 max-h-60 overflow-y-auto whitespace-pre-wrap [overflow-wrap:anywhere] text-foreground/85">
                                  {msg.content}
                                </div>
                                <span className="shrink-0 text-[10px] text-muted-foreground/70">
                                  {formatRelativeTime(msg.created_at)}
                                </span>
                              </div>
                            </div>
                          );
                        }
                        return (
                          <div className="flex items-center justify-center py-0.5">
                            <div className="inline-flex max-w-2xl items-center gap-1.5 rounded-2xl border border-border/70 bg-panel/80 px-3 py-1 text-[11px] text-muted-foreground shadow-sm">
                              {icon}
                              <span className="min-w-0 whitespace-pre-line break-words text-foreground/85">{msg.content}</span>
                              <span className="shrink-0 text-[10px] text-muted-foreground/70">
                                {formatRelativeTime(msg.created_at)}
                              </span>
                            </div>
                          </div>
                        );
                      }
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
                            {approvalLabel(row.card)}
                          </Badge>
                        </div>
                        <span className="font-mono text-[10px] text-muted-foreground">@{row.card.bot_id}</span>
                      </div>
                      <p className="text-xs text-foreground/95 [overflow-wrap:anywhere]">{row.card.summary}</p>
                      {!isHarnessPermission(row.card) && row.card.canonical_args_json && (
                        <pre className="max-h-48 overflow-auto rounded border border-border/60 bg-background/70 px-2.5 py-1.5 font-mono text-[10.5px] text-foreground/85 whitespace-pre-wrap [overflow-wrap:anywhere]">
                          {formatApprovalArgsForDisplay(row.card.canonical_args_json)}
                        </pre>
                      )}
                      {row.card.agent_rationale && (
                        <p className="text-[11px] text-muted-foreground [overflow-wrap:anywhere]">
                          {row.card.agent_rationale}
                        </p>
                      )}
                      <div className="flex flex-wrap items-center gap-2 pt-1">
                        <Button
                          size="sm"
                          variant="success"
                          onClick={() => onApproveCard?.(row.card.id)}
                          className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                        >
                          <Check className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                          <span>{t(locale, 'action.approve')}</span>
                        </Button>
                        <Button
                          size="sm"
                          variant="destructive"
                          onClick={() => onDismissCard?.(row.card.id)}
                          className="h-11 flex-1 text-xs sm:h-7 sm:flex-none"
                        >
                          <X className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                          <span>{t(locale, 'action.dismiss')}</span>
                        </Button>
                        <span className="hidden sm:inline ml-auto font-mono text-[9.5px] text-muted-foreground/70">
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

      {/* Live Subagents, Background Commands & Watchers Tray */}
      {activeTasks.length > 0 && (
        <BotTasksTray
          tasks={activeTasks}
          bots={bots}
          working={activeBots.length > 0}
          onClearCompleted={onClearCompletedTasks}
        />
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
        suggestedPrompt={promptSuggestion.suggestion}
        onDismissSuggestion={promptSuggestion.dismiss}
        modelSwitcher={directModelSwitcher}
        transport={transport}
        contextWindow={
          conversationContext || onCompactConversation
            ? {
                context: conversationContext,
                compactingTarget,
                onCompact: onCompactConversation,
              }
            : undefined
        }
        isGenerating={activeBots.length > 0}
        onStop={onStopGeneration}
        stopping={stopping}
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
