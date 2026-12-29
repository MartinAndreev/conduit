import * as React from 'react';
import ReactMarkdown, { type Components, type Options } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { cn } from '@/shared/lib/utils';
import { Code } from './code';
import { Link } from './link';

export interface MarkdownProps {
  content: string;
  /** `message` for chat bubbles, `document` for notes and longer texts. */
  variant?: 'message' | 'document';
  className?: string;
  /** Opens a link; without it (and without `renderLink`) links are plain text. */
  onOpenLink?: (href: string) => void;
  renderLink?: (link: { href: string; children: React.ReactNode }) => React.ReactNode;
  /** Without it an image is only a link, so showing content loads nothing. */
  renderImage?: (image: { src: string; alt: string; title?: string }) => React.ReactNode;
  renderCodeBlock?: (block: { language: string; code: string }) => React.ReactNode;
  /** Applied to the text of headings, paragraphs, list items and cells. */
  renderText?: (children: React.ReactNode) => React.ReactNode;
  /** Decides which addresses reach `renderLink` and `renderImage`. */
  urlTransform?: (url: string) => string;
  remarkPlugins?: NonNullable<Options['remarkPlugins']>;
}

const VARIANTS = {
  message: {
    root: 'space-y-2 leading-relaxed break-words',
    h1: 'text-[1.12em] font-bold text-foreground pt-1',
    h2: 'text-[1.06em] font-semibold text-foreground pt-1',
    h3: 'text-[1em] font-semibold text-foreground/95 pt-0.5',
    h4: 'text-[0.96em] font-semibold text-foreground/90',
    h5: undefined,
    p: 'whitespace-pre-wrap',
    em: 'italic',
    hr: 'border-border/60 my-2',
    blockquote: 'border-l-2 border-primary/55 bg-background/40 pl-3 pr-2 py-1.5 rounded-r-md text-foreground/85 space-y-1',
    ul: 'list-disc pl-5 space-y-1',
    ol: 'list-decimal pl-5 space-y-1',
    li: 'leading-relaxed',
  },
  document: {
    root: 'space-y-3 text-[12.5px] leading-relaxed text-foreground/90',
    h1: 'text-base font-semibold text-foreground border-b border-border/60 pb-1',
    h2: 'text-sm font-semibold text-foreground pt-1',
    h3: 'text-xs font-semibold text-foreground/95 uppercase tracking-wide pt-0.5',
    h4: 'text-xs font-semibold text-foreground/95 uppercase tracking-wide pt-0.5',
    h5: 'text-xs font-semibold text-foreground/95 uppercase tracking-wide pt-0.5',
    p: undefined,
    em: 'italic text-foreground/90',
    hr: 'border-border/70',
    blockquote: 'border-l-2 border-primary/60 bg-primary/5 pl-3 py-1.5 pr-2 rounded-r text-muted-foreground space-y-1',
    ul: 'space-y-1 pl-4 list-disc',
    ol: 'space-y-1 pl-4 list-decimal',
    li: undefined,
  },
};

// The element overrides are fixed components that read the slots from here. Building them per
// render would give them new identities and remount the whole message on every streamed chunk.
const SlotsContext = React.createContext<MarkdownProps>({ content: '' });

function useSlots() {
  const slots = React.useContext(SlotsContext);
  const variant = slots.variant ?? 'message';
  return {
    ...slots,
    variant,
    styles: VARIANTS[variant],
    text: slots.renderText ?? ((children: React.ReactNode) => children),
  };
}

type TextTag = 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'p' | 'em';

function textElement(Tag: TextTag | 'h6') {
  return function MarkdownText({ children }: { children?: React.ReactNode }) {
    const { styles, text } = useSlots();
    return <Tag className={styles[Tag === 'h6' ? 'h5' : Tag]}>{text(children)}</Tag>;
  };
}

function MarkdownLink({ href, children }: { href?: string; children?: React.ReactNode }) {
  const { renderLink, onOpenLink } = useSlots();
  if (renderLink) return <>{renderLink({ href: href ?? '', children })}</>;
  if (!href || !onOpenLink) return <span>{children}</span>;
  return (
    <Link href={href} onOpen={onOpenLink}>
      {children}
    </Link>
  );
}

