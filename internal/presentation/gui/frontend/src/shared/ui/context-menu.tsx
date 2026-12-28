import * as React from 'react';
import * as ContextMenuPrimitive from '@radix-ui/react-context-menu';
import { Check } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { menuContentClass, menuItemVariants, menuLabelClass, menuSeparatorClass, menuShortcutClass } from './menu-styles';

export const ContextMenu = ContextMenuPrimitive.Root;
export const ContextMenuTrigger = ContextMenuPrimitive.Trigger;
export const ContextMenuGroup = ContextMenuPrimitive.Group;
export const ContextMenuRadioGroup = ContextMenuPrimitive.RadioGroup;

export function ContextMenuContent({
  className,
  collisionPadding = 8,
  ...props
}: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.Content>) {
  return (
    <ContextMenuPrimitive.Portal>
      <ContextMenuPrimitive.Content
        collisionPadding={collisionPadding}
        className={cn(menuContentClass, 'max-h-[var(--radix-context-menu-content-available-height)]', className)}
        {...props}
      />
    </ContextMenuPrimitive.Portal>
  );
}

export function ContextMenuItem({
  className,
  destructive,
  ...props
}: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.Item> & { destructive?: boolean }) {
  return <ContextMenuPrimitive.Item className={cn(menuItemVariants({ destructive }), className)} {...props} />;
}

export function ContextMenuCheckboxItem({
  className,
  children,
  ...props
}: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.CheckboxItem>) {
  return (
    <ContextMenuPrimitive.CheckboxItem className={cn(menuItemVariants(), 'pr-7', className)} {...props}>
      {children}
      <ContextMenuPrimitive.ItemIndicator className="absolute right-2">
        <Check className="text-violet-400!" />
      </ContextMenuPrimitive.ItemIndicator>
    </ContextMenuPrimitive.CheckboxItem>
  );
}

export function ContextMenuRadioItem({
  className,
  children,
  ...props
}: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.RadioItem>) {
  return (
    <ContextMenuPrimitive.RadioItem className={cn(menuItemVariants(), 'pr-7', className)} {...props}>
      {children}
      <ContextMenuPrimitive.ItemIndicator className="absolute right-2">
        <Check className="text-violet-400!" />
      </ContextMenuPrimitive.ItemIndicator>
    </ContextMenuPrimitive.RadioItem>
  );
}

export function ContextMenuLabel({ className, ...props }: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.Label>) {
  return <ContextMenuPrimitive.Label className={cn(menuLabelClass, className)} {...props} />;
}

export function ContextMenuSeparator({
  className,
  ...props
}: React.ComponentPropsWithRef<typeof ContextMenuPrimitive.Separator>) {
  return <ContextMenuPrimitive.Separator className={cn(menuSeparatorClass, className)} {...props} />;
}

export function ContextMenuShortcut({ className, ...props }: React.HTMLAttributes<HTMLSpanElement>) {
  return <span className={cn(menuShortcutClass, className)} {...props} />;
}
