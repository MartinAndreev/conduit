import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/shared/lib/utils';

const gap = { none: 'gap-0', xs: 'gap-1', sm: 'gap-2', md: 'gap-3', lg: 'gap-4', xl: 'gap-6' };
const align = {
  start: 'items-start',
  center: 'items-center',
  end: 'items-end',
  stretch: 'items-stretch',
  baseline: 'items-baseline',
};
const justify = {
  start: 'justify-start',
  center: 'justify-center',
  end: 'justify-end',
  between: 'justify-between',
  around: 'justify-around',
};

const flexVariants = cva('flex min-w-0', {
  variants: {
    direction: { column: 'flex-col', row: 'flex-row' },
    gap,
    align,
    justify,
    wrap: { true: 'flex-wrap', false: 'flex-nowrap' },
  },
  defaultVariants: { gap: 'sm', justify: 'start', wrap: false },
});

type FlexVariants = Omit<VariantProps<typeof flexVariants>, 'direction'>;
export type StackProps = React.HTMLAttributes<HTMLDivElement> & FlexVariants;

export function Stack({ gap, align = 'stretch', justify, wrap, className, ...props }: StackProps) {
  return (
    <div className={cn(flexVariants({ direction: 'column', gap, align, justify, wrap }), className)} {...props} />
  );
}

export function Row({ gap, align = 'center', justify, wrap, className, ...props }: StackProps) {
  return <div className={cn(flexVariants({ direction: 'row', gap, align, justify, wrap }), className)} {...props} />;
}

const gridVariants = cva('grid min-w-0', {
  variants: {
    columns: {
      1: 'grid-cols-1',
      2: 'grid-cols-2',
      3: 'grid-cols-3',
      4: 'grid-cols-4',
      6: 'grid-cols-6',
      // As many as fit, none narrower than 12rem.
      auto: 'grid-cols-[repeat(auto-fill,minmax(min(12rem,100%),1fr))]',
    },
    gap,
    align,
  },
  defaultVariants: { columns: 2, gap: 'sm', align: 'stretch' },
});

export type GridProps = React.HTMLAttributes<HTMLDivElement> & VariantProps<typeof gridVariants>;

export function Grid({ columns, gap, align, className, ...props }: GridProps) {
  return <div className={cn(gridVariants({ columns, gap, align }), className)} {...props} />;
}
