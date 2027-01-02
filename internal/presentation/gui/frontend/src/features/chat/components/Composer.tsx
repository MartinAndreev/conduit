import { useCallback, useEffect, useRef, type ClipboardEvent, type DragEvent } from 'react';
import { AtSign, Loader2, Mic, MicOff, Paperclip, Send, Slash, Square, Volume2, VolumeX, X } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Badge } from '@/shared/ui/badge';
import { HintTooltip } from '@/shared/ui/tooltip';
import { useComposerState } from '@/features/chat';
import { useVoiceDictation } from '@/features/voice';
import { useSentHistory } from '../hooks/useSentHistory';
import { keepDraft, readDraft } from '../lib/composerDrafts';
import { onComposeRequest, takeComposeRequest } from '../lib/composeRequest';
import { ModelSwitcherPopover, type ModelSwitcherPopoverProps } from './ModelSwitcherPopover';
import { ContextWindowPopover, type ContextWindowPopoverProps } from './ContextWindowPopover';
import type { DaemonTransport } from '@/shared/api/http';
import { cn } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import type { BotGroupDTO, EffectiveBotProfile, Locale, SlashCommandItem } from '@/shared/api/types';

export interface PendingAttachment {
  id: string;
  fileName: string;
  mediaType: string;
  sizeBytes: number;
  previewUrl?: string;
}

export interface ComposerProps {
  placeholder?: string;
  suggestedPrompt?: string;
  onDismissSuggestion?: () => void;
  bots: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  slashCommands: SlashCommandItem[];
  disabled?: boolean;
  sending?: boolean;
  isGenerating?: boolean;
  stopping?: boolean;
  onStop?: () => void;
  attachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSend: (content: string) => void;
  modelSwitcher?: ModelSwitcherPopoverProps;
  contextWindow?: ContextWindowPopoverProps;
  transport?: DaemonTransport | null;
  locale: Locale;
  initialValue?: string;
  /** Names the chat whose unsent text is kept while the composer is closed. */
  draftKey?: string;
  /** Messages that the user sent in this chat, oldest first. */
  sentMessages?: string[];
}

const NO_MESSAGES: string[] = [];

function ComposerVoiceControls({
  transport,
  disabled,
  onTranscript,
}: {
  transport: DaemonTransport;
  disabled: boolean;
  onTranscript: (text: string) => void;
}) {
  const voice = useVoiceDictation(transport, onTranscript);
  if (!voice.enabled) return null;

  return (
    <>
      {(voice.speaking || voice.queueDepth > 0) && (
        <div className="inline-flex items-center gap-1 rounded-md border border-violet-500/40 bg-violet-500/10 px-1.5 py-0.5 text-[10.5px] text-violet-200">
          <Volume2 className="h-3 w-3 animate-pulse shrink-0" />
          <span className="hidden sm:inline truncate max-w-[90px]">
            {voice.activeBotId ? `@${voice.activeBotId}` : 'Speaking'}
            {voice.queueDepth > 0 ? ` +${voice.queueDepth}` : ''}
          </span>
          <button
            type="button"
            onClick={voice.toggleMute}
            aria-label={voice.muted ? 'Unmute voice' : 'Mute voice'}
            className="rounded p-0.5 hover:bg-violet-500/20 cursor-pointer"
          >
            {voice.muted ? <VolumeX className="h-3 w-3" /> : <Volume2 className="h-3 w-3" />}
          </button>
          <button
            type="button"
            onClick={voice.stopSpeaking}
            aria-label="Stop speaking"
            className="rounded p-0.5 hover:bg-violet-500/20 cursor-pointer"
          >
            <Square className="h-2.5 w-2.5 fill-current" />
          </button>
        </div>
      )}
      <HintTooltip
        label={
          voice.recording
            ? 'Stop dictation and transcribe'
            : voice.transcribing
              ? 'Transcribing speech…'
              : 'Dictate message (Experimental Voice)'
        }
        side="top"
      >
        <Button
          type="button"
          size="icon-sm"
          variant={voice.recording ? 'destructive' : 'ghost'}
          disabled={disabled || voice.transcribing}
          onClick={() => void voice.toggleRecording()}
          aria-label={voice.recording ? 'Stop dictation' : 'Start voice dictation'}
          className={cn('h-9 w-9 sm:h-7 sm:w-7', voice.recording && 'animate-pulse')}
        >
          {voice.transcribing ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : voice.recording ? (
            <MicOff className="h-3.5 w-3.5" />
          ) : (
            <Mic className="h-3.5 w-3.5" />
          )}
        </Button>
      </HintTooltip>
    </>
  );
}

