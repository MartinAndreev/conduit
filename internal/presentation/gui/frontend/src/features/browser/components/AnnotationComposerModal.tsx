import { useEffect, useRef } from 'react';
import {
  AtSign,
  Camera,
  Check,
  Code2,
  Crop,
  Download,
  MapPin,
  Maximize2,
  Send,
  ShieldAlert,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { cn } from '@/shared/lib/utils';
import type {
  BotGroupDTO,
  BrowserConsoleEntryDTO,
  BrowserContextChatPayload,
  BrowserElementInspectionDTO,
  BrowserNetworkEntryDTO,
  EffectiveBotProfile,
} from '@/shared/api/types';
import {
  computeElementCropRect,
  formatAnnotationChatMessage,
  renderAnnotatedScreenshotPNG,
  type NormalizedCropRect,
} from '../lib/annotationPacket';
import {
  applyInlineMentionAtCursor,
  useAnnotationComposer,
} from '../hooks/useAnnotationComposer';

export interface AnnotationComposerModalProps {
  mode: 'element' | 'screenshot';
  url: string;
  viewportWidth: number;
  viewportHeight: number;
  screenshotBase64: string;
  inspection?: BrowserElementInspectionDTO | null;
  initialCropRect?: NormalizedCropRect | null;
  consoleEntries?: BrowserConsoleEntryDTO[];
  networkEntries?: BrowserNetworkEntryDTO[];
  bots: EffectiveBotProfile[];
  groups: BotGroupDTO[];
  canSendToChat: boolean;
  onSendToChat: (payload: BrowserContextChatPayload) => void | Promise<void>;
  onClose: () => void;
}

export function AnnotationComposerModal({
  mode,
  url,
  viewportWidth,
  viewportHeight,
  screenshotBase64,
  inspection,
  initialCropRect,
  consoleEntries = [],
  networkEntries = [],
  bots,
  groups,
  canSendToChat,
  onSendToChat,
  onClose,
}: AnnotationComposerModalProps) {
  const { state, dispatch, mentionCandidates } = useAnnotationComposer(
    bots,
    groups,
    '',
    initialCropRect,
  );
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const imgContainerRef = useRef<HTMLDivElement | null>(null);
  const mentionListRef = useRef<HTMLDivElement | null>(null);

  const errorConsoleCount = consoleEntries.filter(
    (c) => c.level === 'error' || c.level === 'warning',
  ).length;
  const errorNetworkCount = networkEntries.filter(
    (n) => n.failed || (n.status !== undefined && n.status >= 400),
  ).length;

  useEffect(() => {
    textareaRef.current?.focus();
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !state.sending && mentionCandidates.length === 0) {
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [mentionCandidates.length, onClose, state.sending]);

  useEffect(() => {
    if (mentionCandidates.length === 0 || !mentionListRef.current) return;
    const active = mentionListRef.current.querySelector<HTMLElement>('[data-selected="true"]');
    active?.scrollIntoView({ block: 'nearest' });
  }, [state.mentionIndex, mentionCandidates.length]);

  const toNormPoint = (clientX: number, clientY: number) => {
    const el = imgContainerRef.current;
    if (!el) return null;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return null;
    return {
      x: Math.max(0, Math.min(1, (clientX - rect.left) / rect.width)),
      y: Math.max(0, Math.min(1, (clientY - rect.top) / rect.height)),
    };
  };

  useEffect(() => {
    if (!state.dragOrigin) return;
    const onMove = (e: MouseEvent) => {
      const pt = toNormPoint(e.clientX, e.clientY);
      if (pt) dispatch({ type: 'update_crop', x: pt.x, y: pt.y });
    };
    const onUp = () => {
      dispatch({ type: 'finish_crop' });
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
    return () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
  }, [state.dragOrigin, dispatch]);

  const handleInsertMention = (handle: string) => {
    const { text, cursorPos } = applyInlineMentionAtCursor(state.noteText, handle, state.cursorPos);
    dispatch({ type: 'set_note', text, cursorPos });
    requestAnimationFrame(() => {
      const ta = textareaRef.current;
      if (ta) {
        ta.focus();
        ta.setSelectionRange(cursorPos, cursorPos);
      }
    });
  };

  const resolveEffectiveCropRect = () => {
    if (state.cropMode === 'region') return state.cropRect;
    if (state.cropMode === 'element' && mode === 'element' && inspection) {
      return computeElementCropRect(inspection);
    }
    return null;
  };

  const handleSend = async () => {
    if (state.sending) return;
    dispatch({ type: 'set_sending', sending: true });
    try {
      const annotatedPNG = await renderAnnotatedScreenshotPNG({
        base64PNG: screenshotBase64,
        inspection: mode === 'element' ? inspection : null,
        cropRect: resolveEffectiveCropRect(),
      });
      const content = formatAnnotationChatMessage({
        note: state.noteText,
        url,
        viewportWidth,
        viewportHeight,
        inspection: mode === 'element' ? inspection : null,
        consoleEntries,
        networkEntries,
        includeLogs: state.includeLogs,
      });
      await onSendToChat({
        content,
        screenshotBase64: annotatedPNG || undefined,
        fileName: mode === 'element' ? `browser-annotation-${Date.now()}.png` : `browser-screenshot-${Date.now()}.png`,
      });
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to send annotation to thread chat';
      dispatch({ type: 'set_send_error', error: msg });
    } finally {
      dispatch({ type: 'set_sending', sending: false });
    }
  };

  const handleDownloadPNG = async () => {
    const annotatedPNG = await renderAnnotatedScreenshotPNG({
      base64PNG: screenshotBase64,
      inspection: mode === 'element' ? inspection : null,
      cropRect: resolveEffectiveCropRect(),
    });
    if (!annotatedPNG) return;
    const a = document.createElement('a');
    a.href = `data:image/png;base64,${annotatedPNG}`;
    a.download = `conduit-${mode}-${Date.now()}.png`;
    a.click();
  };

  const insRectPct =
    mode === 'element' && inspection && inspection.viewport_width > 0 && inspection.viewport_height > 0
      ? {
          left: `${(inspection.rect.x / inspection.viewport_width) * 100}%`,
          top: `${(inspection.rect.y / inspection.viewport_height) * 100}%`,
          width: `${(inspection.rect.width / inspection.viewport_width) * 100}%`,
          height: `${(inspection.rect.height / inspection.viewport_height) * 100}%`,
          pinLeft: `${(inspection.pin_x / inspection.viewport_width) * 100}%`,
          pinTop: `${(inspection.pin_y / inspection.viewport_height) * 100}%`,
        }
      : null;

  return (
    <div
      role="dialog"
      aria-label={mode === 'element' ? 'Annotate browser element' : 'Browser screenshot composer'}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !state.dragOrigin) {
          onClose();
        }
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4 backdrop-blur-xs"
    >
      <div className="flex max-h-[90vh] w-full max-w-3xl flex-col overflow-hidden rounded-xl border border-border bg-panel shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between gap-2 border-b border-border bg-rail/80 px-4 py-2.5">
          <div className="flex items-center gap-2 min-w-0">
            {mode === 'element' ? (
              <MapPin className="h-4 w-4 text-violet-400 shrink-0" />
            ) : (
              <Camera className="h-4 w-4 text-violet-400 shrink-0" />
            )}
            <div className="min-w-0">
              <div className="text-xs font-semibold text-foreground">
                {mode === 'element' ? 'Pin Element Annotation → Thread Chat' : 'Browser Screenshot → Thread Chat'}
              </div>
              <div className="truncate font-mono text-[10px] text-muted-foreground">
                {url} · {viewportWidth}×{viewportHeight}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <div className="inline-flex rounded-md border border-border bg-background/70 p-0.5 text-[10.5px]">
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_crop_mode', mode: 'full' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 cursor-pointer',
                  state.cropMode === 'full' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                )}
              >
                <Maximize2 className="h-3 w-3" />
                <span>Full</span>
              </button>
              {mode === 'element' && inspection && (
                <button
                  type="button"
                  onClick={() => dispatch({ type: 'set_crop_mode', mode: 'element' })}
                  className={cn(
                    'inline-flex items-center gap-1 rounded px-2 py-0.5 cursor-pointer',
                    state.cropMode === 'element' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                  )}
                >
                  <MapPin className="h-3 w-3" />
                  <span>Element</span>
                </button>
              )}
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_crop_mode', mode: 'region' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 cursor-pointer',
                  state.cropMode === 'region' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                )}
              >
                <Crop className="h-3 w-3" />
                <span>Region</span>
              </button>
            </div>
            <Button size="icon-sm" variant="ghost" aria-label="Close annotation modal" onClick={onClose}>
              <X className="h-4 w-4" />
            </Button>
          </div>
        </div>

        {/* Visual Preview Canvas with Pin / Element Highlight or Region Crop */}
        <div className="min-h-0 flex-1 overflow-y-auto p-4 space-y-3">
          {screenshotBase64 && (
            <div className="flex justify-center rounded-lg border border-border bg-[#0b0e13] p-2">
              <div
                ref={imgContainerRef}
                onMouseDown={(e) => {
                  if (state.cropMode !== 'region') return;
                  const pt = toNormPoint(e.clientX, e.clientY);
                  if (pt) dispatch({ type: 'start_crop', x: pt.x, y: pt.y });
                }}
                onMouseMove={(e) => {
                  if (!state.dragOrigin) return;
                  const pt = toNormPoint(e.clientX, e.clientY);
                  if (pt) dispatch({ type: 'update_crop', x: pt.x, y: pt.y });
                }}
                onMouseUp={() => {
                  if (state.dragOrigin) dispatch({ type: 'finish_crop' });
                }}
                className={cn(
                  'relative inline-block overflow-hidden rounded select-none',
                  state.cropMode === 'region' && 'cursor-crosshair',
                )}
              >
                <img
                  src={`data:image/png;base64,${screenshotBase64}`}
                  alt="Captured page preview"
                  draggable={false}
                  className="block max-h-[340px] w-auto max-w-full"
                />

                {/* Element Highlight + Pin #1 Marker */}
                {insRectPct && (
                  <>
                    <div
                      style={{
                        left: insRectPct.left,
                        top: insRectPct.top,
                        width: insRectPct.width,
                        height: insRectPct.height,
                      }}
                      className="pointer-events-none absolute rounded-xs border-2 border-violet-500 bg-violet-500/15 shadow-sm"
                    />
                    <div
                      style={{ left: insRectPct.pinLeft, top: insRectPct.pinTop }}
                      className="pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 flex h-6 w-6 items-center justify-center rounded-full border-2 border-white bg-violet-600 text-[11px] font-bold text-white shadow-lg"
                    >
                      1
                    </div>
                  </>
                )}

                {/* Draggable Region Crop Rectangle */}
                {state.cropMode === 'region' && state.cropRect && (
                  <div
                    style={{
                      left: `${state.cropRect.x * 100}%`,
                      top: `${state.cropRect.y * 100}%`,
                      width: `${state.cropRect.width * 100}%`,
                      height: `${state.cropRect.height * 100}%`,
                    }}
                    className="pointer-events-none absolute border-2 border-violet-400 bg-violet-500/15 shadow-[0_0_0_9999px_rgba(0,0,0,0.45)]"
                  />
                )}
              </div>
            </div>
          )}

          {state.cropMode === 'region' && (
            <div className="flex items-center justify-between text-[11px] text-muted-foreground">
              <span>Drag across the screenshot above to select a region to crop.</span>
              {state.cropRect && (
                <button
                  type="button"
                  onClick={() => dispatch({ type: 'clear_crop' })}
                  className="text-violet-300 hover:underline cursor-pointer"
                >
                  Clear selection
                </button>
              )}
            </div>
          )}

          {/* Picked Element Technical Context Pill */}
          {mode === 'element' && inspection && (
            <div className="rounded-lg border border-border/80 bg-card/80 p-2.5 space-y-1.5 text-[11px]">
              <div className="flex flex-wrap items-center gap-1.5">
                <Code2 className="h-3.5 w-3.5 text-violet-400 shrink-0" />
                <code className="font-mono text-violet-200 break-all">{inspection.selector}</code>
                <Badge variant="secondary" className="font-mono text-[9.5px]">
                  {Math.round(inspection.rect.width)}×{Math.round(inspection.rect.height)}
                </Badge>
              </div>
              {inspection.html_snippet && (
                <pre className="max-h-16 overflow-x-auto rounded bg-background/80 px-2 py-1 font-mono text-[10px] text-muted-foreground">
                  {inspection.html_snippet}
                </pre>
              )}
            </div>
          )}

          {/* Inline @mention Note Input (NO separate bot dropdown per Spec 019) */}
          <div className="relative space-y-1.5">
            <div className="flex items-center justify-between text-[11px]">
              <label htmlFor="annotation-note-input" className="font-medium text-foreground">
                Note &amp; inline <span className="font-mono text-violet-300">@mentions</span>
              </label>
              <span className="inline-flex items-center gap-1 text-[10px] text-muted-foreground">
                <AtSign className="h-3 w-3 text-violet-400" />
                Type <code className="font-mono text-foreground/80">@</code> to tag bots or groups
              </span>
            </div>

            {mentionCandidates.length > 0 && (
              <div
                ref={mentionListRef}
                role="listbox"
                aria-label="Annotation mention suggestions"
                className="absolute bottom-full left-0 z-30 mb-1 max-h-48 w-72 overflow-y-auto rounded-lg border border-border bg-popover/98 p-1 shadow-2xl backdrop-blur"
              >
                {mentionCandidates.map((cand, idx) => {
                  const selected = idx === Math.min(state.mentionIndex, mentionCandidates.length - 1);
                  return (
                    <button
                      key={cand.handle}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      data-selected={selected ? 'true' : undefined}
                      onMouseEnter={() => dispatch({ type: 'set_mention_index', index: idx })}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        handleInsertMention(cand.handle);
                      }}
                      className={cn(
                        'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs cursor-pointer',
                        selected ? 'bg-accent text-foreground' : 'text-foreground/85 hover:bg-accent/60',
                      )}
                    >
                      <span className="font-mono font-medium text-violet-300">{cand.handle}</span>
                      <span className="truncate text-[10.5px] text-muted-foreground">
                        {cand.label} · {cand.sub}
                      </span>
                    </button>
                  );
                })}
              </div>
            )}

            <textarea
              id="annotation-note-input"
              ref={textareaRef}
              rows={3}
              value={state.noteText}
              onChange={(e) =>
                dispatch({
                  type: 'set_note',
                  text: e.target.value,
                  cursorPos: e.target.selectionStart ?? e.target.value.length,
                })
              }
              onClick={(e) =>
                dispatch({
                  type: 'set_cursor',
                  cursorPos: e.currentTarget.selectionStart ?? state.noteText.length,
                })
              }
              onKeyUp={(e) =>
                dispatch({
                  type: 'set_cursor',
                  cursorPos: e.currentTarget.selectionStart ?? state.noteText.length,
                })
              }
              onKeyDown={(e) => {
                if (mentionCandidates.length > 0) {
                  if (e.key === 'ArrowDown') {
                    e.preventDefault();
                    dispatch({ type: 'move_mention', delta: 1, count: mentionCandidates.length });
                    return;
                  }
                  if (e.key === 'ArrowUp') {
                    e.preventDefault();
                    dispatch({ type: 'move_mention', delta: -1, count: mentionCandidates.length });
                    return;
                  }
                  if (e.key === 'Enter' || e.key === 'Tab') {
                    e.preventDefault();
                    const picked =
                      mentionCandidates[Math.min(state.mentionIndex, mentionCandidates.length - 1)];
                    if (picked) handleInsertMention(picked.handle);
                    return;
                  }
                  if (e.key === 'Escape') {
                    e.preventDefault();
                    dispatch({ type: 'dismiss_mention' });
                    return;
                  }
                }
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && canSendToChat) {
                  e.preventDefault();
                  void handleSend();
                }
              }}
              placeholder="e.g. @frontend this button overflows on mobile — align padding and check the 401 request..."
              className="w-full resize-none rounded-lg border border-input bg-background px-3 py-2 text-xs text-foreground placeholder:text-muted-foreground/60 focus:border-primary focus:outline-none"
            />
            {state.sendError && (
              <div className="rounded-md border border-rose-500/40 bg-rose-500/10 px-2.5 py-1.5 text-[11px] text-rose-200">
                {state.sendError}
              </div>
            )}
          </div>
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-rail/60 px-4 py-2.5">
          <button
            type="button"
            onClick={() => dispatch({ type: 'toggle_include_logs' })}
            className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground hover:text-foreground cursor-pointer"
          >
            <span
              className={cn(
                'flex h-4 w-4 items-center justify-center rounded border',
                state.includeLogs
                  ? 'border-primary bg-primary text-primary-foreground'
                  : 'border-border bg-background',
              )}
            >
              {state.includeLogs && <Check className="h-2.5 w-2.5" />}
            </span>
            <ShieldAlert className="h-3.5 w-3.5 text-amber-400" />
            <span>
              Include redacted errors ({errorConsoleCount} console, {errorNetworkCount} network)
            </span>
          </button>

          <div className="flex items-center gap-2">
            {!canSendToChat && (
              <span className="text-[10.5px] text-amber-300/90">Select a thread to send to chat</span>
            )}
            <Button size="sm" variant="outline" onClick={() => void handleDownloadPNG()}>
              <Download className="h-3.5 w-3.5" />
              <span>Save PNG</span>
            </Button>
            <Button
              size="sm"
              disabled={!canSendToChat || state.sending}
              onClick={() => void handleSend()}
            >
              <Send className="h-3.5 w-3.5" />
              <span>{state.sending ? 'Sending...' : 'Send to Thread Chat'}</span>
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