const components: Components = {
  h1: textElement('h1'),
  h2: textElement('h2'),
  h3: textElement('h3'),
  h4: textElement('h4'),
  h5: textElement('h5'),
  h6: textElement('h6'),
  p: textElement('p'),
  em: textElement('em'),
  strong: function Strong({ children }) {
    return <strong className="font-semibold text-foreground">{useSlots().text(children)}</strong>;
  },
  del: ({ children }) => <del className="line-through text-muted-foreground">{children}</del>,
  hr: function Rule() {
    return <hr className={useSlots().styles.hr} />;
  },
  blockquote: function Quote({ children }) {
    return <blockquote className={useSlots().styles.blockquote}>{children}</blockquote>;
  },
  ul: function Bullets({ children }) {
    return <ul className={useSlots().styles.ul}>{children}</ul>;
  },
  ol: function Numbers({ children, start }) {
    return (
      <ol className={useSlots().styles.ol} start={start}>
        {children}
      </ol>
    );
  },
  li: function Item({ children, node, className }) {
    const { variant, styles, text } = useSlots();
    if (variant === 'document' && className?.includes('task-list-item')) {
      // A loose list puts the box inside a paragraph.
      const nodes = node?.children.flatMap((c) => (c.type === 'element' && c.tagName === 'p' ? c.children : [c]));
      const checked = nodes?.some((c) => c.type === 'element' && c.tagName === 'input' && c.properties.checked);
      return (
        <li className="list-none -ml-4 flex items-start gap-2">
          <span
            className={cn(
              'mt-0.5 inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border text-[9px]',
              checked ? 'border-emerald-500/60 bg-emerald-500/20 text-emerald-300' : 'border-border bg-background',
            )}
          >
            {checked ? '✓' : ''}
          </span>
          <span className={cn('min-w-0', checked && 'line-through text-muted-foreground')}>{text(children)}</span>
        </li>
      );
    }
    return <li className={styles.li}>{text(children)}</li>;
  },
  input: function TaskBox({ type, checked }) {
    const { variant } = useSlots();
    if (type !== 'checkbox' || variant === 'document') return null;
    return <input type="checkbox" checked={Boolean(checked)} readOnly className="mr-1.5 align-middle accent-violet-500" />;
  },
  a: MarkdownLink,
  img: function Image({ src, alt, title }) {
    const { renderImage } = useSlots();
    const source = typeof src === 'string' ? src : '';
    if (renderImage) return <>{renderImage({ src: source, alt: alt ?? '', title })}</>;
    return <MarkdownLink href={source}>{alt || source}</MarkdownLink>;
  },
  pre: function Block({ children }) {
    const { renderCodeBlock } = useSlots();
    let language = '';
    let code = String(children ?? '');
    if (React.isValidElement<{ className?: string; children?: React.ReactNode }>(children)) {
      language = /language-([a-zA-Z0-9_+-]+)/.exec(children.props.className ?? '')?.[1] ?? '';
      code = String(children.props.children ?? '').replace(/\n$/, '');
    }
    if (renderCodeBlock) return <>{renderCodeBlock({ language, code })}</>;
    return (
      <Code block language={language}>
        {code}
      </Code>
    );
  },
  code: function InlineCode({ className, children }) {
    const { variant } = useSlots();
    // Fenced blocks are drawn by `pre` above.
    if (className && /language-/.test(className)) return <code className={className}>{children}</code>;
    if (variant === 'document') {
      return <code className="rounded bg-secondary/90 px-1.5 py-0.5 font-mono text-[11px] text-foreground">{children}</code>;
    }
    return <Code>{children}</Code>;
  },
  table: ({ children }) => (
    <div className="my-2 overflow-x-auto rounded-lg border border-border/80 bg-background/55">
      <table className="w-full border-collapse text-left">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="border-b border-border/80 bg-panel/80">{children}</thead>,
  tbody: ({ children }) => <tbody className="divide-y divide-border/60">{children}</tbody>,
  tr: ({ children }) => <tr className="hover:bg-accent/25 transition-colors">{children}</tr>,
  th: function HeadCell({ style, children }) {
    return (
      <th className="px-3 py-2 font-semibold text-foreground/95 whitespace-nowrap" style={style}>
        {useSlots().text(children)}
      </th>
    );
  },
  td: function Cell({ style, children }) {
    return (
      <td className="px-3 py-2 align-top text-foreground/90" style={style}>
        {useSlots().text(children)}
      </td>
    );
  },
};

function webOrMail(url: string): string {
  return /^(https?:\/\/|mailto:)/i.test(url.trim()) ? url.trim() : '';
}

/** Markdown without raw HTML: tags in the content are shown as text. */
export function Markdown(props: MarkdownProps) {
  const { content, variant = 'message', className, urlTransform = webOrMail, remarkPlugins = [] } = props;
  return (
    <SlotsContext.Provider value={props}>
      <div className={cn(VARIANTS[variant].root, className)}>
        <ReactMarkdown
          remarkPlugins={[remarkGfm, ...remarkPlugins]}
          components={components}
          urlTransform={urlTransform}
        >
          {content}
        </ReactMarkdown>
      </div>
    </SlotsContext.Provider>
  );
}
