import * as React from 'react';
import * as CheckboxPrimitive from '@radix-ui/react-checkbox';
import { Check, Minus } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

// Styled by aria-checked, because a tooltip around the control overwrites data-state.
export function Checkbox({ className, ...props }: React.ComponentPropsWithRef<typeof CheckboxPrimitive.Root>) {
  return (
    <CheckboxPrimitive.Root
      className={cn(
        'group/checkbox flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded border border-border bg-background text-primary-foreground transition-colors',
        'aria-checked:border-primary aria-checked:bg-primary aria-[checked=mixed]:border-primary aria-[checked=mixed]:bg-primary',
        'focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    >
      <CheckboxPrimitive.Indicator>
        <Check className="h-3 w-3 group-aria-[checked=mixed]/checkbox:hidden" />
        <Minus className="hidden h-3 w-3 group-aria-[checked=mixed]/checkbox:block" />
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}
