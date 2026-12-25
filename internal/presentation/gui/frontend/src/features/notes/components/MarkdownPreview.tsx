import React from 'react';
import { highlightFileLines } from '@/shared/lib/highlight';
import { SmartLink } from '@/shared/ui/link-hover-popover';
import { cn } from '@/shared/lib/utils';

export interface MarkdownPreviewProps {
  content: string;
  onOpenFile?: (path: string) => void;
  className?: string;
}

type MDBlock =
  | { kind: 'code'; lang: string; code: string }
  | { kind: 'heading'; level: number; text: string }
  | { kind: 'hr' }
  | { kind: 'quote'; lines: string[] }
  | { kind: 'list'; ordered: boolean; items: Array<{ text: string; checked?: boolean }> }
  | { kind: 'paragraph'; text: string };

function parseMarkdown(raw: string): MDBlock[] {
  const blocks: MDBlock[] = [];
  const lines = raw.replace(/\r\n/g, '\n').split('\n');
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) {
      i++;
      continue;
    }

    // Fenced code block
    const fence = /^```([\w+-]*)/.exec(trimmed);
    if (fence) {
      const lang = fence[1] || '';
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++; // consume closing ```
      blocks.push({ kind: 'code', lang, code: codeLines.join('\n') });
      continue;
    }

    // Horizontal rule
    if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      blocks.push({ kind: 'hr' });
      i++;
      continue;
    }

    // Heading
    const heading = /^(#{1,4})\s+(.+)$/.exec(trimmed);
    if (heading) {
      blocks.push({ kind: 'heading', level: heading[1].length, text: heading[2].trim() });
      i++;
      continue;
    }

    // Blockquote
    if (trimmed.startsWith('>')) {
      const qLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        qLines.push(lines[i].trim().replace(/^>\s?/, ''));
        i++;
      }
      blocks.push({ kind: 'quote', lines: qLines });
      continue;
    }

    // Unordered or checklist item
    if (/^[-*+]\s+/.test(trimmed)) {
      const items: Array<{ text: string; checked?: boolean }> = [];
      while (i < lines.length && /^[-*+]\s+/.test(lines[i].trim())) {
        const body = lines[i].trim().replace(/^[-*+]\s+/, '');
        const check = /^\[([ xX])\]\s+(.+)$/.exec(body);
        if (check) {
          items.push({ checked: check[1].toLowerCase() === 'x', text: check[2] });
        } else {
          items.push({ text: body });
        }
        i++;
      }
      blocks.push({ kind: 'list', ordered: false, items });
      continue;
    }

    // Ordered list
    if (/^\d+\.\s+/.test(trimmed)) {
      const items: Array<{ text: string }> = [];
      while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
        items.push({ text: lines[i].trim().replace(/^\d+\.\s+/, '') });
        i++;
      }
      blocks.push({ kind: 'list', ordered: true, items });
      continue;
    }

    // Paragraph
    const para: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      !lines[i].trim().startsWith('```') &&
      !/^#{1,4}\s+/.test(lines[i].trim()) &&
      !/^[-*+]\s+/.test(lines[i].trim()) &&
      !/^\d+\.\s+/.test(lines[i].trim()) &&
      !lines[i].trim().startsWith('>') &&
      !/^(?:-{3,}|\*{3,}|_{3,})$/.test(lines[i].trim())
    ) {
      para.push(lines[i].trim());
      i++;
    }
    if (para.length > 0) {
      blocks.push({ kind: 'paragraph', text: para.join(' ') });
    }
  }

  return blocks;
}

