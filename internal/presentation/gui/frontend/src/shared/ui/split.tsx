import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react';
import { cn } from '@/shared/lib/utils';

const clamp = (value: number, min: number, max: number) => Math.round(Math.max(min, Math.min(max, value)));

export interface SplitHandleProps {
  /** How the two panes are placed: `row` side by side, `column` one above the other. */
  direction: 'row' | 'column';
  /** The pane whose size this is: `first` is before the handle, `second` after it. */
  pane: 'first' | 'second';
  size: number;
  min: number;
  max: number;
  onSizeChange: (size: number) => void;
  'aria-label': string;
  'aria-controls'?: string;
  /** A double click goes back to this size. */
  defaultSize?: number;
  className?: string;
  children?: ReactNode;
}

/** Only the border that is moved, by mouse or by arrows. `Split` also lays out the panes. */
export function SplitHandle({
  direction,
  pane,
  size,
  min,
  max,
  onSizeChange,
  defaultSize,
  className,
  children,
  ...aria
}: SplitHandleProps) {
  const drag = useRef<{ from: number; size: number } | null>(null);
  const isRow = direction === 'row';
  const sign = pane === 'first' ? 1 : -1;
  const resize = (next: number) => onSizeChange(clamp(next, min, max));
  const at = (event: PointerEvent) => (isRow ? event.clientX : event.clientY);

  const onKeyDown = (event: KeyboardEvent) => {
    const step = event.shiftKey ? 64 : 16;
    if (event.key === (isRow ? 'ArrowRight' : 'ArrowDown')) resize(size + sign * step);
    else if (event.key === (isRow ? 'ArrowLeft' : 'ArrowUp')) resize(size - sign * step);
    else if (event.key === 'Home') resize(min);
    else if (event.key === 'End') resize(max);
    else return;
    event.preventDefault();
  };

  return (
    <div
      role="separator"
      tabIndex={0}
      aria-orientation={isRow ? 'vertical' : 'horizontal'}
      aria-valuenow={Math.round(size)}
      aria-valuemin={min}
      aria-valuemax={max}
      {...aria}
      onKeyDown={onKeyDown}
      onPointerDown={(event) => {
        if (event.button !== 0) return;
        drag.current = { from: at(event), size };
        // The moves come here even over a terminal or a web page.
        event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerMove={(event) => {
        if (drag.current) resize(drag.current.size + sign * (at(event) - drag.current.from));
      }}
      onLostPointerCapture={() => {
        drag.current = null;
      }}
      onDoubleClick={() => defaultSize !== undefined && resize(defaultSize)}
      className={cn(
        'flex shrink-0 touch-none select-none items-center justify-center transition-colors hover:bg-primary/25 focus-visible:bg-primary/40 focus-visible:outline-none',
        isRow ? 'w-1.5 cursor-ew-resize' : 'h-1.5 cursor-ns-resize',
        className,
      )}
    >
      {children}
    </div>
  );
}

export interface SplitProps {
  'aria-label': string;
  children: [ReactNode, ReactNode];
  direction?: 'row' | 'column';
  /** The pane that keeps its size in pixels. The other one takes the rest. */
  pane?: 'first' | 'second';
  defaultSize: number;
  /** With `onSizeChange`, for a size that is kept outside. */
  size?: number;
  onSizeChange?: (size: number) => void;
  min?: number;
  max?: number;
  /** What always stays for the other pane. */
  minRest?: number;
  className?: string;
}

export function Split({
  children: [first, second],
  direction = 'row',
  pane = 'first',
  defaultSize,
  size: controlledSize,
  onSizeChange,
  min = 120,
  max = Infinity,
  minRest = 120,
  className,
  'aria-label': ariaLabel,
}: SplitProps) {
  const isRow = direction === 'row';
  const paneId = useId();
  const container = useRef<HTMLDivElement>(null);
  const [ownSize, setOwnSize] = useState(defaultSize);
  const [space, setSpace] = useState<number>();

  useEffect(() => {
    const element = container.current;
    if (!element) return;
    const measure = () => setSpace((isRow ? element.clientWidth : element.clientHeight) || undefined);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [isRow]);

  // In a small window the size is cut only on screen, so it comes back when there is space again.
  const limit = Math.max(min, Math.min(max, space === undefined ? Infinity : space - minRest));
  const size = clamp(controlledSize ?? ownSize, min, limit);

  const paneProps = (name: 'first' | 'second') =>
    name === pane
      ? { id: paneId, className: 'min-h-0 min-w-0 shrink-0 overflow-auto', style: { [isRow ? 'width' : 'height']: size } }
      : { className: 'min-h-0 min-w-0 flex-1 overflow-auto' };

  return (
    <div ref={container} className={cn('flex h-full min-h-0 w-full min-w-0', !isRow && 'flex-col', className)}>
      <div {...paneProps('first')}>{first}</div>
      <SplitHandle
        aria-label={ariaLabel}
        aria-controls={paneId}
        direction={direction}
        pane={pane}
        size={size}
        min={min}
        max={Number.isFinite(limit) ? limit : Math.max(size, min)}
        defaultSize={defaultSize}
        onSizeChange={(next) => {
          setOwnSize(next);
          onSizeChange?.(next);
        }}
      >
        <div className={cn('bg-border', isRow ? 'h-full w-px' : 'h-px w-full')} />
      </SplitHandle>
      <div {...paneProps('second')}>{second}</div>
    </div>
  );
}
