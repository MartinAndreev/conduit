import { cva } from 'class-variance-authority';

/** Shared by DropdownMenu and ContextMenu, so both look the same. */
export const menuContentClass =
  'z-50 min-w-40 overflow-y-auto rounded-lg border border-border bg-popover p-1 text-xs text-popover-foreground shadow-xl focus:outline-none';

export const menuItemVariants = cva(
  'relative flex cursor-pointer select-none items-center gap-2 rounded-md px-2 py-1.5 outline-none transition-colors data-[disabled]:pointer-events-none data-[disabled]:opacity-45 [&_svg]:h-3.5 [&_svg]:w-3.5 [&_svg]:shrink-0',
  {
    variants: {
      destructive: {
        true: 'text-destructive data-[highlighted]:bg-destructive/15',
        false:
          'text-foreground/90 data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground [&_svg]:text-muted-foreground',
      },
    },
    defaultVariants: { destructive: false },
  },
);

export const menuLabelClass =
  'px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground';

export const menuSeparatorClass = '-mx-1 my-1 h-px bg-border/70';

export const menuShortcutClass = 'ml-auto pl-4 font-mono text-[10px] text-muted-foreground';
