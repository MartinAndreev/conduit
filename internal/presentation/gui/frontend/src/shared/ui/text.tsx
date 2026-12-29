import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/shared/lib/utils';

const textVariants = cva('min-w-0 break-words', {
  variants: {
    tone: {
      default: 'text-foreground',
      muted: 'text-muted-foreground',
      accent: 'text-primary',
      success: 'text-success',
      warning: 'text-warning',
      danger: 'text-destructive',
    },
    size: { xs: 'text-[11px]', sm: 'text-xs', md: 'text-[13px]', lg: 'text-sm' },
    weight: { normal: 'font-normal', medium: 'font-medium', semibold: 'font-semibold', bold: 'font-bold' },
    truncate: { true: 'block max-w-full truncate', false: '' },
  },
  defaultVariants: { tone: 'default', size: 'sm', weight: 'normal', truncate: false },
});

export interface TextProps extends React.HTMLAttributes<HTMLElement>, VariantProps<typeof textVariants> {
  /** Sits inside a line of text instead of being its own paragraph. */
  inline?: boolean;
}

export function Text({ tone, size, weight, truncate, inline, className, ...props }: TextProps) {
  const Comp = inline ? 'span' : 'p';
  return <Comp className={cn(textVariants({ tone, size, weight, truncate }), className)} {...props} />;
}

const headingVariants = cva('min-w-0 break-words', {
  variants: {
    level: {
      1: 'text-base font-semibold text-foreground',
      2: 'text-sm font-semibold text-foreground',
      3: 'text-xs font-semibold text-foreground',
      4: 'text-[11px] font-medium uppercase tracking-wider text-muted-foreground',
    },
    truncate: { true: 'truncate', false: '' },
  },
  defaultVariants: { level: 2, truncate: false },
});

export interface HeadingProps extends React.HTMLAttributes<HTMLHeadingElement> {
  level?: 1 | 2 | 3 | 4;
  truncate?: boolean;
}

export function Heading({ level = 2, truncate, className, ...props }: HeadingProps) {
  const Comp = `h${level}` as const;
  return <Comp className={cn(headingVariants({ level, truncate }), className)} {...props} />;
}
