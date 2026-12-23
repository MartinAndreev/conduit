import { createPortal } from 'react-dom';
import {
  AlertTriangle,
  BarChart3,
  Check,
  Copy,
  GitFork,
  Images,
  LayoutTemplate,
  Loader2,
  Maximize2,
  RotateCw,
  Shield,
  Sparkles,
  Table2,
  X,
} from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import { HintTooltip } from '@/shared/ui/tooltip';
import type { InlineVisualDTO, InlineVisualKind } from '../api/queries';
import { useInlineVisual } from '../hooks/useInlineVisual';

export interface InlineVisualCardProps {
  visualId: string;
  fallbackTitle: string;
  transport?: DaemonTransport | null;
  initialVisual?: InlineVisualDTO | null;
}

function kindIcon(kind?: InlineVisualKind) {
  switch (kind) {
    case 'chart':
      return <BarChart3 className="h-3.5 w-3.5 text-sky-400 shrink-0" />;
    case 'diagram':
      return <GitFork className="h-3.5 w-3.5 text-violet-400 shrink-0" />;
    case 'gallery':
      return <Images className="h-3.5 w-3.5 text-emerald-400 shrink-0" />;
    case 'table':
      return <Table2 className="h-3.5 w-3.5 text-amber-400 shrink-0" />;
    case 'mockup':
      return <LayoutTemplate className="h-3.5 w-3.5 text-fuchsia-400 shrink-0" />;
    default:
      return <Sparkles className="h-3.5 w-3.5 text-violet-400 shrink-0" />;
  }
}

export function InlineVisualCard({
  visualId,
  fallbackTitle,
  transport = null,
  initialVisual = null,
}: InlineVisualCardProps) {
  const {
    containerRef,
    iframeRef,
    fullscreenIframeRef,
    visual,
    isLoading,
    error,
    srcDoc,
    reloadKey,
    height,
    copied,
    fullscreen,
    setFullscreen,
    reload,
    copyHtml,
    refetch,
  } = useInlineVisual({ visualId, transport, initialVisual });

  const displayTitle = visual?.title || fallbackTitle;

  return (
    <div
      ref={containerRef}
      className="my-2 w-full overflow-hidden rounded-xl border border-border/80 bg-panel/75 shadow-sm"
    >
      {/* Header bar */}
      <div className="flex h-9 items-center justify-between gap-2 border-b border-border/70 bg-background/55 px-3">
        <div className="flex items-center gap-2 min-w-0">
          {kindIcon(visual?.kind)}
          <span className="truncate text-xs font-medium text-foreground">{displayTitle}</span>
          {visual?.has_local_images && (
            <HintTooltip label="Strict isolation: local images embedded, external origins & scripts blocked">
              <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300 shrink-0">
                <Shield className="h-2.5 w-2.5" />
                <span>Isolated</span>
              </span>
            </HintTooltip>
          )}
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {visual && (
            <>
              <HintTooltip label="Reload visual">
                <button
                  type="button"
                  onClick={reload}
                  aria-label="Reload visual"
                  className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors"
                >
                  <RotateCw className="h-3 w-3" />
                </button>
              </HintTooltip>
              <HintTooltip label={copied ? 'Copied HTML' : 'Copy HTML'}>
                <button
                  type="button"
                  onClick={copyHtml}
                  aria-label="Copy HTML"
                  className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors"
                >
                  {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                </button>
              </HintTooltip>
              <HintTooltip label="Expand fullscreen">
                <button
                  type="button"
                  onClick={() => setFullscreen(true)}
                  aria-label="Expand fullscreen"
                  className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors"
                >
                  <Maximize2 className="h-3 w-3" />
                </button>
              </HintTooltip>
            </>
          )}
        </div>
      </div>

      {/* Body */}
      {isLoading ? (
        <div className="flex h-32 items-center justify-center gap-2 text-xs text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin text-violet-400" />
          <span>Loading visual…</span>
        </div>
      ) : error || !visual ? (
        <div className="flex items-center justify-between gap-3 px-3.5 py-3 text-xs text-muted-foreground">
          <div className="flex items-center gap-2 min-w-0">
            <AlertTriangle className="h-4 w-4 text-amber-400 shrink-0" />
            <span className="truncate">{error || 'Visual could not be loaded'}</span>
          </div>
          {transport && (
            <button
              type="button"
              onClick={() => void refetch()}
              className="rounded-md border border-border/80 bg-background/70 px-2 py-1 text-[11px] text-foreground hover:bg-accent cursor-pointer shrink-0"
            >
              Retry
            </button>
          )}
        </div>
      ) : (
        <iframe
          key={`${visual.revision}-${reloadKey}`}
          ref={iframeRef}
          aria-label={displayTitle}
          sandbox="allow-scripts"
          referrerPolicy="no-referrer"
          srcDoc={srcDoc}
          className="block w-full border-0 bg-transparent transition-[height] duration-150 ease-out"
          style={{ height: `${height}px` }}
        />
      )}

      {/* Fullscreen Portal Modal (avoids clipping inside virtualized transform rows) */}
      {fullscreen &&
        visual &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            aria-label={displayTitle}
            className="fixed inset-0 z-[1000] flex items-center justify-center bg-black/80 backdrop-blur-sm p-5"
            onClick={() => setFullscreen(false)}
          >
            <div
              className="flex h-[88vh] w-[92vw] max-w-6xl flex-col overflow-hidden rounded-xl border border-border/80 bg-card shadow-2xl"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="flex h-10 items-center justify-between gap-2 border-b border-border/70 bg-panel/80 px-3.5">
                <div className="flex items-center gap-2 min-w-0">
                  {kindIcon(visual.kind)}
                  <span className="truncate text-xs font-semibold text-foreground">{displayTitle}</span>
                </div>
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={copyHtml}
                    className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                  >
                    {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                    <span>{copied ? 'Copied' : 'Copy HTML'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setFullscreen(false)}
                    aria-label="Close fullscreen visual"
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
              </div>
              <iframe
                key={`fs-${visual.revision}-${reloadKey}`}
                ref={fullscreenIframeRef}
                aria-label={`${displayTitle} (fullscreen)`}
                sandbox="allow-scripts"
                referrerPolicy="no-referrer"
                srcDoc={srcDoc}
                className="block flex-1 w-full border-0 bg-background/50"
              />
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
}
