import { useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  Lock,
  Paperclip,
  Pause,
  Play,
  ShieldCheck,
  Users,
  Wrench,
  X,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Composer, type PendingAttachment } from './Composer';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import type {
  ApprovalCardDTO,
  BotGroupDTO,
  ChatMessageDTO,
  EffectiveBotProfile,
  Locale,
  SlashCommandItem,
  ThreadSettingsDTO,
} from '@/shared/api/types';

export interface ChatPanelProps {
  mode: 'group' | 'thread_dm' | 'global_home';
  activeDMBotId?: string;
  onSelectMode?: (mode: 'group' | 'thread_dm', botId?: string) => void;
  messages: ChatMessageDTO[];
  approvals?: ApprovalCardDTO[];
  bots: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  slashCommands: SlashCommandItem[];
  threadSettings?: ThreadSettingsDTO | null;
  pendingAttachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSendMessage: (content: string) => void;
  onPauseThread?: () => void;
  onResumeThread?: () => void;
  onApproveCard?: (approvalId: string) => void;
  onDismissCard?: (approvalId: string) => void;
  sending?: boolean;
  locale: Locale;
}

const BOT_ACCENTS: Record<string, string> = {
  assistant: 'bg-violet-500/20 text-violet-200',
  backend: 'bg-sky-500/20 text-sky-200',
  frontend: 'bg-fuchsia-500/20 text-fuchsia-200',
  reviewer: 'bg-emerald-500/20 text-emerald-200',
};

