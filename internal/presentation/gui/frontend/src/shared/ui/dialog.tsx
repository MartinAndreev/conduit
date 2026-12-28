import * as React from 'react';
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { cva, type VariantProps } from 'class-variance-authority';
import { X } from 'lucide-react';
import { getFocusOrigin } from '@/shared/lib/focus-origin';
import { cn } from '@/shared/lib/utils';
import { Button } from './button';

export const Dialog = DialogPrimitive.Root;
export const DialogTrigger = DialogPrimitive.Trigger;
export const DialogClose = DialogPrimitive.Close;

const overlayVariants = cva('fixed inset-0 z-50 flex bg-black/60 backdrop-blur-[2px]', {
  variants: {
    side: {
      center: 'items-center justify-center p-4',
      left: 'justify-start',
      right: 'justify-end',
      bottom: 'items-end',
    },
  },
  defaultVariants: { side: 'center' },
});

const contentVariants = cva('flex flex-col shadow-2xl focus:outline-none', {
  variants: {
    side: {
      center: 'max-h-full w-full overflow-y-auto rounded-xl border border-border bg-card text-card-foreground',
      left: 'h-full bg-panel pt-[env(safe-area-inset-top)] text-foreground',
      right: 'h-full bg-panel pt-[env(safe-area-inset-top)] text-foreground',
      bottom: 'w-full rounded-t-2xl border-t border-border bg-panel text-foreground',
    },
    size: { sm: 'max-w-sm', md: 'max-w-md', lg: 'max-w-lg', xl: 'max-w-2xl', full: 'max-w-[940px]', auto: '' },
  },
  defaultVariants: { side: 'center', size: 'md' },
});

export interface DialogContentProps
  extends React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content>,
    VariantProps<typeof contentVariants> {
  /** False while an action must not be interrupted: Escape and clicks outside do nothing. */
  dismissible?: boolean;
  /** False for forms where a stray click would lose typed text. Escape still closes. */
  closeOnOutsideClick?: boolean;
  overlayClassName?: string;
}

export function DialogContent({ side, overlayClassName, ...props }: DialogContentProps) {
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className={cn(overlayVariants({ side }), overlayClassName)}>
        <DialogPanel side={side} {...props} />
      </DialogPrimitive.Overlay>
    </DialogPrimitive.Portal>
  );
}

/**
 * A panel beside a view that stays usable, like the story viewer next to the board.
 * Needs `<Dialog modal={false}>`. Escape closes it; clicks and focus outside do not.
 */
export function SidePanelContent({ className, ...props }: Omit<DialogContentProps, 'side' | 'overlayClassName'>) {
  return (
    <DialogPrimitive.Portal>
      <DialogPanel
        side="right"
        size="auto"
        aria-modal={undefined}
        closeOnOutsideClick={false}
        className={cn('fixed inset-y-0 right-0 z-40 w-full border-l border-border', className)}
        {...props}
      />
    </DialogPrimitive.Portal>
  );
}

// Mounted only while the dialog is open, so the first render still sees what had focus before it.
function DialogPanel({
  side,
  size,
  className,
  dismissible = true,
  closeOnOutsideClick = true,
  onCloseAutoFocus,
  onEscapeKeyDown,
  onInteractOutside,
  ...props
}: Omit<DialogContentProps, 'overlayClassName'>) {
  const [origin] = React.useState(getFocusOrigin);
  return (
    <DialogPrimitive.Content
      aria-modal
      className={cn(contentVariants({ side, size }), className)}
      onCloseAutoFocus={(event) => {
        onCloseAutoFocus?.(event);
        if (event.defaultPrevented) return;
        event.preventDefault();
        if (origin?.isConnected) origin.focus();
      }}
      onEscapeKeyDown={(event) => {
        // One Escape closes one layer, also when a hand-made popover listens on window.
        event.stopPropagation();
        onEscapeKeyDown?.(event);
        if (!dismissible) event.preventDefault();
      }}
      onInteractOutside={(event) => {
        onInteractOutside?.(event);
        const onToast = event.target instanceof Element && event.target.closest('[data-toast-viewport]');
        if (!dismissible || !closeOnOutsideClick || onToast) event.preventDefault();
      }}
      {...props}
    />
  );
}

export function DialogHeader({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn('flex shrink-0 items-center justify-between gap-2 border-b border-border px-5 py-3', className)}
      {...props}
    />
  );
}

export function DialogFooter({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('flex shrink-0 items-center justify-end gap-2', className)} {...props} />;
}

export function DialogTitle({ className, ...props }: React.ComponentPropsWithRef<typeof DialogPrimitive.Title>) {
  return <DialogPrimitive.Title className={cn('text-sm font-semibold text-foreground', className)} {...props} />;
}

export function DialogDescription({
  className,
  ...props
}: React.ComponentPropsWithRef<typeof DialogPrimitive.Description>) {
  return (
    <DialogPrimitive.Description
      className={cn('text-xs leading-relaxed text-muted-foreground', className)}
      {...props}
    />
  );
}

export function DialogCloseButton({
  label = 'Close',
  className,
  disabled,
}: {
  label?: string;
  className?: string;
  disabled?: boolean;
}) {
  return (
    <DialogPrimitive.Close asChild>
      <Button size="icon-sm" variant="ghost" aria-label={label} className={className} disabled={disabled}>
        <X className="h-4 w-4" />
      </Button>
    </DialogPrimitive.Close>
  );
}
