import type { ReactNode } from 'react';
import { Loader2 } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

const SIZES = { sm: 'h-3 w-3', md: 'h-3.5 w-3.5', lg: 'h-4 w-4', xl: 'h-5 w-5' };

export interface SpinnerProps {
  size?: keyof typeof SIZES;
  className?: string;
}

/** Only the icon. Use it in a button or a row whose text already says what is going on. */
export function Spinner({ size = 'md', className }: SpinnerProps) {
  return <Loader2 aria-hidden className={cn('shrink-0 animate-spin', SIZES[size], className)} />;
}

/** Fills a panel while its content loads, and tells screen readers about it. */
export function LoadingState({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div
      role="status"
      className={cn('flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground', className)}
    >
      <Spinner size="lg" />
      <span>{children}</span>
    </div>
  );
}
