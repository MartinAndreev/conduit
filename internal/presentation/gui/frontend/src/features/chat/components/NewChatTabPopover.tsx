import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, Loader2, Lock, Plus, Users } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { cn } from '@/shared/lib/utils';
import type { EffectiveBotProfile } from '@/shared/api/types';

export interface NewChatTabPopoverProps {
  bots: EffectiveBotProfile[];
  onOpenDM: (botId: string) => void;
  onCreateMultiBotChat?: (title: string, botIds: string[]) => void | Promise<unknown>;
}

export function NewChatTabPopover({
  bots,
  onOpenDM,
  onCreateMultiBotChat,
}: NewChatTabPopoverProps) {
  const [open, setOpen] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [roomName, setRoomName] = useState('');
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const [coords, setCoords] = useState<{ left: number; top: number } | null>(null);

  useEffect(() => {
    if (!open) {
      setCoords(null);
      return;
    }
    setSelectedIds([]);
    setRoomName('');
    setError(null);
    const rect = triggerRef.current?.getBoundingClientRect();
    if (rect) {
      const maxLeft = Math.max(8, window.innerWidth - 296);
      setCoords({ left: Math.min(Math.max(8, rect.left), maxLeft), top: rect.bottom + 6 });
    }
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      if (!creating) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !creating) setOpen(false);
    };
    document.addEventListener('mousedown', onOutside);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onOutside);
      document.removeEventListener('keydown', onKey);
    };
  }, [open, creating]);

  const toggleBot = (botId: string) => {
    setSelectedIds((prev) =>
      prev.includes(botId) ? prev.filter((id) => id !== botId) : [...prev, botId],
    );
  };

  const selectedBots = bots.filter((b) => selectedIds.includes(b.id));
  const autoTitle = selectedBots.map((b) => b.name).join(', ');

  const handleStart = async () => {
    if (selectedIds.length === 0) return;
    if (selectedIds.length === 1) {
      onOpenDM(selectedIds[0]);
      setOpen(false);
      return;
    }
    if (!onCreateMultiBotChat) return;
    setCreating(true);
    setError(null);
    try {
      const title = roomName.trim() || autoTitle;
      await Promise.resolve(onCreateMultiBotChat(title, selectedIds));
      setOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setCreating(false);
    }
  };

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-label="New chat tab with 1 or more bots"
        title="Start DM (1 bot) or Group Chat (2+ bots)"
        className={cn(
          'inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md border transition-colors cursor-pointer',
          open
            ? 'border-primary/50 bg-accent text-foreground'
            : 'border-border/70 bg-background/60 text-muted-foreground hover:bg-accent hover:text-foreground',
        )}
      >
        <Plus className="h-3.5 w-3.5" />
      </button>

      {open &&
        coords &&
        createPortal(
          <div
            ref={menuRef}
            role="dialog"
            aria-label="Start new chat with bots"
            style={{ left: coords.left, top: coords.top }}
            className="fixed z-50 w-72 rounded-xl border border-border bg-popover text-popover-foreground shadow-2xl overflow-hidden"
          >
            <div className="border-b border-border/80 bg-panel/70 px-3 py-2">
              <div className="text-xs font-semibold text-foreground">New chat</div>
              <div className="text-[10px] text-muted-foreground">
                Pick 1 bot for Private DM, or 2+ bots for a Group Chat
              </div>
            </div>

            {error && (
              <div className="border-b border-destructive/30 bg-destructive/10 px-3 py-1.5 text-[10.5px] text-destructive">
                {error}
              </div>
            )}

            <div className="max-h-56 space-y-1 overflow-y-auto p-2">
              {bots.length === 0 ? (
                <div className="py-3 text-center text-[11px] text-muted-foreground">
                  No enabled bots available.
                </div>
              ) : (
                bots.map((bot) => {
                  const checked = selectedIds.includes(bot.id);
                  return (
                    <button
                      key={bot.id}
                      type="button"
                      disabled={creating}
                      onClick={() => toggleBot(bot.id)}
                      className={cn(
                        'w-full flex items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-left transition-colors cursor-pointer',
                        checked
                          ? 'bg-primary/15 text-foreground ring-1 ring-primary/35'
                          : 'hover:bg-accent/60 text-foreground/90',
                      )}
                    >
                      <span className="flex items-center gap-2 min-w-0">
                        <span
                          className={cn(
                            'flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors',
                            checked
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'border-border bg-background',
                          )}
                        >
                          {checked && <Check className="h-3 w-3" />}
                        </span>
                        <Avatar
                          label={bot.avatar || bot.name}
                          src={bot.avatar_image || undefined}
                          size="xs"
                        />
                        <span className="truncate text-[11.5px] font-medium">{bot.name}</span>
                      </span>
                      <span className="font-mono text-[10px] text-muted-foreground shrink-0">
                        {bot.handle}
                      </span>
                    </button>
                  );
                })
              )}
            </div>

            {selectedIds.length >= 2 && (
              <div className="border-t border-border/70 px-2.5 py-2 space-y-1 bg-background/40">
                <label className="block text-[10px] font-medium text-muted-foreground">
                  Group chat name (optional)
                </label>
                <Input
                  value={roomName}
                  onChange={(e) => setRoomName(e.target.value)}
                  placeholder={autoTitle}
                  className="h-7 text-[11.5px] bg-background"
                />
              </div>
            )}

            <div className="flex items-center justify-between gap-2 border-t border-border/80 bg-panel/50 px-2.5 py-2">
              <span className="text-[10.5px] text-muted-foreground">
                {selectedIds.length === 0
                  ? 'Select bots'
                  : selectedIds.length === 1
                    ? 'Private 1:1 DM'
                    : `${selectedIds.length} bots selected`}
              </span>
              <Button
                size="sm"
                disabled={
                  creating ||
                  selectedIds.length === 0 ||
                  (selectedIds.length >= 2 && !onCreateMultiBotChat)
                }
                onClick={() => void handleStart()}
                className="h-7 px-2.5 text-[11px]"
              >
                {creating ? (
                  <Loader2 className="h-3 w-3 animate-spin" />
                ) : selectedIds.length >= 2 ? (
                  <Users className="h-3 w-3" />
                ) : (
                  <Lock className="h-3 w-3" />
                )}
                <span>
                  {selectedIds.length >= 2
                    ? `Start Group (${selectedIds.length})`
                    : selectedIds.length === 1
                      ? `DM ${selectedBots[0]?.name ?? ''}`
                      : 'Start'}
                </span>
              </Button>
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}
