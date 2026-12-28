import { useRef } from 'react';
import { cn } from '@/shared/lib/utils';

export interface EffortOption {
  id: string;
  label: string;
}

export const DEFAULT_EFFORT_OPTIONS: EffortOption[] = [
  { id: 'low', label: 'Low' },
  { id: 'medium', label: 'Medium' },
  { id: 'high', label: 'High' },
  { id: 'xhigh', label: 'XHigh' },
];

export interface EffortSliderProps {
  value: string;
  onChange: (value: string) => void;
  levels?: string[];
  className?: string;
}

const LABELS: Record<string, string> = {
  none: 'Off',
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'XHigh',
  max: 'Max',
  ultra: 'Ultra',
  persistent: 'Persist',
};

export function EffortSlider({ value, onChange, levels, className }: EffortSliderProps) {
  const trackRef = useRef<HTMLDivElement>(null);
  const draggingRef = useRef(false);

  const options: EffortOption[] =
    levels && levels.length >= 2
      ? levels.map((id) => ({ id, label: LABELS[id] ?? id }))
      : DEFAULT_EFFORT_OPTIONS;

  const lastIdx = options.length - 1;
  const activeIndex = Math.max(
    0,
    options.findIndex((o) => o.id === value),
  );
  const current = options[activeIndex] ?? options[0];
  const ratio = lastIdx > 0 ? activeIndex / lastIdx : 0;

  const pickFromClientX = (clientX: number) => {
    const el = trackRef.current;
    if (!el || lastIdx <= 0) return;
    const rect = el.getBoundingClientRect();
    // Usable center-to-center travel spans from +10px (left thumb center) to width-10px (right thumb center).
    const inset = 10;
    const travel = Math.max(1, rect.width - inset * 2);
    const clamped = Math.min(1, Math.max(0, (clientX - rect.left - inset) / travel));
    const nextIdx = Math.round(clamped * lastIdx);
    const nextOption = options[nextIdx];
    if (nextOption && nextOption.id !== value) {
      onChange(nextOption.id);
    }
  };

  return (
    <div className={cn('flex items-center gap-3 select-none', className)}>
      <span className="w-14 text-right text-xs font-medium text-foreground/90 select-none">
        {current.label}
      </span>

      <div
        ref={trackRef}
        role="slider"
        tabIndex={0}
        aria-label="Reasoning effort"
        aria-valuemin={0}
        aria-valuemax={lastIdx}
        aria-valuenow={activeIndex}
        aria-valuetext={current.label}
        onPointerDown={(e) => {
          e.preventDefault();
          draggingRef.current = true;
          e.currentTarget.setPointerCapture(e.pointerId);
          pickFromClientX(e.clientX);
        }}
        onPointerMove={(e) => {
          if (!draggingRef.current) return;
          e.preventDefault();
          pickFromClientX(e.clientX);
        }}
        onPointerUp={(e) => {
          if (!draggingRef.current) return;
          draggingRef.current = false;
          if (e.currentTarget.hasPointerCapture(e.pointerId)) {
            e.currentTarget.releasePointerCapture(e.pointerId);
          }
        }}
        onPointerCancel={() => {
          draggingRef.current = false;
        }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight' || e.key === 'ArrowUp') {
            e.preventDefault();
            onChange(options[Math.min(lastIdx, activeIndex + 1)].id);
          } else if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') {
            e.preventDefault();
            onChange(options[Math.max(0, activeIndex - 1)].id);
          }
        }}
        className="relative h-5 w-44 rounded-full bg-secondary/90 border border-border/80 touch-none cursor-grab active:cursor-grabbing focus:outline-none focus-visible:ring-1 focus-visible:ring-ring"
      >
        {/* Clipped inner pill track + active gradient ending cleanly at the thumb center */}
        <div className="pointer-events-none absolute inset-0 overflow-hidden rounded-full">
          <div
            className="absolute left-0 top-0 bottom-0 bg-gradient-to-r from-violet-600 to-sky-500 transition-[width] duration-100"
            style={{ width: `calc(10px + (100% - 20px) * ${ratio})` }}
          />
        </div>

        {/* Stepped stop dots aligned to the exact same center formula as the thumb */}
        {options.map((opt, idx) => {
          if (idx === activeIndex) return null;
          const stopRatio = lastIdx > 0 ? idx / lastIdx : 0;
          const isFilled = idx < activeIndex;
          return (
            <span
              key={opt.id}
              style={{ left: `calc(10px + (100% - 20px) * ${stopRatio})` }}
              className={cn(
                'pointer-events-none absolute top-1/2 h-1.5 w-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full transition-colors',
                isFilled ? 'bg-white/75' : 'bg-muted-foreground/55',
              )}
            />
          );
        })}

        {/* Draggable thumb aligned precisely inside the pill track */}
        <span
          style={{ left: `calc(10px + (100% - 20px) * ${ratio})` }}
          className="pointer-events-none absolute top-1/2 h-[22px] w-[22px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-white shadow-md ring-2 ring-background/40 transition-[left] duration-100"
        />
      </div>
    </div>
  );
}
