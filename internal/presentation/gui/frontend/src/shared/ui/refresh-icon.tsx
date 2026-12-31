import { Check, RefreshCw } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import type { RefreshState } from '@/shared/lib/useRefresh';

/** Turns while the refresh runs, and is a tick for a moment after it. */
export function RefreshIcon({ state, className }: { state: RefreshState; className?: string }) {
  if (state === 'done') return <Check aria-hidden className={cn('shrink-0 text-emerald-400', className)} />;
  return <RefreshCw aria-hidden className={cn('shrink-0', state === 'running' && 'animate-spin', className)} />;
}
