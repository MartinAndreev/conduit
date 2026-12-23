import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, Loader2, MessageSquarePlus, Users, X } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { cn } from '@/shared/lib/utils';
import {
  GLOBAL_GROUP_PROJECT_ID,
  isBotEnabledForProject,
  type EffectiveBotProfile,
} from '@/shared/api/types';

export interface CreateChatModalInput {
  projectId: string;
  title: string;
  activeBots: string[];
  defaultAddressing: 'all' | 'default_bot';
  defaultBotId?: string;
}

export interface CreateChatModalProps {
  open: boolean;
  projectId: string;
  projectName?: string;
  bots: EffectiveBotProfile[];
  onClose: () => void;
  onCreate: (input: CreateChatModalInput) => void | Promise<unknown>;
}

export function CreateChatModal({
  open,
  projectId,
  projectName,
  bots,
  onClose,
  onCreate,
}: CreateChatModalProps) {
  const isGlobalGroup = projectId === GLOBAL_GROUP_PROJECT_ID;
  const eligibleBots = useMemo(
    () => bots.filter((b) => isBotEnabledForProject(b, projectId)),
    [bots, projectId],
  );

  const [title, setTitle] = useState('');
  const [selectedBotIds, setSelectedBotIds] = useState<string[]>([]);
  const [defaultAddressing, setDefaultAddressing] = useState<'all' | 'default_bot'>('all');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setTitle('');
    setSelectedBotIds(eligibleBots.map((b) => b.id));
    setDefaultAddressing('all');
    setSubmitting(false);
    setError(null);
  }, [open, projectId, eligibleBots]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, submitting, onClose]);

  if (!open) return null;

  const toggleBot = (botId: string) => {
    setSelectedBotIds((prev) =>
      prev.includes(botId) ? prev.filter((id) => id !== botId) : [...prev, botId],
    );
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = title.trim();
    if (!trimmed) return;
    setSubmitting(true);
    setError(null);
    try {
      await Promise.resolve(
        onCreate({
          projectId,
          title: trimmed,
          activeBots: selectedBotIds,
          defaultAddressing,
          defaultBotId: defaultAddressing === 'default_bot' ? selectedBotIds[0] : undefined,
        }),
      );
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px] p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={isGlobalGroup ? 'Create Group Chat' : 'Create Project Thread'}
        className="w-full max-w-md rounded-xl border border-border bg-panel text-foreground shadow-2xl overflow-hidden"
      >
        <div className="flex items-center justify-between border-b border-border px-4 py-3">
          <div className="flex items-center gap-2">
            {isGlobalGroup ? (
              <Users className="h-4 w-4 text-violet-400" />
            ) : (
              <MessageSquarePlus className="h-4 w-4 text-violet-400" />
            )}
            <div>
              <h2 className="text-sm font-semibold">
                {isGlobalGroup ? 'New Group Chat' : `New Thread — ${projectName || projectId}`}
              </h2>
              <p className="text-[10.5px] text-muted-foreground">
                {isGlobalGroup
                  ? 'Pick the bots you want in this shared chat room'
                  : 'Choose which project bots participate in this thread'}
              </p>
            </div>
          </div>
          <Button size="icon-sm" variant="ghost" onClick={onClose} disabled={submitting} aria-label="Close modal">
            <X className="h-4 w-4" />
          </Button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5 p-4 text-xs">
          {error && (
            <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-[11px] text-destructive">
              {error}
            </div>
          )}

          <div className="space-y-1">
            <label className="block text-[11px] font-medium text-muted-foreground">
              {isGlobalGroup ? 'Room name' : 'Thread title'}
            </label>
            <Input
              autoFocus
              required
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={isGlobalGroup ? 'e.g. Architecture Review, Brainstorm...' : 'e.g. Refactor auth middleware'}
              className="h-8 text-xs bg-background"
            />
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-[11px] font-medium text-muted-foreground">
                Bots in this chat ({selectedBotIds.length}/{eligibleBots.length})
              </label>
              <div className="flex items-center gap-2 text-[10.5px]">
                <button
                  type="button"
                  onClick={() => setSelectedBotIds(eligibleBots.map((b) => b.id))}
                  className="text-primary hover:underline cursor-pointer"
                >
                  All
                </button>
                <button
                  type="button"
                  onClick={() => setSelectedBotIds([])}
                  className="text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  None
                </button>
              </div>
            </div>

            <div className="max-h-52 space-y-1 overflow-y-auto rounded-lg border border-border/70 bg-background/40 p-1.5">
              {eligibleBots.length === 0 ? (
                <div className="py-4 text-center text-[11px] text-muted-foreground">
                  No enabled bots available.
                </div>
              ) : (
                eligibleBots.map((bot) => {
                  const selected = selectedBotIds.includes(bot.id);
                  return (
                    <button
                      key={bot.id}
                      type="button"
                      onClick={() => toggleBot(bot.id)}
                      className={cn(
                        'w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                        selected
                          ? 'bg-primary/15 text-foreground ring-1 ring-primary/35'
                          : 'hover:bg-accent/50 text-muted-foreground',
                      )}
                    >
                      <span
                        className={cn(
                          'flex h-4 w-4 shrink-0 items-center justify-center rounded border',
                          selected
                            ? 'border-primary bg-primary text-primary-foreground'
                            : 'border-border bg-background',
                        )}
                      >
                        {selected && <Check className="h-3 w-3" />}
                      </span>
                      <Avatar label={bot.avatar || bot.name} src={bot.avatar_image || undefined} size="xs" />
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[11.5px] font-medium text-foreground">{bot.name}</div>
                        <div className="truncate font-mono text-[9.5px] text-muted-foreground">
                          {bot.handle} · {bot.role}
                        </div>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </div>

          <div className="space-y-1">
            <label className="block text-[11px] font-medium text-muted-foreground">
              Messages without @mention
            </label>
            <div className="grid grid-cols-2 gap-1.5">
              <button
                type="button"
                onClick={() => setDefaultAddressing('all')}
                className={cn(
                  'rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition-colors cursor-pointer',
                  defaultAddressing === 'all'
                    ? 'border-primary/60 bg-primary/15 text-foreground'
                    : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                )}
              >
                All selected bots
              </button>
              <button
                type="button"
                disabled={selectedBotIds.length === 0}
                onClick={() => setDefaultAddressing('default_bot')}
                className={cn(
                  'rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition-colors cursor-pointer disabled:opacity-45',
                  defaultAddressing === 'default_bot'
                    ? 'border-primary/60 bg-primary/15 text-foreground'
                    : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                )}
              >
                Only when @mentioned / 1st bot
              </button>
            </div>
          </div>

          <div className="flex items-center justify-end gap-2 border-t border-border/70 pt-3">
            <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={submitting}>
              Cancel
            </Button>
            <Button
              type="submit"
              size="sm"
              disabled={submitting || !title.trim() || (isGlobalGroup && selectedBotIds.length === 0)}
            >
              {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              <span>{isGlobalGroup ? 'Create Group Chat' : 'Create Thread'}</span>
            </Button>
          </div>
        </form>
      </div>
    </div>,
    document.body,
  );
}
