import * as React from 'react';
import * as CollapsiblePrimitive from '@radix-ui/react-collapsible';
import { cva, type VariantProps } from 'class-variance-authority';
import { ChevronRight } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

const collapsibleVariants = cva('min-w-0 text-xs', {
  variants: {
    variant: {
      plain: '',
      card: 'rounded-lg border border-border/80 bg-card px-2 py-1',
    },
  },
  defaultVariants: { variant: 'plain' },
});

export interface CollapsibleProps
  extends Omit<React.ComponentPropsWithoutRef<typeof CollapsiblePrimitive.Root>, 'title'>,
    VariantProps<typeof collapsibleVariants> {
  title: React.ReactNode;
}

export function Collapsible({ title, variant, className, children, ...props }: CollapsibleProps) {
  return (
    <CollapsiblePrimitive.Root className={cn(collapsibleVariants({ variant }), className)} {...props}>
      <CollapsiblePrimitive.Trigger className="group flex w-full cursor-pointer items-center gap-1.5 rounded py-1 text-left font-medium text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:cursor-default disabled:opacity-45">
        <ChevronRight
          aria-hidden
          className="h-3.5 w-3.5 shrink-0 text-muted-foreground transition-transform group-data-[state=open]:rotate-90"
        />
        <span className="min-w-0 flex-1 break-words">{title}</span>
      </CollapsiblePrimitive.Trigger>
      <CollapsiblePrimitive.Content className="pl-5 pb-1 pt-1">{children}</CollapsiblePrimitive.Content>
    </CollapsiblePrimitive.Root>
  );
}
