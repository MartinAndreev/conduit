import { useEffect, useState, type ReactNode } from 'react';
import { Check, Copy } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

export interface KeyValueItem {
  label: string;
  /** An empty value is shown as a dash. */
  value: ReactNode;
  /** Adds a copy button with this text. */
  copyText?: string;
}

/** Names on the left, values on the right, like the columns of one record. */
export function KeyValue({ items, className }: { items: KeyValueItem[]; className?: string }) {
  return (
    <dl className={cn('grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-3 gap-y-1 text-[11px]', className)}>
      {items.map(({ label, value, copyText }, index) => (
        <div key={index} className="group/item col-span-2 grid grid-cols-subgrid items-start">
          <dt className="break-words text-muted-foreground">{label}</dt>
          <dd className="flex min-w-0 items-start gap-1.5 text-foreground/90">
            <span className="min-w-0 break-words [overflow-wrap:anywhere]">
              {value === undefined || value === null || value === '' ? (
                <span className="text-muted-foreground/70">—</span>
              ) : (
                value
              )}
            </span>
            {copyText !== undefined && <CopyButton label={label} text={copyText} />}
          </dd>
        </div>
      ))}
    </dl>
  );
}

function CopyButton({ label, text }: { label: string; text: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(timer);
  }, [copied]);

  return (
    <button
      type="button"
      aria-label={copied ? `Copied ${label}` : `Copy ${label}`}
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(
          () => setCopied(true),
          () => {},
        );
      }}
      className="mt-0.5 shrink-0 cursor-pointer rounded text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring group-hover/item:opacity-100"
    >
      {copied ? <Check className="h-3 w-3 text-success" /> : <Copy className="h-3 w-3" />}
    </button>
  );
}
