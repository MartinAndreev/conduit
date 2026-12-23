import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/shared/lib/utils';

const badgeVariants = cva(
  'inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-medium leading-none tracking-tight border',
  {
    variants: {
      variant: {
        default: 'bg-primary/15 text-violet-300 border-primary/30',
        secondary: 'bg-secondary text-muted-foreground border-border/80',
        outline: 'bg-transparent text-muted-foreground border-border',
        success: 'bg-emerald-500/12 text-emerald-300 border-emerald-500/30',
        warning: 'bg-amber-500/12 text-amber-300 border-amber-500/30',
        destructive: 'bg-rose-500/12 text-rose-300 border-rose-500/30',
        info: 'bg-sky-500/12 text-sky-300 border-sky-500/30',
      },
    },
    defaultVariants: {
      variant: 'secondary',
    },
  },
);

export interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement>, VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />;
}
