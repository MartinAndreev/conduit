import { useMemo, useState } from 'react';
import Markdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { SmartLink } from '@/shared/ui/link-hover-popover';
import { cn } from '@/shared/lib/utils';
import { normalizePRCommentMarkdown } from '../lib/prCommentMarkdown';

function safeUrlTransform(url: string): string {
  const trimmed = url.trim();
  if (/^https?:\/\//i.test(trimmed) || /^mailto:/i.test(trimmed)) {
    return trimmed;
  }
  return '';
}

const commentMarkdownComponents: Components = {
  h1: ({ children }) => <h1 className="text-[11.5px] font-semibold text-foreground pt-0.5">{children}</h1>,
  h2: ({ children }) => <h2 className="text-[11px] font-semibold text-foreground pt-0.5">{children}</h2>,
  h3: ({ children }) => <h3 className="text-[10.5px] font-semibold text-foreground/95">{children}</h3>,
  p: ({ children }) => <p className="leading-relaxed break-words">{children}</p>,
  strong: ({ children }) => <strong className="font-semibold text-foreground">{children}</strong>,
  em: ({ children }) => <em className="italic">{children}</em>,
  ul: ({ children }) => <ul className="list-disc pl-4 space-y-0.5">{children}</ul>,
  ol: ({ children }) => <ol className="list-decimal pl-4 space-y-0.5">{children}</ol>,
  li: ({ children }) => <li className="leading-relaxed break-words">{children}</li>,
  blockquote: ({ children }) => (
    <blockquote className="border-l-2 border-primary/45 pl-2 text-muted-foreground space-y-1">
      {children}
    </blockquote>
  ),
  a: ({ href, children }) => {
    const target = href ?? '';
    if (!target) return <span>{children}</span>;
    return <SmartLink href={target}>{children}</SmartLink>;
  },
  pre: ({ children }) => (
    <pre className="my-1 max-h-48 overflow-auto rounded border border-border/70 bg-black/35 px-2 py-1.5 font-mono text-[10px] leading-relaxed text-foreground/90">
      {children}
    </pre>
  ),
  code: ({ className, children }) => {
    if (className && /language-/.test(className)) {
      return <code className={className}>{children}</code>;
    }
    return (
      <code className="rounded bg-secondary/80 px-1 py-0.2 font-mono text-[10px] text-sky-200 break-all">
        {children}
      </code>
    );
  },
};

function badgeTone(label: string): string {
  const upper = label.trim().toUpperCase();
  if (upper === 'P0' || upper === 'CRITICAL' || upper === 'SECURITY' || upper === 'BUG') {
    return 'border-rose-500/45 bg-rose-500/15 text-rose-300';
  }
  if (upper === 'P1' || upper === 'HIGH' || upper === 'WARNING') {
    return 'border-amber-500/45 bg-amber-500/15 text-amber-300';
  }
  if (upper === 'P2' || upper === 'MEDIUM') {
    return 'border-sky-500/45 bg-sky-500/15 text-sky-300';
  }
  return 'border-border bg-secondary/70 text-muted-foreground';
}

const COLLAPSE_THRESHOLD_CHARS = 420;

export function PRCommentBody({ body }: { body: string }) {
  const parsed = useMemo(() => normalizePRCommentMarkdown(body), [body]);
  const isLong = parsed.markdown.length > COLLAPSE_THRESHOLD_CHARS;
  const [expanded, setExpanded] = useState(false);
  const [openDetails, setOpenDetails] = useState<Record<number, boolean>>({});

  return (
    <div className="space-y-1.5 text-[11px] text-foreground/90">
      {parsed.badges.length > 0 && (
        <div className="flex flex-wrap items-center gap-1">
          {parsed.badges.map((label) => (
            <Badge
              key={label}
              variant="outline"
              className={cn('px-1.5 py-0 text-[9.5px] font-semibold leading-tight', badgeTone(label))}
            >
              {label}
            </Badge>
          ))}
        </div>
      )}

      {parsed.markdown && (
        <div className="relative">
          <div
            className={cn(
              'space-y-1.5 break-words',
              isLong && !expanded && 'max-h-36 overflow-hidden',
            )}
          >
            <Markdown
              remarkPlugins={[remarkGfm]}
              urlTransform={safeUrlTransform}
              components={commentMarkdownComponents}
            >
              {parsed.markdown}
            </Markdown>
          </div>
          {isLong && !expanded && (
            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-8 bg-gradient-to-t from-background/95 to-transparent" />
          )}
          {isLong && (
            <button
              type="button"
              onClick={() => setExpanded((prev) => !prev)}
              className="mt-1 text-[10px] font-medium text-sky-300 hover:underline cursor-pointer"
            >
              {expanded ? 'Show less' : 'Show more'}
            </button>
          )}
        </div>
      )}

      {parsed.details.length > 0 && (
        <div className="space-y-1 pt-0.5">
          {parsed.details.map((block, idx) => {
            const isOpen = Boolean(openDetails[idx]);
            return (
              <div key={`${block.summary}-${idx}`} className="rounded border border-border/60 bg-background/40">
                <button
                  type="button"
                  onClick={() => setOpenDetails((prev) => ({ ...prev, [idx]: !prev[idx] }))}
                  className="w-full flex items-center gap-1 px-2 py-1 text-left text-[10px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  {isOpen ? (
                    <ChevronDown className="h-3 w-3 shrink-0" />
                  ) : (
                    <ChevronRight className="h-3 w-3 shrink-0" />
                  )}
                  <span className="truncate">{block.summary}</span>
                </button>
                {isOpen && (
                  <div className="border-t border-border/50 px-2 py-1.5 space-y-1 text-[10.5px] text-foreground/85">
                    <Markdown
                      remarkPlugins={[remarkGfm]}
                      urlTransform={safeUrlTransform}
                      components={commentMarkdownComponents}
                    >
                      {block.markdown}
                    </Markdown>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
