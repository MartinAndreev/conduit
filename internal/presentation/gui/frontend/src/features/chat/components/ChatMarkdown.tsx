import { useState, type ReactNode } from 'react';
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

const INLINE_TOKEN_RE =
  /(`[^`\n]+`|\*\*[^*\n]+?\*\*|~~[^~\n]+?~~|\*[^*\n]+?\*|\[[^\]]+\]\(https?:\/\/[^)\s]+\)|https?:\/\/[^\s<>()]+|(?:^|(?<=\s))@[a-zA-Z0-9_-]+)/g;

function renderInline(text: string, keyPrefix: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  let lastIndex = 0;
  let idx = 0;

  for (const match of text.matchAll(INLINE_TOKEN_RE)) {
    const start = match.index ?? 0;
    const token = match[0];
    if (start > lastIndex) {
      nodes.push(text.slice(lastIndex, start));
    }

    const key = `${keyPrefix}-${idx++}`;
    if (token.startsWith('`') && token.endsWith('`')) {
      nodes.push(
        <code
          key={key}
          className="rounded bg-background/80 border border-border/60 px-1 py-0.5 font-mono text-violet-200"
          style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith('**') && token.endsWith('**')) {
      nodes.push(
        <strong key={key} className="font-semibold text-foreground">
          {renderInline(token.slice(2, -2), `${key}-b`)}
        </strong>,
      );
    } else if (token.startsWith('~~') && token.endsWith('~~')) {
      nodes.push(
        <del key={key} className="line-through text-muted-foreground">
          {token.slice(2, -2)}
        </del>,
      );
    } else if (token.startsWith('*') && token.endsWith('*') && token.length > 2) {
      nodes.push(
        <em key={key} className="italic">
          {token.slice(1, -1)}
        </em>,
      );
    } else if (token.startsWith('[')) {
      const m = /^\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)$/.exec(token);
      if (m) {
        const [, label, href] = m;
        nodes.push(
          <a
            key={key}
            href={href}
            onClick={(e) => {
              e.preventDefault();
              void openExternalURL(href);
            }}
            className="text-violet-300 underline decoration-violet-400/50 underline-offset-2 hover:text-violet-200"
          >
            {label}
          </a>,
        );
      } else {
        nodes.push(token);
      }
    } else if (token.startsWith('http://') || token.startsWith('https://')) {
      const cleaned = token.replace(/[.,;:!?]+$/, '');
      const trailing = token.slice(cleaned.length);
      nodes.push(
        <a
          key={key}
          href={cleaned}
          onClick={(e) => {
            e.preventDefault();
            void openExternalURL(cleaned);
          }}
          className="text-violet-300 underline decoration-violet-400/50 underline-offset-2 hover:text-violet-200 break-all"
        >
          {cleaned}
        </a>,
      );
      if (trailing) nodes.push(trailing);
    } else if (token.startsWith('@')) {
      nodes.push(
        <span
          key={key}
          className="rounded bg-primary/20 px-1 py-0.5 font-mono font-medium text-violet-200"
          style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
        >
          {token}
        </span>,
      );
    } else {
      nodes.push(token);
    }
    lastIndex = start + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

type TableAlign = 'left' | 'center' | 'right';

type Block =
  | { kind: 'code'; lang: string; code: string }
  | { kind: 'visual'; id: string; title: string }
  | { kind: 'table'; headers: string[]; aligns: TableAlign[]; rows: string[][] }
  | { kind: 'heading'; level: number; text: string }
  | { kind: 'quote'; lines: string[] }
  | { kind: 'ul'; items: string[] }
  | { kind: 'ol'; items: string[] }
  | { kind: 'hr' }
  | { kind: 'paragraph'; lines: string[] };

function splitTableRow(line: string): string[] {
  let trimmed = line.trim();
  if (trimmed.startsWith('|')) trimmed = trimmed.slice(1);
  if (trimmed.endsWith('|')) trimmed = trimmed.slice(0, -1);
  const cells: string[] = [];
  let current = '';
  for (let i = 0; i < trimmed.length; i++) {
    if (trimmed[i] === '\\' && trimmed[i + 1] === '|') {
      current += '|';
      i++;
    } else if (trimmed[i] === '|') {
      cells.push(current.trim());
      current = '';
    } else {
      current += trimmed[i];
    }
  }
  cells.push(current.trim());
  return cells;
}

function parseTableSeparator(line: string): TableAlign[] | null {
  const trimmed = line.trim();
  if (!trimmed.includes('|') || !trimmed.includes('-')) return null;
  const cells = splitTableRow(trimmed);
  if (cells.length === 0) return null;
  const aligns: TableAlign[] = [];
  for (const cell of cells) {
    if (!/^:?-{3,}:?$/.test(cell)) return null;
    if (cell.startsWith(':') && cell.endsWith(':')) aligns.push('center');
    else if (cell.endsWith(':')) aligns.push('right');
    else aligns.push('left');
  }
  return aligns;
}

function isTableStart(lines: string[], idx: number): boolean {
  if (idx + 1 >= lines.length) return false;
  if (!lines[idx].includes('|')) return false;
  const aligns = parseTableSeparator(lines[idx + 1]);
  if (!aligns) return false;
  const headers = splitTableRow(lines[idx]);
  return headers.length > 0 && headers.length === aligns.length;
}

function parseBlocks(markdown: string): Block[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const blocks: Block[] = [];
  let visualCount = 0;
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    // Blank line
    if (line.trim() === '') {
      i++;
      continue;
    }

    // Fenced code block
    const fence = /^```([a-zA-Z0-9_+-]*)\s*$/.exec(line.trim());
    if (fence) {
      const lang = fence[1] || '';
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push({ kind: 'code', lang, code: codeLines.join('\n') });
      continue;
    }

    // Standalone inline visual directive (capped per message)
    if (visualCount < MAX_VISUALS_PER_MESSAGE) {
      const directive = parseVisualDirectiveLine(line);
      if (directive) {
        visualCount++;
        blocks.push({ kind: 'visual', id: directive.id, title: directive.title });
        i++;
        continue;
      }
    }

    // GFM Markdown pipe table
    if (isTableStart(lines, i)) {
      const headers = splitTableRow(lines[i]);
      const aligns = parseTableSeparator(lines[i + 1]) ?? headers.map(() => 'left' as const);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].trim() !== '' && lines[i].includes('|')) {
        const rowCells = splitTableRow(lines[i]);
        // Normalize row cell count to header count.
        const padded = headers.map((_, cIdx) => rowCells[cIdx] ?? '');
        rows.push(padded);
        i++;
      }
      blocks.push({ kind: 'table', headers, aligns, rows });
      continue;
    }

    // Horizontal rule
    if (/^(?:---|\*\*\*|___)\s*$/.test(line.trim())) {
      blocks.push({ kind: 'hr' });
      i++;
      continue;
    }

    // Heading
    const heading = /^(#{1,4})\s+(.+)$/.exec(line);
    if (heading) {
      blocks.push({ kind: 'heading', level: heading[1].length, text: heading[2].trim() });
      i++;
      continue;
    }

    // Blockquote
    if (/^\s*>\s?/.test(line)) {
      const quoteLines: string[] = [];
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^\s*>\s?/, ''));
        i++;
      }
      blocks.push({ kind: 'quote', lines: quoteLines });
      continue;
    }

    // Unordered list
    if (/^\s*[-*•]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*•]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-*•]\s+/, ''));
        i++;
      }
      blocks.push({ kind: 'ul', items });
      continue;
    }

    // Ordered list
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*\d+\.\s+/, ''));
        i++;
      }
      blocks.push({ kind: 'ol', items });
      continue;
    }

    // Paragraph (stop on next blank line or structural block)
    const paraLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !/^```/.test(lines[i].trim()) &&
      !/^(#{1,4})\s+/.test(lines[i]) &&
      !/^\s*>\s?/.test(lines[i]) &&
      !/^\s*[-*•]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i]) &&
      !/^(?:---|\*\*\*|___)\s*$/.test(lines[i].trim()) &&
      !isTableStart(lines, i) &&
      !(visualCount < MAX_VISUALS_PER_MESSAGE && parseVisualDirectiveLine(lines[i]))
    ) {
      paraLines.push(lines[i]);
      i++;
    }
    if (paraLines.length > 0) {
      blocks.push({ kind: 'paragraph', lines: paraLines });
    }
  }

  return blocks;
}

export function ChatMarkdown({
  content,
  transport = null,
}: {
  content: string;
  transport?: DaemonTransport | null;
}) {
  const blocks = parseBlocks(content);
  if (blocks.length === 0) return null;

  return (
    <div
      className="space-y-2 leading-relaxed break-words"
      style={{ fontSize: 'var(--conduit-chat-font-size, 14px)' }}
    >
      {blocks.map((block, bIdx) => {
        const key = `b-${bIdx}`;
        switch (block.kind) {
          case 'code':
            return <CodeBlock key={key} lang={block.lang} code={block.code} />;
          case 'visual':
            return (
              <InlineVisualCard
                key={`${key}-${block.id}`}
                visualId={block.id}
                fallbackTitle={block.title}
                transport={transport}
              />
            );
          case 'table':
            return (
              <div
                key={key}
                className="my-2 overflow-x-auto rounded-lg border border-border/80 bg-background/55"
              >
                <table className="w-full border-collapse text-left">
                  <thead>
                    <tr className="border-b border-border/80 bg-panel/80">
                      {block.headers.map((header, hIdx) => {
                        const align = block.aligns[hIdx] ?? 'left';
                        return (
                          <th
                            key={`${key}-th-${hIdx}`}
                            className="px-3 py-2 font-semibold text-foreground/95 whitespace-nowrap"
                            style={{ textAlign: align }}
                          >
                            {renderInline(header, `${key}-th-${hIdx}`)}
                          </th>
                        );
                      })}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border/60">
                    {block.rows.map((row, rIdx) => (
                      <tr key={`${key}-tr-${rIdx}`} className="hover:bg-accent/25 transition-colors">
                        {row.map((cell, cIdx) => {
                          const align = block.aligns[cIdx] ?? 'left';
                          return (
                            <td
                              key={`${key}-td-${rIdx}-${cIdx}`}
                              className="px-3 py-2 align-top text-foreground/90"
                              style={{ textAlign: align }}
                            >
                              {renderInline(cell, `${key}-td-${rIdx}-${cIdx}`)}
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case 'hr':
            return <hr key={key} className="border-border/60 my-2" />;
          case 'heading': {
            const cls =
              block.level === 1
                ? 'text-sm font-bold text-foreground pt-1'
                : block.level === 2
                  ? 'text-[13px] font-semibold text-foreground pt-1'
                  : 'text-[12.5px] font-semibold text-foreground/95';
            return (
              <div key={key} className={cls}>
                {renderInline(block.text, key)}
              </div>
            );
          }
          case 'quote':
            return (
              <blockquote
                key={key}
                className="border-l-2 border-primary/55 bg-background/40 pl-3 pr-2 py-1.5 rounded-r-md text-foreground/85 space-y-1"
              >
                {block.lines.map((ql, qIdx) =>
                  ql.trim() === '' ? (
                    <div key={`${key}-q-${qIdx}`} className="h-1" />
                  ) : (
                    <p key={`${key}-q-${qIdx}`}>{renderInline(ql, `${key}-q-${qIdx}`)}</p>
                  ),
                )}
              </blockquote>
            );
          case 'ul':
            return (
              <ul key={key} className="list-disc pl-5 space-y-1">
                {block.items.map((item, iIdx) => (
                  <li key={`${key}-li-${iIdx}`}>{renderInline(item, `${key}-li-${iIdx}`)}</li>
                ))}
              </ul>
            );
          case 'ol':
            return (
              <ol key={key} className="list-decimal pl-5 space-y-1">
                {block.items.map((item, iIdx) => (
                  <li key={`${key}-oli-${iIdx}`}>{renderInline(item, `${key}-oli-${iIdx}`)}</li>
                ))}
              </ol>
            );
          case 'paragraph':
            return (
              <p key={key} className="whitespace-pre-wrap">
                {block.lines.map((pl, pIdx) => (
                  <span key={`${key}-p-${pIdx}`}>
                    {pIdx > 0 && '\n'}
                    {renderInline(pl, `${key}-p-${pIdx}`)}
                  </span>
                ))}
              </p>
            );
        }
      })}
    </div>
  );
}
