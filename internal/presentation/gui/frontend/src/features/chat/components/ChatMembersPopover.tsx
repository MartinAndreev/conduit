import { useId, useState } from 'react';
import { Check, FolderMinus, FolderPlus, Plus, Users } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Callout } from '@/shared/ui/callout';
import { Checkbox } from '@/shared/ui/checkbox';
import { EmptyState } from '@/shared/ui/empty-state';
import { RadioGroup, RadioGroupItem } from '@/shared/ui/radio-group';
import { Spinner } from '@/shared/ui/spinner';
import { cn } from '@/shared/lib/utils';
import { useActionFeedback } from '@/shared/lib/useActionFeedback';
import {
  isBotEnabledForProject,
  type EffectiveBotProfile,
  type ThreadSettingsDTO,
  type UpdateThreadSettingsPayload,
} from '@/shared/api/types';

export interface ChatMembersPopoverProps {
  projectId?: string;
  projectName?: string;
  bots: EffectiveBotProfile[];
  threadSettings?: ThreadSettingsDTO | null;
  onUpdateThreadSettings?: (payload: UpdateThreadSettingsPayload) => void | Promise<unknown>;
  onToggleBotInProject?: (bot: EffectiveBotProfile, projectId: string, include: boolean) => void | Promise<unknown>;
}

