import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

const calloutVariants = cva('flex items-start gap-2 text-[11px] leading-normal', {
  variants: {
    tone: {
      info: 'border-primary/35 bg-primary/10 text-foreground',
      success: 'border-success/35 bg-success/10 text-success',
      warning: 'border-warning/40 bg-warning/10 text-warning',
      danger: 'border-destructive/40 bg-destructive/10 text-destructive',
    },
    /** `banner` fills the width under a header, `box` stands between other content. */
    variant: {
      box: 'rounded-lg border px-3 py-2',
      banner: 'border-b px-3 py-1.5',
    },
  },
  defaultVariants: { tone: 'info', variant: 'box' },
});

const ICONS = { info: Info, success: CheckCircle2, warning: AlertTriangle, danger: AlertCircle };
// A problem is read out at once, a success when there is a pause, the rest only in reading order.
const ROLES = { info: undefined, success: 'status', warning: undefined, danger: 'alert' };

export interface CalloutProps
  extends Omit<React.HTMLAttributes<HTMLDivElement>, 'title'>,
    VariantProps<typeof calloutVariants> {
  title?: React.ReactNode;
  action?: React.ReactNode;
  onDismiss?: () => void;
}

export function Callout({ tone, variant, title, action, onDismiss, className, children, ...props }: CalloutProps) {
  const Icon = ICONS[tone ?? 'info'];
  return (
    <div role={ROLES[tone ?? 'info']} className={cn(calloutVariants({ tone, variant }), className)} {...props}>
      <Icon aria-hidden className="mt-px h-3.5 w-3.5 shrink-0" />
      <div className="min-w-0 flex-1 break-words">
        {title && <div className="font-medium">{title}</div>}
        {children && <div className={cn(title && 'opacity-85')}>{children}</div>}
        {action && <div className="pt-2">{action}</div>}
      </div>
      {onDismiss && (
        <button
          type="button"
          aria-label="Dismiss"
          onClick={onDismiss}
          className="-mr-1 shrink-0 cursor-pointer rounded p-0.5 opacity-70 hover:opacity-100 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
        >
          <X className="h-3 w-3" />
        </button>
      )}
    </div>
  );
}
