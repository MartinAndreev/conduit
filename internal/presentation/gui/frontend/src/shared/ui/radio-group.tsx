import * as React from 'react';
import * as RadioGroupPrimitive from '@radix-ui/react-radio-group';
import { cn } from '@/shared/lib/utils';
import { FieldContext, useFieldControl } from './field-context';

type Variant = 'list' | 'segmented' | 'boxes';

const VariantContext = React.createContext<Variant>('list');

const GROUP: Record<Variant, string> = {
  list: 'flex flex-col gap-1.5',
  segmented: 'inline-flex items-center rounded-md border border-border/80 bg-background/70 p-0.5 text-[10.5px]',
  boxes: 'grid grid-cols-2 gap-1.5 text-[11px]',
};

const focusRing = 'focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring';

// Styled by aria-checked, because a tooltip around the item overwrites data-state.
const ITEM: Record<Exclude<Variant, 'list'>, string> = {
  segmented:
    'inline-flex cursor-pointer items-center gap-1 rounded px-2 py-0.5 font-medium text-muted-foreground transition-colors hover:text-foreground aria-checked:bg-accent aria-checked:text-foreground disabled:cursor-not-allowed disabled:opacity-45',
  boxes:
    'cursor-pointer rounded-md border border-border bg-background/60 px-2.5 py-1.5 font-medium text-muted-foreground transition-colors hover:text-foreground aria-checked:border-primary/60 aria-checked:bg-primary/15 aria-checked:text-foreground disabled:cursor-not-allowed disabled:opacity-45',
};

export interface RadioGroupProps extends React.ComponentPropsWithRef<typeof RadioGroupPrimitive.Root> {
  /** `segmented` for a few short choices in a row, `boxes` for choices with longer names. */
  variant?: Variant;
}

export function RadioGroup({ variant = 'list', className, ...props }: RadioGroupProps) {
  const field = React.useContext(FieldContext);
  return (
    <VariantContext.Provider value={variant}>
      <RadioGroupPrimitive.Root
        aria-labelledby={field?.labelId}
        className={cn(GROUP[variant], className)}
        {...props}
        {...useFieldControl(props)}
      />
    </VariantContext.Provider>
  );
}

export function RadioGroupItem({
  className,
  children,
  ...props
}: React.ComponentPropsWithRef<typeof RadioGroupPrimitive.Item>) {
  const variant = React.useContext(VariantContext);
  if (variant !== 'list') {
    return (
      <RadioGroupPrimitive.Item className={cn(ITEM[variant], focusRing, className)} {...props}>
        {children}
      </RadioGroupPrimitive.Item>
    );
  }
  return (
    <label className={cn('flex cursor-pointer items-start gap-2 text-xs has-disabled:cursor-not-allowed', className)}>
      <RadioGroupPrimitive.Item
        className={cn(
          'mt-px flex h-3.5 w-3.5 shrink-0 cursor-pointer items-center justify-center rounded-full border border-border bg-background transition-colors aria-checked:border-primary disabled:cursor-not-allowed disabled:opacity-50',
          focusRing,
        )}
        {...props}
      >
        <RadioGroupPrimitive.Indicator className="h-1.5 w-1.5 rounded-full bg-primary" />
      </RadioGroupPrimitive.Item>
      <span className="min-w-0">{children}</span>
    </label>
  );
}
