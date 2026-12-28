import { Children, useMemo, type ReactNode } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import { SmartLink } from '@/shared/ui/link-hover-popover';
import { Markdown } from '@/shared/ui/markdown';
import {
  MAX_FILES_PER_MESSAGE,
  MAX_VISUALS_PER_MESSAGE,
  parseFileDirectiveLine,
  parseVisualDirectiveLine,
  type FileDirective,
} from '../lib/visualShell';
import { ProjectFileCard } from './ChatFileCard';
import { InlineVisualCard } from './InlineVisualCard';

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
  if (/^https?:\/\//i.test(trimmed) || /^file:\/\//i.test(trimmed) || /^mailto:/i.test(trimmed)) {
    return trimmed;
  }
  return '';
}

type Segment =
  | { kind: 'markdown'; text: string }
  | { kind: 'visual'; id: string; title: string }
  | { kind: 'file'; file: FileDirective };

function splitSegments(markdown: string): Segment[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const segments: Segment[] = [];
  let buffer: string[] = [];
  let inFence = false;
  let visualCount = 0;
  let fileCount = 0;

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
    if (!inFence && fileCount < MAX_FILES_PER_MESSAGE) {
      const file = parseFileDirectiveLine(line);
      if (file) {
        flush();
        fileCount++;
        segments.push({ kind: 'file', file });
        continue;
      }
    }
    buffer.push(line);
  }
  flush();
  return segments;
}

function renderLink({ href, children }: { href: string; children: ReactNode }) {
  if (!href) return <span>{children}</span>;
  return <SmartLink href={href}>{children}</SmartLink>;
}

function renderImage({ src, alt, title }: { src: string; alt: string; title?: string }) {
  return <img src={src || undefined} alt={alt} title={title} />;
}

export function ChatMarkdown({
  content,
  transport = null,
}: {
  content: string;
  transport?: DaemonTransport | null;
}) {
  const segments = useMemo(() => splitSegments(content), [content]);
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
        ) : seg.kind === 'file' ? (
          <ProjectFileCard key={`f-${idx}-${seg.file.path}`} file={seg.file} />
        ) : (
          <Markdown
            key={`md-${idx}`}
            content={seg.text}
            urlTransform={safeUrlTransform}
            renderText={highlightMentions}
            renderLink={renderLink}
            renderImage={renderImage}
          />
        ),
      )}
    </div>
  );
}
