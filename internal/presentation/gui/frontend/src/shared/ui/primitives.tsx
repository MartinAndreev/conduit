import * as React from 'react';
import * as SeparatorPrimitive from '@radix-ui/react-separator';
import { cn } from '@/shared/lib/utils';

export const Separator = React.forwardRef<
  React.ComponentRef<typeof SeparatorPrimitive.Root>,
  React.ComponentPropsWithoutRef<typeof SeparatorPrimitive.Root>
>(({ className, orientation = 'horizontal', decorative = true, ...props }, ref) => (
  <SeparatorPrimitive.Root
    ref={ref}
    decorative={decorative}
    orientation={orientation}
    className={cn(
      'shrink-0 bg-border/80',
      orientation === 'horizontal' ? 'h-[1px] w-full' : 'h-full w-[1px]',
      className,
    )}
    {...props}
  />
));
Separator.displayName = SeparatorPrimitive.Root.displayName;

const progressTone = {
  default: 'bg-primary',
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-destructive',
};

export interface ProgressProps extends React.HTMLAttributes<HTMLDivElement> {
  value: number;
  tone?: keyof typeof progressTone;
  size?: 'sm' | 'md';
  indicatorClassName?: string;
}

export function Progress({
  value,
  tone = 'default',
  size = 'sm',
  className,
  indicatorClassName,
  ...props
}: ProgressProps) {
  const clamped = Math.max(0, Math.min(100, value));
  return (
    <div
      role="progressbar"
      aria-valuenow={clamped}
      aria-valuemin={0}
      aria-valuemax={100}
      className={cn(
        'relative w-full overflow-hidden rounded-full bg-secondary',
        size === 'md' ? 'h-2.5' : 'h-1.5',
        className,
      )}
      {...props}
    >
      <div
        className={cn('h-full rounded-full transition-all duration-200', progressTone[tone], indicatorClassName)}
        style={{ width: `${clamped}%` }}
      />
    </div>
  );
}

export interface AvatarProps extends React.HTMLAttributes<HTMLDivElement> {
  label: string;
  src?: string;
  accent?: string;
  size?: 'xs' | 'sm' | 'md' | 'lg';
  status?: 'online' | 'busy' | 'idle';
}

export function Avatar({ label, src, accent, size = 'sm', status, className, ...props }: AvatarProps) {
  const dims =
    size === 'xs'
      ? 'h-5 w-5 text-[10px]'
      : size === 'lg'
        ? 'h-10 w-10 text-sm rounded-lg'
        : size === 'md'
          ? 'h-7 w-7 text-xs'
          : 'h-6 w-6 text-[11px]';
  const initials = label.slice(0, 2).toUpperCase();
  return (
    <div className={cn('relative inline-flex shrink-0 items-center justify-center', className)} {...props}>
      {src ? (
        <img
          src={src}
          alt={label}
          className={cn('rounded-md object-cover border border-white/15 bg-secondary', dims)}
        />
      ) : (
        <div
          className={cn(
            'flex items-center justify-center rounded-md font-semibold tracking-tight border border-white/10',
            dims,
            accent ?? 'bg-primary/20 text-violet-200',
          )}
        >
          {initials}
        </div>
      )}
      {status && (
        <span
          className={cn(
            'absolute -bottom-0.5 -right-0.5 h-2 w-2 rounded-full border border-sidebar',
            status === 'online' ? 'bg-emerald-400' : status === 'busy' ? 'bg-amber-400' : 'bg-slate-500',
          )}
        />
      )}
    </div>
  );
}