export function ChatPanel({
  mode,
  activeDMBotId,
  onSelectMode,
  messages,
  approvals = [],
  bots,
  groups = [],
  slashCommands,
  threadSettings,
  pendingAttachments = [],
  onAttachFile,
  onRemoveAttachment,
  onSendMessage,
  onPauseThread,
  onResumeThread,
  onApproveCard,
  onDismissCard,
  sending = false,
  locale,
}: ChatPanelProps) {
  const [expandedBlocks, setExpandedBlocks] = useState<Record<string, boolean>>({});
  const botById = Object.fromEntries(bots.map((b) => [b.id, b]));
  const isPaused = threadSettings?.paused ?? false;

  const toggleBlock = (key: string) => {
    setExpandedBlocks((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Sub-header: Group Chat / Private Thread DM switcher + loop-guard pause/resume */}
      {mode !== 'global_home' && (
        <div className="flex items-center justify-between gap-2 border-b border-border/80 bg-panel/40 px-3 py-1.5">
          <div className="flex items-center gap-1 overflow-x-auto">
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

            <span className="mx-1 h-3.5 w-[1px] bg-border" />

            {bots.map((bot) => {
              const active = mode === 'thread_dm' && activeDMBotId === bot.id;
              return (
                <button
                  key={bot.id}
                  type="button"
                  onClick={() => onSelectMode?.('thread_dm', bot.id)}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] transition-colors cursor-pointer shrink-0',
                    active
                      ? 'bg-primary/20 text-violet-200 ring-1 ring-primary/35'
                      : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                  )}
                >
                  <Lock className="h-2.5 w-2.5 opacity-70" />
                  <span>{bot.handle}</span>
                </button>
              );
            })}
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            {isPaused ? (
              <Button size="sm" variant="success" onClick={onResumeThread}>
                <Play className="h-3 w-3" />
                <span>{t(locale, 'action.resume')}</span>
              </Button>
            ) : (
              onPauseThread && (
                <Button size="sm" variant="ghost" onClick={onPauseThread} title="Pause autonomous bot hops">
                  <Pause className="h-3 w-3" />
                  <span className="hidden sm:inline">{t(locale, 'action.pause')}</span>
                </Button>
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

      {/* Messages + Inline Approval Cards */}
      <div className="flex-1 overflow-y-auto px-4 py-3 space-y-3.5">
        {messages.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center text-center text-muted-foreground py-12">
            <p className="text-xs font-medium text-foreground/80">No messages yet</p>
            <p className="text-[11px] mt-1 max-w-xs">
              Mention a bot like <code className="font-mono text-violet-300">@backend</code> or type{' '}
              <code className="font-mono text-sky-300">/</code> for slash commands.
            </p>
          </div>
        ) : (
          messages.map((msg) => {
            const isHuman = msg.author_kind === 'human';
            const bot = !isHuman ? botById[msg.author_id] : undefined;
            const displayName = isHuman ? 'You' : bot?.name ?? `@${msg.author_id}`;
            return (
              <div key={msg.id} className="group flex items-start gap-2.5">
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

                  {/* Message body */}
                  <div
                    className={cn(
                      'rounded-lg px-3 py-2 text-[12.5px] leading-relaxed whitespace-pre-wrap break-words',
                      isHuman
                        ? 'bg-primary/12 border border-primary/25 text-foreground'
                        : 'bg-card border border-border/80 text-foreground/95',
                    )}
                  >
                    {msg.content}
                  </div>

                  {/* Attachments */}
                  {msg.attachments && msg.attachments.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {msg.attachments.map((att) => (
                        <span
                          key={att.id}
                          className="inline-flex items-center gap-1.5 rounded border border-border bg-secondary/60 px-2 py-0.5 text-[11px] text-muted-foreground"
                        >
                          <Paperclip className="h-3 w-3" />
                          <span className="text-foreground/90">{att.file_name}</span>
                          <span className="font-mono text-[10px]">{Math.max(1, Math.round(att.size_bytes / 1024))}KB</span>
                        </span>
                      ))}
                    </div>
                  )}

                  {/* Collapsible Reasoning / MCP tool calls */}
                  {msg.collapsible && msg.collapsible.length > 0 && (
                    <div className="space-y-1">
                      {msg.collapsible.map((entry, idx) => {
                        const key = `${msg.id}-${idx}`;
                        const isOpen = expandedBlocks[key] ?? !entry.collapsed;
                        return (
                          <div key={key} className="rounded-md border border-border/70 bg-panel/60 text-[11px]">
                            <button
                              type="button"
                              onClick={() => toggleBlock(key)}
                              className="w-full flex items-center justify-between gap-2 px-2.5 py-1 text-left text-muted-foreground hover:text-foreground cursor-pointer"
                            >
                              <span className="flex items-center gap-1.5 min-w-0">
                                {isOpen ? <ChevronDown className="h-3 w-3 shrink-0" /> : <ChevronRight className="h-3 w-3 shrink-0" />}
                                <Wrench className="h-3 w-3 shrink-0 text-violet-400/80" />
                                <span className="truncate font-mono text-[11px]">{entry.label}</span>
                              </span>
                              <span className="flex items-center gap-1.5 shrink-0 font-mono text-[10px]">
                                {entry.duration_ms ? `${(entry.duration_ms / 1000).toFixed(2)}s` : ''}
                                {entry.status && (
                                  <Badge variant={entry.status === 'passed' || entry.status === 'ok' ? 'success' : 'secondary'}>
                                    {entry.status}
                                  </Badge>
                                )}
                              </span>
                            </button>
                            {isOpen && entry.detail && (
                              <pre className="border-t border-border/60 px-2.5 py-1.5 font-mono text-[10.5px] text-muted-foreground overflow-x-auto">
                                {entry.detail}
                              </pre>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              </div>
            );
          })
        )}

        {/* Inline 1-Click Approval Cards */}
        {approvals
          .filter((a) => a.status === 'pending')
          .map((card) => (
            <div
              key={card.id}
              className="rounded-lg border border-amber-500/35 bg-amber-500/[0.06] p-3 space-y-2"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <ShieldCheck className="h-4 w-4 text-amber-400" />
                  <span className="text-xs font-semibold text-amber-100">Approval Required</span>
                  <Badge variant="warning" className="font-mono text-[10px]">
                    {card.tool_name}
                  </Badge>
                </div>
                <span className="font-mono text-[10px] text-muted-foreground">@{card.bot_id}</span>
              </div>
              <p className="text-xs text-foreground/95">{card.summary}</p>
              {card.agent_rationale && (
                <p className="text-[11px] text-muted-foreground">{card.agent_rationale}</p>
              )}
              <div className="flex items-center gap-2 pt-1">
                <Button size="sm" variant="success" onClick={() => onApproveCard?.(card.id)}>
                  <Check className="h-3.5 w-3.5" />
                  <span>{t(locale, 'action.approve')}</span>
                </Button>
                <Button size="sm" variant="destructive" onClick={() => onDismissCard?.(card.id)}>
                  <X className="h-3.5 w-3.5" />
                  <span>{t(locale, 'action.dismiss')}</span>
                </Button>
                <span className="ml-auto font-mono text-[9.5px] text-muted-foreground/70">
                  {card.binding_hash.slice(0, 16)}
                </span>
              </div>
            </div>
          ))}
      </div>

      {/* Rich Composer */}
      <Composer
        bots={bots}
        groups={groups}
        slashCommands={slashCommands}
        attachments={pendingAttachments}
        onAttachFile={onAttachFile}
        onRemoveAttachment={onRemoveAttachment}
        onSend={onSendMessage}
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
