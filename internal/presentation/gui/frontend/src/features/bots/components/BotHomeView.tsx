import { useState } from 'react';
import {
  AlertCircle,
  BookOpen,
  Brain,
  Check,
  History,
  Loader2,
  MessageSquare,
  RotateCcw,
  Save,
  Settings2,
  Sparkles,
  Wand2,
  X,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Textarea } from '@/shared/ui/input';
import { ChatPanel, type ActiveBotTurn, type ObservedBotTask, type PendingAttachment } from '@/features/chat';
import type { DaemonTransport } from '@/shared/api/http';
import { BotSettingsPanel } from './BotSettingsPanel';
import { useBotHomeState } from '@/features/bots';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import { useActionFeedback } from '@/shared/lib/useActionFeedback';
import { t } from '@/shared/lib/i18n';
import type {
  BotMemoryDocument,
  BotMemoryRevision,
  CatalogEntryDTO,
  ChatMessageDTO,
  ConversationContextViewDTO,
  ConversationModelViewDTO,
  EffectiveBotProfile,
  HarnessCatalogItemDTO,
  Locale,
  ModelSelectionDTO,
  SkillDTO,
  SlashCommandItem,
  UpsertBotPayload,
} from '@/shared/api/types';

export interface BotHomeViewProps {
  bot: EffectiveBotProfile;
  allBots: EffectiveBotProfile[];
  projects: CatalogEntryDTO[];
  messages: ChatMessageDTO[];
  activeBots?: ActiveBotTurn[];
  activeTasks?: ObservedBotTask[];
  onClearCompletedTasks?: () => void;
  transport?: DaemonTransport | null;
  chatError?: string | null;
  onDismissChatError?: () => void;
  hasMoreMessages?: boolean;
  loadingOlderMessages?: boolean;
  onLoadOlderMessages?: () => void;
  slashCommands: SlashCommandItem[];
  pendingAttachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  memoryDoc: BotMemoryDocument | null;
  memoryRevisions: BotMemoryRevision[];
  memoryScope: 'global' | 'project';
  onChangeMemoryScope: (scope: 'global' | 'project') => void;
  skills: SkillDTO[];
  harnessesCatalog?: HarnessCatalogItemDTO[];
  conversationModel?: ConversationModelViewDTO | null;
  switchingModel?: boolean;
  onSelectConversationModel?: (selection: ModelSelectionDTO) => void | Promise<unknown>;
  onResetConversationModel?: () => void | Promise<unknown>;
  onRefreshHarnesses?: () => void | Promise<unknown>;
  conversationContext?: ConversationContextViewDTO | null;
  compactingTarget?: string | null;
  onCompactConversation?: (botId?: string) => void | Promise<unknown>;
  onSendMessage: (content: string) => void;
  onStopGeneration?: () => void;
  stopping?: boolean;
  onSaveSoul?: (content: string) => void | Promise<unknown>;
  onSaveMemory?: (content: string, summary: string) => void | Promise<unknown>;
  onRollbackMemory?: (targetVersion: number) => void | Promise<unknown>;
  onSaveBotProfile?: (botId: string, payload: UpsertBotPayload) => void | Promise<void>;
  onDeleteOrResetBot?: (botId: string, isBuiltin: boolean) => void;
  locale: Locale;
  initialSubTab?: 'home_chat' | 'settings' | 'profile';
}

