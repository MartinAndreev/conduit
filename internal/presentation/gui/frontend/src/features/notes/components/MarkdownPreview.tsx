import React, { useMemo } from 'react';
import { highlightFileLines } from '@/shared/lib/highlight';
import { SmartLink } from '@/shared/ui/link-hover-popover';
import { Markdown } from '@/shared/ui/markdown';
import { cn } from '@/shared/lib/utils';
import { FILE_HREF, prepareNoteMarkdown, remarkNotesSyntax } from '../model/previewMarkdown';

export interface MarkdownPreviewProps {
  content: string;
  onOpenFile?: (path: string) => void;
  className?: string;
}

const remarkPlugins = [remarkNotesSyntax];

// The link slot decides what may be opened, so it needs the address as written.
const keepUrl = (url: string) => url;

function renderCodeBlock({ language, code }: { language: string; code: string }) {
  return (
    <div className="rounded-md border border-border/80 bg-[#0d1018] overflow-hidden">
      {language && (
        <div className="border-b border-border/60 px-2.5 py-0.5 font-mono text-[10px] text-muted-foreground">
          {language}
        </div>
      )}
      <pre className="overflow-x-auto p-2.5 font-mono text-[11px] leading-relaxed">
        {highlightFileLines(code, language || undefined).map((html, i) => (
          <div key={i} dangerouslySetInnerHTML={{ __html: html || ' ' }} />
        ))}
      </pre>
    </div>
  );
}

function noteLink(href: string, children: React.ReactNode, onOpenFile?: (path: string) => void) {
  if (href.startsWith(FILE_HREF)) {
    const path = decodeURIComponent(href.slice(FILE_HREF.length));
    return (
      <button
        type="button"
        onClick={() => onOpenFile?.(path)}
        className="inline-flex items-center rounded bg-sky-500/15 px-1.5 py-0.5 font-mono text-[11px] text-sky-300 hover:bg-sky-500/25 cursor-pointer"
      >
        {path}
      </button>
    );
  }
  const isWeb = /^https?:\/\//i.test(href);
  if (!isWeb && !/^file:\/\//i.test(href)) {
    // Footnote anchors have nowhere to go; other addresses stay readable.
    return href.startsWith('#') || !href ? <span>{children}</span> : <span>[{children}]({href})</span>;
  }
  return (
    <SmartLink href={href} onOpenFileFallback={onOpenFile} className="text-sky-400 hover:underline font-medium">
      {children}
      {isWeb && ' ↗'}
    </SmartLink>
  );
}

export function MarkdownPreview({ content, onOpenFile, className }: MarkdownPreviewProps) {
  const source = useMemo(() => prepareNoteMarkdown(content), [content]);

  if (!content.trim()) {
    return (
      <div className={cn('text-xs text-muted-foreground/70 italic', className)}>
        Start writing Markdown to see live preview...
      </div>
    );
  }

  return (
    <Markdown
      variant="document"
      className={className}
      content={source}
      remarkPlugins={remarkPlugins}
      urlTransform={keepUrl}
      renderLink={({ href, children }) => noteLink(href, children, onOpenFile)}
      renderImage={({ src, alt }) => (
        <>
          !{noteLink(src, alt, onOpenFile)}
        </>
      )}
      renderCodeBlock={renderCodeBlock}
    />
  );
}
