import * as React from 'react';
import { Check, Copy } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';

const codeFontSize = { fontSize: 'var(--conduit-code-font-size, 12.5px)' };

export interface CodeProps {
  children: string | React.ReactNode;
  /** A framed block with a copy button instead of a piece of a line. */
  block?: boolean;
  /** Shown in the header of a block. */
  language?: string;
  locale?: Locale;
  className?: string;
}

export function Code({ children, block, language, locale, className }: CodeProps) {
  if (block) {
    return <CodeBlock code={String(children ?? '')} language={language} locale={locale} className={className} />;
  }
  return (
    <code
      className={cn('rounded bg-background/80 border border-border/60 px-1 py-0.5 font-mono text-violet-200', className)}
      style={codeFontSize}
    >
      {children}
    </code>
  );
}

function CodeBlock({
  code,
  language,
  locale = 'en',
  className,
}: {
  code: string;
  language?: string;
  locale?: Locale;
  className?: string;
}) {
  const [copied, setCopied] = React.useState(false);

  const handleCopy = () => {
    void navigator.clipboard?.writeText(code).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    });
  };

  return (
    <div className={cn('my-2 overflow-hidden rounded-lg border border-border/80 bg-background/85', className)}>
      <div className="flex items-center justify-between border-b border-border/60 bg-panel/70 px-2.5 py-1 text-[10px] text-muted-foreground">
        <span className="font-mono uppercase tracking-wider">{language || 'code'}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer transition-colors"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
          <span>{t(locale, copied ? 'code.copied' : 'code.copy')}</span>
        </button>
      </div>
      <pre className="overflow-x-auto px-3 py-2 font-mono leading-relaxed text-foreground/95" style={codeFontSize}>
        <code>{code}</code>
      </pre>
    </div>
  );
}
