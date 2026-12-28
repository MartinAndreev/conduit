import type { ReactNode } from 'react';
import { cn } from '@/shared/lib/utils';

export interface EmptyStateProps {
  icon?: ReactNode;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  /** A dashed box, for an empty section in a page that has other content. */
  bordered?: boolean;
  className?: string;
}

export function EmptyState({ icon, title, children, action, bordered = false, className }: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex flex-col items-center gap-1.5 px-3 py-4 text-center text-[11px] text-muted-foreground [&>svg]:h-5 [&>svg]:w-5',
        bordered && 'rounded-lg border border-dashed border-border/70 bg-background/40',
        className,
      )}
    >
      {icon}
      {title && <div className="text-xs font-medium text-foreground">{title}</div>}
      {children && <div>{children}</div>}
      {action && <div className="pt-1">{action}</div>}
    </div>
  );
}
