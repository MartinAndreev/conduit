import { Children, isValidElement, useMemo, useState, type ReactNode } from 'react';
import Markdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Check, Copy } from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import { openExternalURL } from '@/shared/lib/openExternal';
import { MAX_VISUALS_PER_MESSAGE, parseVisualDirectiveLine } from '../lib/visualShell';
import { InlineVisualCard } from './InlineVisualCard';

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);

  const handleCopy = () => {
    void navigator.clipboard?.writeText(code).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    });
  };

  return (
    <div className="my-2 overflow-hidden rounded-lg border border-border/80 bg-background/85">
      <div className="flex items-center justify-between border-b border-border/60 bg-panel/70 px-2.5 py-1 text-[10px] text-muted-foreground">
        <span className="font-mono uppercase tracking-wider">{lang || 'code'}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
          <span>{copied ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <pre
        className="overflow-x-auto px-3 py-2 font-mono leading-relaxed text-foreground/95"
        style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
      >
        <code>{code}</code>
      </pre>
    </div>
  );
}

const MENTION_RE = /((?:^|(?<=[\s([{"'„«]))@[a-zA-Z0-9_-]+)/g;

function highlightMentions(nodes: ReactNode): ReactNode {
  return Children.map(nodes, (child, idx) => {
    if (typeof child !== 'string') return child;
    if (!child.includes('@')) return child;
    const parts = child.split(MENTION_RE);
    if (parts.length === 1) return child;
    return parts.map((part, pIdx) =>
      part.startsWith('@') && /^@[a-zA-Z0-9_-]+$/.test(part) ? (
        <span
          key={`m-${idx}-${pIdx}`}
          className="rounded bg-primary/20 px-1 py-0.5 font-mono font-medium text-violet-200"
          style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
        >
          {part}
        </span>
      ) : (
        part
      ),
    );
  });
}

function safeUrlTransform(url: string): string {
  const trimmed = url.trim();
  if (/^https?:\/\//i.test(trimmed) || /^mailto:/i.test(trimmed)) {
    return trimmed;
  }
  return '';
}

type Segment =
  | { kind: 'markdown'; text: string }
  | { kind: 'visual'; id: string; title: string };

function splitVisualSegments(markdown: string): Segment[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const segments: Segment[] = [];
  let buffer: string[] = [];
  let inFence = false;
  let visualCount = 0;

  const flush = () => {
    const joined = buffer.join('\n').trim();
    if (joined) {
      segments.push({ kind: 'markdown', text: joined });
    }
    buffer = [];
  };

  for (const line of lines) {
    if (/^```/.test(line.trim())) {
      inFence = !inFence;
      buffer.push(line);
      continue;
    }
    if (!inFence && visualCount < MAX_VISUALS_PER_MESSAGE) {
      const directive = parseVisualDirectiveLine(line);
      if (directive) {
        flush();
        visualCount++;
        segments.push({ kind: 'visual', id: directive.id, title: directive.title });
        continue;
      }
    }
    buffer.push(line);
  }
  flush();
  return segments;
}

const markdownComponents: Components = {
  h1: ({ children }) => <h1 className="text-[1.12em] font-bold text-foreground pt-1">{highlightMentions(children)}</h1>,
  h2: ({ children }) => <h2 className="text-[1.06em] font-semibold text-foreground pt-1">{highlightMentions(children)}</h2>,
  h3: ({ children }) => <h3 className="text-[1em] font-semibold text-foreground/95 pt-0.5">{highlightMentions(children)}</h3>,
  h4: ({ children }) => <h4 className="text-[0.96em] font-semibold text-foreground/90">{highlightMentions(children)}</h4>,
  p: ({ children }) => <p className="whitespace-pre-wrap">{highlightMentions(children)}</p>,
  strong: ({ children }) => <strong className="font-semibold text-foreground">{highlightMentions(children)}</strong>,
  em: ({ children }) => <em className="italic">{highlightMentions(children)}</em>,
  del: ({ children }) => <del className="line-through text-muted-foreground">{children}</del>,
  hr: () => <hr className="border-border/60 my-2" />,
  blockquote: ({ children }) => (
    <blockquote className="border-l-2 border-primary/55 bg-background/40 pl-3 pr-2 py-1.5 rounded-r-md text-foreground/85 space-y-1">
      {children}
    </blockquote>
  ),
  ul: ({ children }) => <ul className="list-disc pl-5 space-y-1">{children}</ul>,
  ol: ({ children }) => <ol className="list-decimal pl-5 space-y-1">{children}</ol>,
  li: ({ children }) => <li className="leading-relaxed">{highlightMentions(children)}</li>,
  input: ({ type, checked }) =>
    type === 'checkbox' ? (
      <input
        type="checkbox"
        checked={Boolean(checked)}
        readOnly
        className="mr-1.5 align-middle accent-violet-500"
      />
    ) : null,
  a: ({ href, children }) => {
    const target = href ?? '';
    if (!target) return <span>{children}</span>;
    return (
      <a
        href={target}
        onClick={(e) => {
          e.preventDefault();
          void openExternalURL(target);
        }}
        className="text-violet-300 underline decoration-violet-400/50 underline-offset-2 hover:text-violet-200 break-words"
      >
        {children}
      </a>
    );
  },
  pre: ({ children }) => {
    if (isValidElement<{ className?: string; children?: ReactNode }>(children)) {
      const className = children.props.className ?? '';
      const langMatch = /language-([a-zA-Z0-9_+-]+)/.exec(className);
      const rawCode = String(children.props.children ?? '').replace(/\n$/, '');
      return <CodeBlock lang={langMatch?.[1] ?? ''} code={rawCode} />;
    }
    return <CodeBlock lang="" code={String(children ?? '')} />;
  },
  code: ({ className, children }) => {
    // Fenced code blocks are rendered by the `pre` component above; inline code lands here.
    if (className && /language-/.test(className)) {
      return <code className={className}>{children}</code>;
    }
    return (
      <code
        className="rounded bg-background/80 border border-border/60 px-1 py-0.5 font-mono text-violet-200"
        style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
      >
        {children}
      </code>
    );
  },
  table: ({ children }) => (
    <div className="my-2 overflow-x-auto rounded-lg border border-border/80 bg-background/55">
      <table className="w-full border-collapse text-left">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="border-b border-border/80 bg-panel/80">{children}</thead>,
  tbody: ({ children }) => <tbody className="divide-y divide-border/60">{children}</tbody>,
  tr: ({ children }) => <tr className="hover:bg-accent/25 transition-colors">{children}</tr>,
  th: ({ style, children }) => (
    <th className="px-3 py-2 font-semibold text-foreground/95 whitespace-nowrap" style={style}>
      {highlightMentions(children)}
    </th>
  ),
  td: ({ style, children }) => (
    <td className="px-3 py-2 align-top text-foreground/90" style={style}>
      {highlightMentions(children)}
    </td>
  ),
};

export function ChatMarkdown({
  content,
  transport = null,
}: {
  content: string;
  transport?: DaemonTransport | null;
}) {
  const segments = useMemo(() => splitVisualSegments(content), [content]);
  if (segments.length === 0) return null;

  return (
    <div
      className="space-y-2 leading-relaxed break-words"
      style={{ fontSize: 'var(--conduit-chat-font-size, 14px)' }}
    >
      {segments.map((seg, idx) =>
        seg.kind === 'visual' ? (
          <InlineVisualCard
            key={`v-${idx}-${seg.id}`}
            visualId={seg.id}
            fallbackTitle={seg.title}
            transport={transport}
          />
        ) : (
          <Markdown
            key={`md-${idx}`}
            remarkPlugins={[remarkGfm]}
            components={markdownComponents}
            urlTransform={safeUrlTransform}
          >
            {seg.text}
          </Markdown>
        ),
      )}
    </div>
  );
}
