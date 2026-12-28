import * as React from 'react';
import { Slot } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/shared/lib/utils';

const cardVariants = cva('border', {
  variants: {
    variant: {
      surface: 'rounded-xl border-border bg-card text-card-foreground',
      /** Inside a dialog, a popover or another card. */
      inset: 'rounded-lg border-border/70 bg-background/60',
    },
    padding: { none: '', sm: 'p-2', md: 'p-2.5', lg: 'p-4' },
  },
  defaultVariants: { variant: 'surface', padding: 'lg' },
});

export interface CardProps extends React.ComponentPropsWithRef<'div'>, VariantProps<typeof cardVariants> {
  asChild?: boolean;
}

export function Card({ variant, padding, asChild = false, className, ...props }: CardProps) {
  const Comp = asChild ? Slot : 'div';
  return <Comp className={cn(cardVariants({ variant, padding }), className)} {...props} />;
}
