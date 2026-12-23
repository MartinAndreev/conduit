import { useRef, useState } from 'react';
import { AtSign, Paperclip, Send, Slash, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import { t } from '@/lib/i18n';
import type { BotGroupDTO, EffectiveBotProfile, Locale, SlashCommandItem } from '@/lib/types';

export interface PendingAttachment {
  id: string;
  fileName: string;
  mediaType: string;
  sizeBytes: number;
}

export interface ComposerProps {
  placeholder?: string;
  bots: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  slashCommands: SlashCommandItem[];
  disabled?: boolean;
  sending?: boolean;
  attachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSend: (content: string) => void;
  locale: Locale;
  initialValue?: string;
}

export function Composer({
  placeholder,
  bots,
  groups = [],
  slashCommands,
  disabled = false,
  sending = false,
  attachments = [],
  onAttachFile,
  onRemoveAttachment,
  onSend,
  locale,
  initialValue = '',
}: ComposerProps) {
  const [text, setText] = useState(initialValue);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);

  // Detect active `@` mention token or leading `/` slash command token.
  const mentionMatch = text.match(/(?:^|\s)@([a-zA-Z0-9_-]*)$/);
  const slashMatch = text.match(/^\/([a-zA-Z0-9_-]*)$/);

  const mentionCandidates = mentionMatch
    ? [
        ...bots.map((b) => ({ handle: b.handle, label: b.name, sub: b.role })),
        ...groups.map((g) => ({ handle: `@${g.id}`, label: g.name, sub: `group (${g.members.length})` })),
      ].filter((item) => item.handle.toLowerCase().includes(`@${mentionMatch[1].toLowerCase()}`))
    : [];

  const slashCandidates = slashMatch
    ? slashCommands.filter((c) => c.command.toLowerCase().startsWith(`/${slashMatch[1].toLowerCase()}`))
    : [];

  const insertMention = (handle: string) => {
    const updated = text.replace(/(?:^|\s)@([a-zA-Z0-9_-]*)$/, (m) => (m.startsWith(' ') ? ` ${handle} ` : `${handle} `));
    setText(updated);
    textareaRef.current?.focus();
  };

  const insertSlash = (cmd: string) => {
    setText(`${cmd} `);
    textareaRef.current?.focus();
  };

  const submit = () => {
    const trimmed = text.trim();
    if (!trimmed && attachments.length === 0) return;
    onSend(trimmed);
    setText('');
  };

  return (
    <div className="relative border-t border-border bg-panel/70 px-3 py-2.5">
      {/* `@` Mentions Popover */}
      {mentionCandidates.length > 0 && (
        <div
          role="listbox"
          aria-label="Mention suggestions"
          className="absolute bottom-full left-3 right-3 mb-1.5 max-h-48 overflow-y-auto rounded-lg border border-border bg-popover p-1 shadow-xl z-20"
        >
          <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
            Mention bot or group
          </div>
          {mentionCandidates.map((item) => (
            <button
              key={item.handle}
              type="button"
              onClick={() => insertMention(item.handle)}
              className="w-full flex items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-xs hover:bg-accent cursor-pointer"
            >
              <span className="flex items-center gap-1.5">
                <span className="font-mono text-violet-300">{item.handle}</span>
                <span className="text-foreground/90">{item.label}</span>
              </span>
              <Badge variant="secondary" className="text-[9px]">
                {item.sub}
              </Badge>
            </button>
          ))}
        </div>
      )}

      {/* `/` Slash Command Popover */}
      {slashCandidates.length > 0 && (
        <div
          role="listbox"
          aria-label="Slash commands"
          className="absolute bottom-full left-3 right-3 mb-1.5 max-h-52 overflow-y-auto rounded-lg border border-border bg-popover p-1 shadow-xl z-20"
        >
          <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
            Slash commands & skills
          </div>
          {slashCandidates.map((item) => (
            <button
              key={item.command}
              type="button"
              onClick={() => insertSlash(item.command)}
              className="w-full flex items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-xs hover:bg-accent cursor-pointer"
            >
              <div className="min-w-0">
                <span className="font-mono text-sky-300 font-medium">{item.command}</span>
                <span className="ml-2 text-[11px] text-muted-foreground">{item.description}</span>
              </div>
              <Badge variant="outline" className="shrink-0 text-[9px]">
                {item.category}
              </Badge>
            </button>
          ))}
        </div>
      )}

      {/* Pending attachments */}
      {attachments.length > 0 && (
        <div className="mb-2 flex flex-wrap gap-1.5">
          {attachments.map((att) => (
            <span
              key={att.id}
              className="inline-flex items-center gap-1.5 rounded-md border border-border bg-secondary/80 px-2 py-0.5 text-[11px] text-foreground"
            >
              <Paperclip className="h-3 w-3 text-muted-foreground" />
              <span className="max-w-[160px] truncate">{att.fileName}</span>
              {onRemoveAttachment && (
                <button
                  type="button"
                  onClick={() => onRemoveAttachment(att.id)}
                  className="text-muted-foreground hover:text-foreground cursor-pointer"
                  aria-label={`Remove ${att.fileName}`}
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </span>
          ))}
        </div>
      )}

      <div
        className={cn(
          'rounded-lg border border-input bg-background/90 focus-within:ring-1 focus-within:ring-ring transition-shadow',
          disabled && 'opacity-60',
        )}
      >
        <textarea
          ref={textareaRef}
          rows={2}
          disabled={disabled}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              submit();
            }
          }}
          placeholder={placeholder ?? 'Message @bot, @group, or type / for commands... (Enter to send)'}
          className="w-full resize-none bg-transparent px-3 pt-2 pb-1 text-xs text-foreground placeholder:text-muted-foreground/70 focus:outline-none"
        />

        <div className="flex items-center justify-between gap-2 px-2 pb-1.5 pt-0.5">
          <div className="flex items-center gap-0.5">
            <input
              ref={fileInputRef}
              type="file"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file && onAttachFile) onAttachFile(file);
                e.target.value = '';
              }}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              title="Attach file or screenshot"
              aria-label="Attach file"
              disabled={disabled}
              onClick={() => fileInputRef.current?.click()}
            >
              <Paperclip className="h-3.5 w-3.5" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              title="Mention bot (@)"
              aria-label="Insert mention"
              disabled={disabled}
              onClick={() => {
                setText((prev) => (prev && !prev.endsWith(' ') ? `${prev} @` : `${prev}@`));
                textareaRef.current?.focus();
              }}
            >
              <AtSign className="h-3.5 w-3.5" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              title="Slash command (/)"
              aria-label="Insert slash command"
              disabled={disabled}
              onClick={() => {
                setText('/');
                textareaRef.current?.focus();
              }}
            >
              <Slash className="h-3.5 w-3.5" />
            </Button>
          </div>

          <div className="flex items-center gap-2">
            <span className="hidden sm:inline text-[10px] text-muted-foreground/70">Shift+Enter newline</span>
            <Button
              type="button"
              size="sm"
              disabled={disabled || sending || (!text.trim() && attachments.length === 0)}
              onClick={submit}
            >
              <Send className="h-3 w-3" />
              <span>{t(locale, 'action.send')}</span>
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