function renderInline(text: string, onOpenFile?: (path: string) => void): React.ReactNode[] {
  const tokenRe =
    /\[\[file:([^\]]+)\]\]|\[([^\]]+)\]\(((?:https?|file):\/\/[^\s)]+)\)|`([^`]+)`|\*\*([^*]+)\*\*|\*([^*]+)\*/g;
  const out: React.ReactNode[] = [];
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let key = 0;

  while ((match = tokenRe.exec(text)) !== null) {
    if (match.index > lastIndex) {
      out.push(text.slice(lastIndex, match.index));
    }
    if (match[1] !== undefined) {
      const filePath = match[1].trim();
      out.push(
        <button
          key={key++}
          type="button"
          onClick={() => onOpenFile?.(filePath)}
          className="inline-flex items-center rounded bg-sky-500/15 px-1.5 py-0.5 font-mono text-[11px] text-sky-300 hover:bg-sky-500/25 cursor-pointer"
        >
          {filePath}
        </button>,
      );
    } else if (match[2] !== undefined && match[3] !== undefined) {
      const label = match[2];
      const href = match[3];
      const isWebHref = /^https?:\/\//i.test(href);
      out.push(
        <SmartLink
          key={key++}
          href={href}
          onOpenFileFallback={onOpenFile}
          className="text-sky-400 hover:underline font-medium"
        >
          {isWebHref ? `${label} ↗` : label}
        </SmartLink>,
      );
    } else if (match[4] !== undefined) {
      out.push(
        <code
          key={key++}
          className="rounded bg-secondary/90 px-1.5 py-0.5 font-mono text-[11px] text-foreground"
        >
          {match[4]}
        </code>,
      );
    } else if (match[5] !== undefined) {
      out.push(
        <strong key={key++} className="font-semibold text-foreground">
          {match[5]}
        </strong>,
      );
    } else if (match[6] !== undefined) {
      out.push(
        <em key={key++} className="italic text-foreground/90">
          {match[6]}
        </em>,
      );
    }
    lastIndex = tokenRe.lastIndex;
  }

  if (lastIndex < text.length) {
    out.push(text.slice(lastIndex));
  }
  return out;
}

export function MarkdownPreview({ content, onOpenFile, className }: MarkdownPreviewProps) {
  const blocks = parseMarkdown(content);

  if (blocks.length === 0) {
    return (
      <div className={cn('text-xs text-muted-foreground/70 italic', className)}>
        Start writing Markdown to see live preview...
      </div>
    );
  }

  return (
    <div className={cn('space-y-3 text-[12.5px] leading-relaxed text-foreground/90', className)}>
      {blocks.map((block, idx) => {
        switch (block.kind) {
          case 'heading': {
            const cls =
              block.level === 1
                ? 'text-base font-semibold text-foreground border-b border-border/60 pb-1'
                : block.level === 2
                  ? 'text-sm font-semibold text-foreground pt-1'
                  : 'text-xs font-semibold text-foreground/95 uppercase tracking-wide pt-0.5';
            return (
              <div key={idx} className={cls}>
                {renderInline(block.text, onOpenFile)}
              </div>
            );
          }
          case 'hr':
            return <hr key={idx} className="border-border/70" />;
          case 'quote':
            return (
              <blockquote
                key={idx}
                className="border-l-2 border-primary/60 bg-primary/5 pl-3 py-1.5 pr-2 rounded-r text-muted-foreground space-y-1"
              >
                {block.lines.map((l, li) => (
                  <p key={li}>{renderInline(l, onOpenFile)}</p>
                ))}
              </blockquote>
            );
          case 'code': {
            const lines = highlightFileLines(block.code, block.lang || undefined);
            return (
              <div key={idx} className="rounded-md border border-border/80 bg-[#0d1018] overflow-hidden">
                {block.lang && (
                  <div className="border-b border-border/60 px-2.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                    {block.lang}
                  </div>
                )}
                <pre className="overflow-x-auto p-2.5 font-mono text-[11px] leading-relaxed">
                  {lines.map((html, li) => (
                    <div key={li} dangerouslySetInnerHTML={{ __html: html || ' ' }} />
                  ))}
                </pre>
              </div>
            );
          }
          case 'list': {
            const ListTag = block.ordered ? 'ol' : 'ul';
            return (
              <ListTag
                key={idx}
                className={cn(
                  'space-y-1 pl-4',
                  block.ordered ? 'list-decimal' : 'list-disc',
                )}
              >
                {block.items.map((item, ii) => (
                  <li key={ii} className={cn(item.checked !== undefined && 'list-none -ml-4 flex items-start gap-2')}>
                    {item.checked !== undefined && (
                      <span
                        className={cn(
                          'mt-0.5 inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border text-[9px]',
                          item.checked
                            ? 'border-emerald-500/60 bg-emerald-500/20 text-emerald-300'
                            : 'border-border bg-background',
                        )}
                      >
                        {item.checked ? '✓' : ''}
                      </span>
                    )}
                    <span className={cn(item.checked && 'line-through text-muted-foreground')}>
                      {renderInline(item.text, onOpenFile)}
                    </span>
                  </li>
                ))}
              </ListTag>
            );
          }
          case 'paragraph':
            return <p key={idx}>{renderInline(block.text, onOpenFile)}</p>;
        }
      })}
    </div>
  );
}
