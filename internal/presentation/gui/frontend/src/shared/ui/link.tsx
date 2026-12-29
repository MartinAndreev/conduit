import * as React from 'react';
import { cn } from '@/shared/lib/utils';

const SCHEMES = new Set(['http:', 'https:', 'mailto:']);

/** The normalised address when it may be opened, otherwise null. */
function allowedHref(href: string): string | null {
  try {
    const url = new URL(href);
    return SCHEMES.has(url.protocol) ? url.href : null;
  } catch {
    return null;
  }
}

export interface LinkProps {
  href: string;
  /** The only way the link opens; nothing is navigated by the browser. */
  onOpen: (href: string) => void;
  children?: React.ReactNode;
  className?: string;
}

export function Link({ href, onOpen, children, className }: LinkProps) {
  const target = allowedHref(href);
  const label = children ?? href;
  if (!target) return <span className={cn('break-words', className)}>{label}</span>;

  const open = (e: React.MouseEvent) => {
    e.preventDefault();
    onOpen(target);
  };
  return (
    <a
      href={target}
      onClick={open}
      onAuxClick={(e) => e.preventDefault()}
      className={cn(
        'cursor-pointer break-words text-violet-300 underline decoration-violet-400/50 underline-offset-2 hover:text-violet-200',
        className,
      )}
    >
      {label}
    </a>
  );
}