export function Composer({
  placeholder,
  suggestedPrompt = '',
  onDismissSuggestion,
  bots,
  groups = [],
  slashCommands,
  disabled = false,
  sending = false,
  isGenerating = false,
  stopping = false,
  onStop,
  attachments = [],
  onAttachFile,
  onRemoveAttachment,
  onSend,
  modelSwitcher,
  contextWindow,
  transport = null,
  locale,
  initialValue = '',
  draftKey,
  sentMessages = NO_MESSAGES,
}: ComposerProps) {
  const [state, dispatch] = useComposerState(initialValue || readDraft(draftKey));
  const recallSent = useSentHistory(sentMessages);
  const { text, activeIndex, popoverDismissed } = state;
  const textRef = useRef(text);
  textRef.current = text;
  const containerRef = useRef<HTMLDivElement>(null);
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => keepDraft(draftKey, text), [draftKey, text]);

  // A kept draft can have several lines.
  useEffect(() => {
    const el = textareaRef.current;
    if (!el?.value) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
  }, []);

  const handleVoiceTranscript = useCallback(
    (transcript: string) => {
      const cur = textRef.current;
      const next = cur.trim() ? `${cur.trimEnd()} ${transcript}` : transcript;
      dispatch({ type: 'set_text', text: next });
      textareaRef.current?.focus();
    },
    [dispatch],
  );

  useEffect(() => {
    const take = () => {
      const added = takeComposeRequest();
      if (added === null) return;
      const next = textRef.current.trim() ? `${textRef.current.trimEnd()}\n\n${added}` : added;
      textRef.current = next;
      dispatch({ type: 'set_text', text: next });
      // After the text is in the field, so that its height is right.
      requestAnimationFrame(() => {
        const el = textareaRef.current;
        if (!el) return;
        el.focus();
        el.setSelectionRange(next.length, next.length);
        el.style.height = 'auto';
        el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
      });
    };
    take();
    return onComposeRequest(take);
  }, [dispatch]);

  // Detect active `@` mention token or leading `/` slash command token.
  const mentionMatch = !popoverDismissed ? text.match(/(?:^|\s)@([a-zA-Z0-9_-]*)$/) : null;
  const slashMatch = !popoverDismissed ? text.match(/^\/([a-zA-Z0-9_-]*)$/) : null;

  const mentionCandidates = mentionMatch
    ? [
        ...bots.map((b) => ({ handle: b.handle, label: b.name, sub: b.role })),
        ...groups.map((g) => ({ handle: `@${g.id}`, label: g.name, sub: `group (${g.members.length})` })),
      ].filter((item) => item.handle.toLowerCase().includes(`@${mentionMatch[1].toLowerCase()}`))
    : [];

  const slashCandidates = slashMatch
    ? slashCommands.filter((c) => c.command.toLowerCase().startsWith(`/${slashMatch[1].toLowerCase()}`))
    : [];

  const activePopover: 'mention' | 'slash' | null =
    mentionCandidates.length > 0 ? 'mention' : slashCandidates.length > 0 ? 'slash' : null;
  const activeCount =
    activePopover === 'mention'
      ? mentionCandidates.length
      : activePopover === 'slash'
        ? slashCandidates.length
        : 0;
  const clampedIndex = activeCount > 0 ? Math.min(activeIndex, activeCount - 1) : 0;

  // Keep keyboard-selected autocomplete item scrolled into view.
  useEffect(() => {
    if (!activePopover) return;
    const el = optionRefs.current[clampedIndex];
    if (el && typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'nearest' });
    }
  }, [activePopover, clampedIndex]);

  // Dismiss `@` / `/` popover when clicking anywhere outside the composer.
  useEffect(() => {
    if (!activePopover) return;
    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (containerRef.current && target && !containerRef.current.contains(target)) {
        dispatch({ type: 'dismiss_popover' });
      }
    };
    document.addEventListener('pointerdown', handlePointerDown, true);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown, true);
    };
  }, [activePopover, dispatch]);

  const insertMention = (handle: string) => {
    const updated = text.replace(/(?:^|\s)@([a-zA-Z0-9_-]*)$/, (m) => (m.startsWith(' ') ? ` ${handle} ` : `${handle} `));
    dispatch({ type: 'set_text', text: updated });
    textareaRef.current?.focus();
  };

  const insertSlash = (cmd: string) => {
    dispatch({ type: 'set_text', text: `${cmd} ` });
    textareaRef.current?.focus();
  };

  const submit = () => {
    const trimmed = text.trim();
    if (!trimmed && attachments.length === 0) return;
    onSend(trimmed);
    dispatch({ type: 'clear' });
    if (textareaRef.current) {
      textareaRef.current.style.height = '';
    }
  };

  const showGhostSuggestion = Boolean(
    suggestedPrompt && text.length === 0 && !activePopover && !disabled && !isGenerating,
  );

  const acceptSuggestedPrompt = useCallback(() => {
    if (!suggestedPrompt) return;
    dispatch({ type: 'set_text', text: suggestedPrompt });
    onDismissSuggestion?.();
    requestAnimationFrame(() => {
      const el = textareaRef.current;
      if (!el) return;
      el.focus();
      el.setSelectionRange(suggestedPrompt.length, suggestedPrompt.length);
      el.style.height = 'auto';
      el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
    });
  }, [dispatch, onDismissSuggestion, suggestedPrompt]);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (activePopover && activeCount > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        dispatch({ type: 'move_selection', delta: 1, count: activeCount });
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        dispatch({ type: 'move_selection', delta: -1, count: activeCount });
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        dispatch({ type: 'dismiss_popover' });
        return;
      }
      if ((e.key === 'Enter' && !e.shiftKey) || e.key === 'Tab') {
        e.preventDefault();
        if (activePopover === 'mention') {
          insertMention(mentionCandidates[clampedIndex].handle);
        } else {
          insertSlash(slashCandidates[clampedIndex].command);
        }
        return;
      }
    }

    if (showGhostSuggestion) {
      if (e.key === 'Tab' || e.key === 'ArrowRight') {
        e.preventDefault();
        acceptSuggestedPrompt();
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        onDismissSuggestion?.();
        return;
      }
    }

    const el = e.currentTarget;
    if (
      (e.key === 'ArrowUp' || e.key === 'ArrowDown') &&
      !(e.shiftKey || e.altKey || e.ctrlKey || e.metaKey || e.nativeEvent.isComposing) &&
      el.selectionStart === el.selectionEnd
    ) {
      const recalled = recallSent(e.key, text, el.selectionStart);
      if (recalled !== null) {
        e.preventDefault();
        dispatch({ type: 'set_text', text: recalled });
        // The arrows belong to the history now, not to a list for "/" or "@".
        dispatch({ type: 'dismiss_popover' });
        requestAnimationFrame(() => {
          el.setSelectionRange(recalled.length, recalled.length);
          el.style.height = 'auto';
          el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
        });
        return;
      }
    }

    if (e.key === 'Enter' && !e.shiftKey) {
      const isCoarsePointer =
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function' &&
        window.matchMedia('(pointer: coarse)').matches;
      if (isCoarsePointer) {
        return;
      }
      e.preventDefault();
      submit();
    }
  };

  const handlePaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    if (!onAttachFile || disabled) return;
    const clipboard = e.clipboardData;
    if (!clipboard) return;

    const extracted: File[] = [];
    if (clipboard.items && clipboard.items.length > 0) {
      for (const item of Array.from(clipboard.items)) {
        if (item.kind === 'file') {
          const f = item.getAsFile();
          if (f) extracted.push(f);
        }
      }
    } else if (clipboard.files && clipboard.files.length > 0) {
      extracted.push(...Array.from(clipboard.files));
    }

    if (extracted.length === 0) return;
    e.preventDefault();
    const now = Date.now();
    extracted.forEach((file, idx) => {
      const hasName = Boolean(file.name && file.name !== 'image.png' && file.name !== 'blob');
      if (hasName) {
        onAttachFile(file);
        return;
      }
      const ext = file.type === 'image/jpeg' ? 'jpg' : file.type === 'image/webp' ? 'webp' : file.type === 'image/gif' ? 'gif' : 'png';
      const named = new File([file], `pasted-image-${now + idx}.${ext}`, {
        type: file.type || 'image/png',
      });
      onAttachFile(named);
    });
  };

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    if (!onAttachFile || disabled) return;
    const files = Array.from(e.dataTransfer?.files ?? []);
    if (files.length === 0) return;
    e.preventDefault();
    for (const file of files) {
      onAttachFile(file);
    }
  };

  const imageAttachments = attachments.filter((a) => a.mediaType.startsWith('image/') && a.previewUrl);
  const fileAttachments = attachments.filter((a) => !(a.mediaType.startsWith('image/') && a.previewUrl));

  return (
    <div
      ref={containerRef}
      onDragOver={(e) => {
        if (onAttachFile && !disabled) e.preventDefault();
      }}
      onDrop={handleDrop}
      className="relative border-t border-border bg-panel/70 px-3 py-2.5"
    >
      {/* `@` Mentions Popover */}
      {activePopover === 'mention' && (
        <div
          role="listbox"
          aria-label="Mention suggestions"
          className="absolute bottom-full left-3 right-3 mb-1.5 flex flex-col overflow-hidden rounded-lg border border-border bg-popover shadow-xl z-20"
        >
          <div className="shrink-0 flex items-center justify-between border-b border-border/60 bg-panel/90 px-3 py-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
            <span>Mention bot or group</span>
            <span className="font-mono text-[9.5px] font-normal lowercase opacity-75">↑↓ · enter/tab · esc</span>
          </div>
          <div className="max-h-48 overflow-y-auto p-1">
            {mentionCandidates.map((item, idx) => {
              const selected = idx === clampedIndex;
              return (
                <button
                  key={item.handle}
                  ref={(el) => {
                    optionRefs.current[idx] = el;
                  }}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onMouseEnter={() => dispatch({ type: 'set_active_index', index: idx })}
                  onClick={() => insertMention(item.handle)}
                  className={cn(
                    'w-full flex items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-xs cursor-pointer transition-colors scroll-my-1',
                    selected ? 'bg-accent text-foreground' : 'hover:bg-accent/60',
                  )}
                >
                  <span className="flex items-center gap-1.5">
                    <span className="font-mono text-violet-300">{item.handle}</span>
                    <span className="text-foreground/90">{item.label}</span>
                  </span>
                  <Badge variant="secondary" className="text-[9px]">
                    {item.sub}
                  </Badge>
                </button>
              );
            })}
          </div>
        </div>
      )}

      {/* `/` Slash Command Popover */}
      {activePopover === 'slash' && (
        <div
          role="listbox"
          aria-label="Slash commands"
          className="absolute bottom-full left-3 right-3 mb-1.5 flex flex-col overflow-hidden rounded-lg border border-border bg-popover shadow-xl z-20"
        >
          <div className="shrink-0 flex items-center justify-between border-b border-border/60 bg-panel/90 px-3 py-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
            <span>Slash commands &amp; skills</span>
            <span className="font-mono text-[9.5px] font-normal lowercase opacity-75">↑↓ · enter/tab · esc</span>
          </div>
          <div className="max-h-52 overflow-y-auto p-1">
            {slashCandidates.map((item, idx) => {
              const selected = idx === clampedIndex;
              return (
                <button
                  key={item.command}
                  ref={(el) => {
                    optionRefs.current[idx] = el;
                  }}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onMouseEnter={() => dispatch({ type: 'set_active_index', index: idx })}
                  onClick={() => insertSlash(item.command)}
                  className={cn(
                    'w-full flex items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-xs cursor-pointer transition-colors scroll-my-1',
                    selected ? 'bg-accent text-foreground' : 'hover:bg-accent/60',
                  )}
                >
                  <div className="min-w-0">
                    <span className="font-mono text-sky-300 font-medium">{item.command}</span>
                    <span className="ml-2 text-[11px] text-muted-foreground">{item.description}</span>
                  </div>
                  <Badge variant="outline" className="shrink-0 text-[9px]">
                    {item.category}
                  </Badge>
                </button>
              );
            })}
          </div>
        </div>
      )}

      {/* Pending attachments: Orca-style thumbnail cards for images + pills for files */}
      {attachments.length > 0 && (
        <div className="mb-2 space-y-1.5">
          {imageAttachments.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {imageAttachments.map((att, idx) => (
                <div
                  key={att.id}
                  className="group relative h-14 w-14 overflow-hidden rounded-lg border border-border bg-black/30 shrink-0"
                  title={att.fileName}
                >
                  <img
                    src={att.previewUrl}
                    alt={att.fileName}
                    className="h-full w-full object-cover"
                  />
                  <span className="absolute bottom-1 left-1 rounded bg-black/75 px-1 py-0.2 font-mono text-[9.5px] font-medium text-white">
                    #{idx + 1}
                  </span>
                  {onRemoveAttachment && (
                    <button
                      type="button"
                      onClick={() => onRemoveAttachment(att.id)}
                      className="absolute right-0.5 top-0.5 inline-flex h-4 w-4 items-center justify-center rounded-full bg-black/75 text-white/90 hover:bg-black cursor-pointer"
                      aria-label={`Remove ${att.fileName}`}
                    >
                      <X className="h-2.5 w-2.5" />
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
          {fileAttachments.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {fileAttachments.map((att) => (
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
        </div>
      )}

      <div
        className={cn(
          'rounded-lg border border-input bg-background/90 focus-within:ring-1 focus-within:ring-ring transition-shadow',
          disabled && 'opacity-60',
        )}
      >
        <div className="relative">
          {showGhostSuggestion && (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 flex items-start justify-between gap-2 px-3 pt-2 pb-1 overflow-hidden"
            >
              <span
                style={{ fontSize: 'var(--conduit-chat-font-size, 14px)' }}
                className="min-w-0 truncate leading-relaxed text-muted-foreground/55"
              >
                {suggestedPrompt}
              </span>
              <button
                type="button"
                tabIndex={-1}
                onMouseDown={(e) => {
                  e.preventDefault();
                  acceptSuggestedPrompt();
                }}
                aria-label="Accept suggested prompt"
                className="pointer-events-auto shrink-0 mt-0.5 inline-flex items-center gap-1 rounded border border-border/70 bg-secondary/75 px-1.5 py-0.5 font-mono text-[9.5px] text-muted-foreground hover:bg-secondary hover:text-foreground cursor-pointer transition-colors"
              >
                <span>Tab</span>
              </button>
            </div>
          )}
          <textarea
            ref={textareaRef}
            rows={1}
            disabled={disabled}
            value={text}
            onChange={(e) => {
              dispatch({ type: 'set_text', text: e.target.value });
              const el = e.currentTarget;
              el.style.height = 'auto';
              el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
            }}
            onKeyDown={handleKeyDown}
            onPaste={handlePaste}
            placeholder={showGhostSuggestion ? '' : (placeholder ?? 'Message @bot, @group, or type /...')}
            style={{ fontSize: 'var(--conduit-chat-font-size, 14px)' }}
            className="w-full min-h-[40px] md:min-h-[52px] max-h-[140px] resize-none bg-transparent px-3 pt-2 pb-1 leading-relaxed text-foreground placeholder:text-muted-foreground/70 focus:outline-none pointer-coarse:text-[16px]"
          />
        </div>

        <div className="flex items-center justify-between gap-2 px-2 pb-1.5 pt-0.5">
          <div className="flex min-w-0 flex-1 items-center gap-0.5">
            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                const files = Array.from(e.target.files ?? []);
                if (onAttachFile) {
                  for (const file of files) {
                    onAttachFile(file);
                  }
                }
                e.target.value = '';
              }}
            />
            <HintTooltip label="Attach file or screenshot" side="top">
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label="Attach file"
                disabled={disabled}
                onClick={() => fileInputRef.current?.click()}
              >
                <Paperclip className="h-3.5 w-3.5" />
              </Button>
            </HintTooltip>
            <HintTooltip label="Mention bot (@)" side="top">
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label="Insert mention"
                disabled={disabled}
                onClick={() => {
                  dispatch({ type: 'append_mention_trigger' });
                  textareaRef.current?.focus();
                }}
              >
                <AtSign className="h-3.5 w-3.5" />
              </Button>
            </HintTooltip>
            <HintTooltip label="Slash command (/)" side="top">
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label="Insert slash command"
                disabled={disabled}
                onClick={() => {
                  dispatch({ type: 'set_slash_trigger' });
                  textareaRef.current?.focus();
                }}
              >
                <Slash className="h-3.5 w-3.5" />
              </Button>
            </HintTooltip>
            {(modelSwitcher || contextWindow) && (
              <>
                <span className="mx-1 h-4 w-px bg-border/70" aria-hidden="true" />
                <div className="inline-flex items-center gap-1">
                  {modelSwitcher && (
                    <ModelSwitcherPopover {...modelSwitcher} disabled={disabled || modelSwitcher.disabled} />
                  )}
                  {contextWindow && (
                    <ContextWindowPopover {...contextWindow} disabled={disabled || contextWindow.disabled} />
                  )}
                </div>
              </>
            )}
          </div>

          <div className="flex items-center gap-1.5 sm:gap-2 shrink-0">
            <span className="hidden sm:inline text-[10px] text-muted-foreground/70">Shift+Enter newline</span>
            {transport && (
              <ComposerVoiceControls
                transport={transport}
                disabled={disabled}
                onTranscript={handleVoiceTranscript}
              />
            )}
            {isGenerating && onStop && (
              <HintTooltip label="Stop running bot turn" side="top">
                <Button
                  type="button"
                  size="sm"
                  variant="destructive"
                  disabled={stopping}
                  onClick={onStop}
                  aria-label="Stop running bot"
                >
                  {stopping ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Square className="h-2.5 w-2.5 fill-current" />
                  )}
                  <span>Stop</span>
                </Button>
              </HintTooltip>
            )}
            <Button
              type="button"
              size="sm"
              disabled={disabled || sending || (!text.trim() && attachments.length === 0)}
              onClick={submit}
              className="h-9 px-3 sm:h-7 sm:px-2.5"
            >
              <Send className="h-3.5 w-3.5 sm:h-3 sm:w-3" />
              <span>{t(locale, 'action.send')}</span>
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