export function BotHomeView({
  bot,
  allBots,
  projects,
  messages,
  activeBots = [],
  activeTasks = [],
  onClearCompletedTasks,
  transport = null,
  chatError = null,
  onDismissChatError,
  hasMoreMessages,
  loadingOlderMessages,
  onLoadOlderMessages,
  slashCommands,
  pendingAttachments = [],
  onAttachFile,
  onRemoveAttachment,
  memoryDoc,
  memoryRevisions,
  memoryScope,
  onChangeMemoryScope,
  skills,
  harnessesCatalog,
  conversationModel = null,
  switchingModel = false,
  onSelectConversationModel,
  onResetConversationModel,
  onRefreshHarnesses,
  conversationContext = null,
  compactingTarget = null,
  onCompactConversation,
  onSendMessage,
  onStopGeneration,
  stopping = false,
  onSaveSoul,
  onSaveMemory,
  onRollbackMemory,
  onSaveBotProfile,
  onDeleteOrResetBot,
  locale,
  initialSubTab = 'home_chat',
}: BotHomeViewProps) {
  const { state, dispatch } = useBotHomeState(bot, memoryDoc, initialSubTab);
  const { subTab, soulDraft, memoryDraft, inspectSkillId } = state;
  const attachedSkillIds = new Set(bot.skills ?? []);
  const attachedSkills = skills.filter(
    (sk) => attachedSkillIds.has(sk.id) || sk.owner_bot_id === bot.id,
  );
  const inspectedSkill = inspectSkillId ? skills.find((s) => s.id === inspectSkillId) ?? null : null;
  const soulFeedback = useActionFeedback();
  const memoryFeedback = useActionFeedback();
  const [rollingBackVersion, setRollingBackVersion] = useState<number | null>(null);
  const soulDirty = soulDraft !== bot.soul;
  const memoryDirty = memoryDraft !== (memoryDoc?.content ?? '');

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Bot Home Header */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-panel/60 px-3 py-2 sm:flex-nowrap sm:gap-3 sm:px-4">
        <div className="flex items-center gap-2.5 min-w-0">
          <Avatar
            label={bot.avatar || bot.name}
            src={bot.avatar_image || undefined}
            size="md"
            status={bot.enabled ? 'online' : 'idle'}
          />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
              <span className="text-xs font-semibold text-foreground truncate">{bot.name}</span>
              <span className="font-mono text-[11px] text-violet-300 truncate">{bot.handle}</span>
              <Badge variant="outline" className="hidden sm:inline-flex">{bot.role}</Badge>
              {!bot.enabled && <Badge variant="warning">Disabled</Badge>}
              {(conversationModel?.active?.model_id || bot.mapping?.harness) && (
                <Badge
                  variant={conversationModel?.overridden ? 'default' : 'outline'}
                  className="font-mono hidden md:inline-flex"
                  title={
                    conversationModel?.overridden
                      ? 'Per-conversation model override active'
                      : 'Bot default model'
                  }
                >
                  {conversationModel?.active?.model_id
                    ? `${conversationModel.active.harness_id}/${conversationModel.active.model_id}${conversationModel.active.variant ? ` (${conversationModel.active.variant})` : ''}`
                    : `${bot.mapping?.harness}/${bot.mapping?.model ?? 'default'}`}
                </Badge>
              )}
            </div>
            <p className="hidden sm:block truncate text-[11px] text-muted-foreground">{bot.description}</p>
          </div>
        </div>

        <div className="inline-flex rounded-md border border-border bg-background/80 p-0.5 text-[11px] shrink-0">
          <button
            type="button"
            onClick={() => dispatch({ type: 'set_sub_tab', tab: 'home_chat' })}
            className={cn(
              'inline-flex items-center gap-1.5 rounded px-2 py-1 sm:px-2.5 font-medium cursor-pointer transition-colors',
              subTab === 'home_chat' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <MessageSquare className="h-3 w-3" />
            <span>Home Chat</span>
          </button>
          <button
            type="button"
            onClick={() => dispatch({ type: 'set_sub_tab', tab: 'settings' })}
            className={cn(
              'inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-medium cursor-pointer transition-colors',
              subTab === 'settings' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <Settings2 className="h-3 w-3" />
            <span>Settings</span>
          </button>
          <button
            type="button"
            onClick={() => dispatch({ type: 'set_sub_tab', tab: 'profile' })}
            className={cn(
              'inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-medium cursor-pointer transition-colors',
              subTab === 'profile' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <Sparkles className="h-3 w-3" />
            <span>Soul &amp; Memory</span>
          </button>
        </div>
      </div>

      {subTab === 'home_chat' ? (
        <div className="flex-1 min-h-0">
          <ChatPanel
            mode="global_home"
            activeDMBotId={bot.id}
            messages={messages}
            activeBots={activeBots}
            activeTasks={activeTasks}
            onClearCompletedTasks={onClearCompletedTasks}
            transport={transport}
            errorBanner={chatError}
            onDismissError={onDismissChatError}
            hasMoreMessages={hasMoreMessages}
            loadingOlderMessages={loadingOlderMessages}
            onLoadOlderMessages={onLoadOlderMessages}
            bots={allBots}
            slashCommands={slashCommands}
            pendingAttachments={pendingAttachments}
            onAttachFile={onAttachFile}
            onRemoveAttachment={onRemoveAttachment}
            onSendMessage={onSendMessage}
            onStopGeneration={onStopGeneration}
            stopping={stopping}
            conversationModel={conversationModel}
            harnessesCatalog={harnessesCatalog}
            switchingModel={switchingModel}
            onSelectConversationModel={onSelectConversationModel}
            onResetConversationModel={onResetConversationModel}
            onRefreshHarnesses={onRefreshHarnesses}
            conversationContext={conversationContext}
            compactingTarget={compactingTarget}
            onCompactConversation={onCompactConversation}
            locale={locale}
          />
        </div>
      ) : subTab === 'settings' ? (
        <div className="flex-1 min-h-0">
          <BotSettingsPanel
            bot={bot}
            projects={projects}
            skills={skills}
            harnessesCatalog={harnessesCatalog}
            onSave={(id, payload) => onSaveBotProfile?.(id, payload)}
            onDeleteOrReset={onDeleteOrResetBot}
            onOpenSoulMemory={() => dispatch({ type: 'set_sub_tab', tab: 'profile' })}
          />
        </div>
      ) : (
        <div className="flex-1 overflow-y-auto p-4 grid grid-cols-1 lg:grid-cols-2 gap-4">
          {/* SOUL.md Editor */}
          <section className="rounded-lg border border-border bg-card p-3.5 space-y-2.5 flex flex-col">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-semibold">
                <Sparkles className="h-3.5 w-3.5 text-violet-400" />
                <span>SOUL.md</span>
                <Badge variant="secondary">{bot.primary_source}</Badge>
                {soulDirty && soulFeedback.status !== 'saving' && (
                  <span className="text-[10px] font-medium text-amber-300">· Unsaved</span>
                )}
              </div>
              {onSaveSoul && (
                <div className="flex items-center gap-2">
                  {soulFeedback.status === 'saved' && (
                    <span className="inline-flex items-center gap-1 text-[11px] font-medium text-emerald-400">
                      <Check className="h-3 w-3" />
                      Saved
                    </span>
                  )}
                  <Button
                    size="sm"
                    disabled={soulFeedback.status === 'saving'}
                    onClick={() => void soulFeedback.run(() => onSaveSoul(soulDraft))}
                  >
                    {soulFeedback.status === 'saving' ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : soulFeedback.status === 'saved' ? (
                      <Check className="h-3 w-3" />
                    ) : (
                      <Save className="h-3 w-3" />
                    )}
                    <span>
                      {soulFeedback.status === 'saving'
                        ? 'Saving…'
                        : soulFeedback.status === 'saved'
                          ? 'Saved'
                          : t(locale, 'action.save')}
                    </span>
                  </Button>
                </div>
              )}
            </div>
            {soulFeedback.status === 'error' && soulFeedback.error && (
              <div className="flex items-center gap-1.5 rounded-md border border-destructive/40 bg-destructive/10 px-2.5 py-1.5 text-[11px] text-destructive">
                <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                <span className="truncate">{soulFeedback.error}</span>
              </div>
            )}
            <Textarea
              rows={9}
              value={soulDraft}
              onChange={(e) => dispatch({ type: 'set_soul_draft', value: e.target.value })}
              className="flex-1 font-mono text-[11.5px] leading-relaxed"
            />
          </section>

          {/* 2-Layer Bot Memory + Revisions */}
          <section className="rounded-lg border border-border bg-card p-3.5 space-y-2.5 flex flex-col">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-semibold">
                <Brain className="h-3.5 w-3.5 text-sky-400" />
                <span>Bot Memory</span>
                <div className="inline-flex rounded border border-border bg-background/80 p-0.5 text-[10px]">
                  <button
                    type="button"
                    onClick={() => onChangeMemoryScope('global')}
                    className={cn(
                      'rounded px-1.5 py-0.5 cursor-pointer',
                      memoryScope === 'global' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                    )}
                  >
                    Global
                  </button>
                  <button
                    type="button"
                    onClick={() => onChangeMemoryScope('project')}
                    className={cn(
                      'rounded px-1.5 py-0.5 cursor-pointer',
                      memoryScope === 'project' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                    )}
                  >
                    Project
                  </button>
                </div>
                {memoryDirty && memoryFeedback.status !== 'saving' && (
                  <span className="text-[10px] font-medium text-amber-300">· Unsaved</span>
                )}
              </div>
              {onSaveMemory && (
                <div className="flex items-center gap-2">
                  {memoryFeedback.status === 'saved' && (
                    <span className="inline-flex items-center gap-1 text-[11px] font-medium text-emerald-400">
                      <Check className="h-3 w-3" />
                      Saved
                    </span>
                  )}
                  <Button
                    size="sm"
                    disabled={memoryFeedback.status === 'saving'}
                    onClick={() =>
                      void memoryFeedback.run(() => onSaveMemory(memoryDraft, 'Updated from Workbench UI'))
                    }
                  >
                    {memoryFeedback.status === 'saving' ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : memoryFeedback.status === 'saved' ? (
                      <Check className="h-3 w-3" />
                    ) : (
                      <Save className="h-3 w-3" />
                    )}
                    <span>
                      {memoryFeedback.status === 'saving'
                        ? 'Saving…'
                        : memoryFeedback.status === 'saved'
                          ? 'Saved'
                          : t(locale, 'action.save')}
                    </span>
                  </Button>
                </div>
              )}
            </div>
            {memoryFeedback.status === 'error' && memoryFeedback.error && (
              <div className="flex items-center gap-1.5 rounded-md border border-destructive/40 bg-destructive/10 px-2.5 py-1.5 text-[11px] text-destructive">
                <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                <span className="truncate">{memoryFeedback.error}</span>
              </div>
            )}
            <Textarea
              rows={6}
              value={memoryDraft}
              onChange={(e) => dispatch({ type: 'set_memory_draft', value: e.target.value })}
              className="font-mono text-[11.5px] leading-relaxed"
            />

            {/* Revision history */}
            <div className="space-y-1 pt-1">
              <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                <History className="h-3 w-3" />
                <span>Revision History ({memoryRevisions.length})</span>
              </div>
              <div className="space-y-1 max-h-28 overflow-y-auto">
                {memoryRevisions.map((rev) => (
                  <div
                    key={rev.version}
                    className="flex items-center justify-between gap-2 rounded border border-border/60 bg-background/60 px-2 py-1 text-[11px]"
                  >
                    <div className="min-w-0 truncate">
                      <span className="font-mono text-violet-300">v{rev.version}</span>
                      <span className="ml-1.5 text-foreground/90">{rev.summary || rev.actor}</span>
                      <span className="ml-1.5 text-[10px] text-muted-foreground">
                        {formatRelativeTime(rev.created_at)}
                      </span>
                    </div>
                    {onRollbackMemory && (
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={rollingBackVersion !== null}
                        title={`Rollback to v${rev.version}`}
                        onClick={async () => {
                          setRollingBackVersion(rev.version);
                          await memoryFeedback.run(() => onRollbackMemory(rev.version));
                          setRollingBackVersion(null);
                        }}
                      >
                        {rollingBackVersion === rev.version ? (
                          <Loader2 className="h-3 w-3 animate-spin" />
                        ) : (
                          <RotateCcw className="h-3 w-3" />
                        )}
                      </Button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          </section>

          {/* Attached Skills — clickable to inspect SKILL.md */}
          <section className="lg:col-span-2 rounded-lg border border-border bg-card p-3.5 space-y-2.5">
            <div className="flex items-center justify-between gap-2 text-xs font-semibold">
              <span className="flex items-center gap-1.5">
                <Wand2 className="h-3.5 w-3.5 text-emerald-400" />
                <span>Assigned Skills</span>
                <Badge variant="outline" className="text-[10px] font-mono">
                  {attachedSkills.length} / {skills.length}
                </Badge>
              </span>
              <div className="flex items-center gap-2">
                <span className="hidden sm:inline text-[10.5px] font-normal text-muted-foreground">
                  Click a skill to inspect SKILL.md
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-[11px]"
                  onClick={() => dispatch({ type: 'set_sub_tab', tab: 'settings' })}
                >
                  <Settings2 className="h-3 w-3" />
                  <span>Manage</span>
                </Button>
              </div>
            </div>
            {attachedSkills.length === 0 ? (
              <div className="rounded-md border border-dashed border-border/70 bg-background/40 px-3 py-4 text-center text-xs text-muted-foreground">
                No skills assigned to {bot.name} yet. Open Settings to attach skills.
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                {attachedSkills.map((sk) => {
                  const isPrivate = sk.owner_bot_id === bot.id;
                  return (
                    <button
                      key={sk.id}
                      type="button"
                      onClick={() => dispatch({ type: 'inspect_skill', skillId: sk.id })}
                      className="text-left rounded-md border border-border/70 bg-background/60 p-2.5 space-y-1 hover:border-primary/50 hover:bg-accent/35 transition-colors cursor-pointer group"
                    >
                      <div className="flex items-center justify-between gap-1">
                        <span className="text-xs font-medium text-foreground group-hover:text-violet-200 transition-colors truncate">
                          {sk.name}
                        </span>
                        {isPrivate ? (
                          <Badge variant="default" className="text-[9.5px] shrink-0">
                            bot-private
                          </Badge>
                        ) : (
                          sk.source && (
                            <Badge variant="secondary" className="text-[9.5px] shrink-0">
                              {sk.source}
                            </Badge>
                          )
                        )}
                      </div>
                      {sk.slash_command && (
                        <div className="font-mono text-[10px] text-sky-300">{sk.slash_command}</div>
                      )}
                      <p className="text-[11px] text-muted-foreground line-clamp-2">{sk.description}</p>
                    </button>
                  );
                })}
              </div>
            )}
          </section>
        </div>
      )}

      {/* SKILL.md Viewer Modal */}
      {inspectedSkill && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`Skill ${inspectedSkill.name}`}
          onClick={() => dispatch({ type: 'inspect_skill', skillId: null })}
          className="fixed inset-0 z-40 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-border bg-card shadow-2xl"
          >
            <div className="flex items-center justify-between border-b border-border px-4 py-3">
              <div className="flex items-center gap-2 min-w-0">
                <BookOpen className="h-4 w-4 text-violet-400 shrink-0" />
                <span className="text-xs font-semibold text-foreground truncate">{inspectedSkill.name}</span>
                {inspectedSkill.slash_command && (
                  <Badge variant="info" className="font-mono text-[10px]">
                    {inspectedSkill.slash_command}
                  </Badge>
                )}
                {inspectedSkill.owner_bot_id === bot.id ? (
                  <Badge variant="default">bot-private</Badge>
                ) : (
                  inspectedSkill.source && <Badge variant="secondary">{inspectedSkill.source}</Badge>
                )}
              </div>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Close skill viewer"
                onClick={() => dispatch({ type: 'inspect_skill', skillId: null })}
              >
                <X className="h-4 w-4" />
              </Button>
            </div>
            <div className="flex-1 overflow-y-auto p-4 space-y-3">
              {inspectedSkill.description && (
                <p className="text-xs text-muted-foreground leading-relaxed">{inspectedSkill.description}</p>
              )}
              {inspectedSkill.tags && inspectedSkill.tags.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {inspectedSkill.tags.map((tg) => (
                    <Badge key={tg} variant="outline" className="text-[10px]">
                      {tg}
                    </Badge>
                  ))}
                </div>
              )}
              <div className="rounded-xl border border-border bg-background/80 p-3.5">
                <div className="mb-2 font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
                  {inspectedSkill.id}/SKILL.md
                </div>
                <pre className="font-mono text-[11.5px] leading-relaxed whitespace-pre-wrap text-foreground/90">
                  {inspectedSkill.body || 'No SKILL.md instructions body available.'}
                </pre>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
