import { useEffect, useMemo, useState } from 'react';
import { MessageSquarePlus, Users } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogCloseButton, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Callout } from '@/shared/ui/callout';
import { Checkbox } from '@/shared/ui/checkbox';
import { EmptyState } from '@/shared/ui/empty-state';
import { Field } from '@/shared/ui/field';
import { RadioGroup, RadioGroupItem } from '@/shared/ui/radio-group';
import { Spinner } from '@/shared/ui/spinner';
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

  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent dismissible={!submitting} closeOnOutsideClick={false} className="bg-panel text-foreground">
        <div className="flex items-center justify-between border-b border-border px-4 py-3">
          <div className="flex items-center gap-2">
            {isGlobalGroup ? (
              <Users className="h-4 w-4 text-violet-400" />
            ) : (
              <MessageSquarePlus className="h-4 w-4 text-violet-400" />
            )}
            <div>
              <DialogTitle>
                {isGlobalGroup ? 'New Group Chat' : `New Thread — ${projectName || projectId}`}
              </DialogTitle>
              <DialogDescription className="text-[10.5px] leading-normal">
                {isGlobalGroup
                  ? 'Pick the bots you want in this shared chat room'
                  : 'Choose which project bots participate in this thread'}
              </DialogDescription>
            </div>
          </div>
          <DialogCloseButton label="Close modal" disabled={submitting} />
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5 p-4 text-xs">
          {error && (
            <Callout tone="danger">{error}</Callout>
          )}

          <Field label={isGlobalGroup ? 'Room name' : 'Thread title'}>
            <Input
              autoFocus
              required
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={isGlobalGroup ? 'e.g. Architecture Review, Brainstorm...' : 'e.g. Refactor auth middleware'}
              className="h-8 text-xs bg-background"
            />
          </Field>

          <Field
            group
            label={`Bots in this chat (${selectedBotIds.length}/${eligibleBots.length})`}
            action={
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
            }
          >

            <div className="max-h-52 space-y-1 overflow-y-auto rounded-lg border border-border/70 bg-background/40 p-1.5">
              {eligibleBots.length === 0 ? (
                <EmptyState>No enabled bots available.</EmptyState>
              ) : (
                eligibleBots.map((bot) => {
                  const selected = selectedBotIds.includes(bot.id);
                  return (
                    <label
                      key={bot.id}
                      className={cn(
                        'w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                        selected
                          ? 'bg-primary/15 text-foreground ring-1 ring-primary/35'
                          : 'hover:bg-accent/50 text-muted-foreground',
                      )}
                    >
                      <Checkbox checked={selected} onCheckedChange={() => toggleBot(bot.id)} />
                      <Avatar label={bot.avatar || bot.name} src={bot.avatar_image || undefined} size="xs" />
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[11.5px] font-medium text-foreground">{bot.name}</div>
                        <div className="truncate font-mono text-[9.5px] text-muted-foreground">
                          {bot.handle} · {bot.role}
                        </div>
                      </div>
                    </label>
                  );
                })
              )}
            </div>
          </Field>

          <Field label="Messages without @mention">
            <RadioGroup
              variant="boxes"
              value={defaultAddressing}
              onValueChange={(value) => setDefaultAddressing(value as typeof defaultAddressing)}
            >
              <RadioGroupItem value="all">All selected bots</RadioGroupItem>
              <RadioGroupItem value="default_bot" disabled={selectedBotIds.length === 0}>
                Only when @mentioned / 1st bot
              </RadioGroupItem>
            </RadioGroup>
          </Field>

          <div className="flex items-center justify-end gap-2 border-t border-border/70 pt-3">
            <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={submitting}>
              Cancel
            </Button>
            <Button
              type="submit"
              size="sm"
              disabled={submitting || !title.trim() || (isGlobalGroup && selectedBotIds.length === 0)}
            >
              {submitting && <Spinner />}
              <span>{isGlobalGroup ? 'Create Group Chat' : 'Create Thread'}</span>
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