export function ChatMembersPopover({
  projectId,
  projectName,
  bots,
  threadSettings,
  onUpdateThreadSettings,
  onToggleBotInProject,
}: ChatMembersPopoverProps) {
  const [open, setOpen] = useState(false);
  const addressingLabelId = useId();
  const feedback = useActionFeedback(1800);

  const projectBots = bots.filter((b) => isBotEnabledForProject(b, projectId));
  const excludedFromProject = projectId
    ? bots.filter((b) => b.enabled && !isBotEnabledForProject(b, projectId))
    : [];

  const activeSet = new Set<string>(
    threadSettings?.active_bots && threadSettings.active_bots.length > 0
      ? threadSettings.active_bots
      : projectBots.map((b) => b.id),
  );
  const activeCount = projectBots.filter((b) => activeSet.has(b.id)).length;
  const addressing = threadSettings?.default_addressing === 'default_bot' ? 'default_bot' : 'all';
  const defaultBotId = threadSettings?.default_bot_id || projectBots[0]?.id || '';

  const toggleThreadBot = (botId: string) => {
    if (!onUpdateThreadSettings) return;
    const next = new Set(activeSet);
    if (next.has(botId)) {
      next.delete(botId);
    } else {
      next.add(botId);
    }
    const nextList = projectBots.map((b) => b.id).filter((id) => next.has(id));
    void feedback.run(() =>
      onUpdateThreadSettings({
        active_bots: nextList,
        replace_active_bots: true,
      }),
    );
  };

  const setAddressing = (mode: 'all' | 'default_bot', nextDefaultBot?: string) => {
    if (!onUpdateThreadSettings) return;
    void feedback.run(() =>
      onUpdateThreadSettings({
        default_addressing: mode,
        default_bot_id: mode === 'default_bot' ? nextDefaultBot ?? defaultBotId : '',
      }),
    );
  };

  const handleToggleProjectBot = (bot: EffectiveBotProfile, include: boolean) => {
    if (!onToggleBotInProject || !projectId) return;
    void feedback.run(async () => {
      await onToggleBotInProject(bot, projectId, include);
      if (!include && onUpdateThreadSettings && activeSet.has(bot.id)) {
        const nextList = projectBots
          .map((b) => b.id)
          .filter((id) => id !== bot.id && activeSet.has(id));
        await onUpdateThreadSettings({
          active_bots: nextList,
          replace_active_bots: true,
        });
      }
    });
  };

  const activeBotList = projectBots.filter((b) => activeSet.has(b.id));

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label="Manage chat & project bots"
        title="Manage chat members & routing"
        className={cn(
          'inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-[11px] transition-colors cursor-pointer',
          open
            ? 'border-primary/50 bg-accent text-foreground'
            : 'border-border/70 bg-background/60 text-muted-foreground hover:bg-accent/60 hover:text-foreground',
        )}
      >
        {activeBotList.length > 0 ? (
          <span className="flex items-center gap-1">
            {activeBotList.slice(0, 4).map((b) => (
              <span
                key={b.id}
                className="inline-flex h-5 w-5 shrink-0 items-center justify-center overflow-hidden rounded-full bg-panel ring-1 ring-border/80"
                title={b.name}
              >
                {b.avatar_image ? (
                  <img src={b.avatar_image} alt={b.name} className="h-full w-full object-cover" />
                ) : (
                  <span className="text-[9px] font-semibold text-violet-200 leading-none">
                    {(b.avatar || b.name).slice(0, 2).toUpperCase()}
                  </span>
                )}
              </span>
            ))}
            {activeBotList.length > 4 && (
              <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-accent/80 px-1 text-[9.5px] font-mono text-muted-foreground">
                +{activeBotList.length - 4}
              </span>
            )}
          </span>
        ) : (
          <Users className="h-3.5 w-3.5 text-violet-400" />
        )}
        <Plus className="h-3 w-3 opacity-75" />
      </PopoverTrigger>

      <PopoverContent
        align="end"
        aria-label="Group chat members and project bots"
        className="w-80 rounded-xl shadow-2xl"
      >
        {/* Popover Header + Save Status */}
        <div className="flex items-center justify-between border-b border-border/80 bg-panel/70 px-3 py-2">
          <div className="min-w-0">
            <div className="text-xs font-semibold text-foreground">Group Chat Members</div>
            {projectName && (
              <div className="truncate text-[10px] text-muted-foreground">Project: {projectName}</div>
            )}
          </div>
          <div className="flex items-center gap-1.5 text-[10.5px]">
            {feedback.status === 'saving' && (
              <span className="inline-flex items-center gap-1 text-muted-foreground">
                <Spinner size="sm" />
                Saving…
              </span>
            )}
            {feedback.status === 'saved' && (
              <span className="inline-flex items-center gap-1 text-emerald-400 font-medium">
                <Check className="h-3 w-3" />
                Saved
              </span>
            )}
          </div>
        </div>

        {feedback.status === 'error' && feedback.error && (
          <Callout tone="danger" variant="banner">
            {feedback.error}
          </Callout>
        )}

        {/* Section 1: Active bots in this thread group chat */}
        <div className="p-2.5 space-y-1.5 max-h-60 overflow-y-auto">
          <div className="flex items-center justify-between px-1">
            <span className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
              In this group chat ({activeCount}/{projectBots.length})
            </span>
            {onUpdateThreadSettings && projectBots.length > 0 && (
              <button
                type="button"
                disabled={feedback.status === 'saving'}
                onClick={() =>
                  void feedback.run(() =>
                    onUpdateThreadSettings({
                      active_bots: projectBots.map((b) => b.id),
                      replace_active_bots: true,
                    }),
                  )
                }
                className="text-[10px] text-primary hover:underline cursor-pointer"
              >
                Select all
              </button>
            )}
          </div>

          {projectBots.length === 0 ? (
            <EmptyState bordered>No enabled bots in this project.</EmptyState>
          ) : (
            projectBots.map((bot) => {
              const inChat = activeSet.has(bot.id);
              return (
                <div
                  key={bot.id}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border/60 bg-background/50 px-2 py-1.5"
                >
                  <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 has-disabled:cursor-default">
                    <Checkbox checked={inChat} onCheckedChange={() => toggleThreadBot(bot.id)} disabled={!onUpdateThreadSettings || feedback.status === 'saving'} />
                    <Avatar label={bot.avatar || bot.name} src={bot.avatar_image || undefined} size="xs" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-[11.5px] font-medium text-foreground">{bot.name}</div>
                      <div className="truncate font-mono text-[9.5px] text-muted-foreground">
                        {bot.handle} · {bot.role}
                      </div>
                    </div>
                  </label>

                  {onToggleBotInProject && projectId && (
                    <button
                      type="button"
                      disabled={feedback.status === 'saving'}
                      onClick={() => handleToggleProjectBot(bot, false)}
                      title={`Remove ${bot.name} from this project`}
                      aria-label={`Remove ${bot.name} from project`}
                      className="rounded p-1 text-muted-foreground hover:bg-destructive/15 hover:text-destructive transition-colors cursor-pointer shrink-0"
                    >
                      <FolderMinus className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              );
            })
          )}

          {/* Excluded bots for this project (1-click restore) */}
          {excludedFromProject.length > 0 && onToggleBotInProject && projectId && (
            <div className="pt-2 space-y-1">
              <div className="px-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Removed from this project ({excludedFromProject.length})
              </div>
              {excludedFromProject.map((bot) => (
                <div
                  key={bot.id}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border/50 bg-background/25 px-2 py-1.5 opacity-75"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <Avatar label={bot.avatar || bot.name} src={bot.avatar_image || undefined} size="xs" />
                    <div className="min-w-0">
                      <div className="truncate text-[11px] text-muted-foreground">{bot.name}</div>
                      <div className="truncate font-mono text-[9.5px] text-muted-foreground/70">
                        {bot.handle}
                      </div>
                    </div>
                  </div>
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={feedback.status === 'saving'}
                    onClick={() => handleToggleProjectBot(bot, true)}
                    className="h-6 px-2 text-[10px] gap-1 shrink-0"
                  >
                    <FolderPlus className="h-3 w-3 text-emerald-400" />
                    <span>Add</span>
                  </Button>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Section 2: Default addressing when no @mention is typed */}
        {onUpdateThreadSettings && (
          <div className="border-t border-border/80 bg-panel/40 px-3 py-2.5 space-y-2">
            <div
              id={addressingLabelId}
              className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground"
            >
              Messages without @mention
            </div>
            <RadioGroup
              variant="boxes"
              aria-labelledby={addressingLabelId}
              value={addressing}
              disabled={feedback.status === 'saving'}
              onValueChange={(value) =>
                value === 'all' ? setAddressing('all') : setAddressing('default_bot', defaultBotId)
              }
              className="text-[10.5px]"
            >
              <RadioGroupItem value="all">All active bots</RadioGroupItem>
              <RadioGroupItem value="default_bot" disabled={projectBots.length === 0}>
                Single default bot
              </RadioGroupItem>
            </RadioGroup>
            {addressing === 'default_bot' && projectBots.length > 0 && (
              <div className="flex flex-wrap gap-1 pt-0.5">
                {projectBots.map((bot) => (
                  <Badge
                    key={bot.id}
                    variant={defaultBotId === bot.id ? 'default' : 'outline'}
                    onClick={() => setAddressing('default_bot', bot.id)}
                    className="cursor-pointer text-[10px]"
                  >
                    {bot.handle}
                  </Badge>
                ))}
              </div>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
