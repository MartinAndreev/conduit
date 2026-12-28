import { useId, useMemo, useState, type KeyboardEvent } from 'react';
import { Check, ChevronDown, Search } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { useFieldControl } from './field-context';
import { Popover, PopoverContent, PopoverTrigger } from './popover';

export interface SearchableOption {
  value: string;
  label: string;
  sublabel?: string;
}

export interface SearchableSelectProps {
  value: string;
  onValueChange: (value: string) => void;
  options: SearchableOption[];
  placeholder?: string;
  searchPlaceholder?: string;
  emptyLabel?: string;
  countNoun?: string;
  ariaLabel?: string;
  disabled?: boolean;
  className?: string;
  triggerClassName?: string;
  searchableThreshold?: number;
}

export function SearchableSelect({
  value,
  onValueChange,
  options,
  placeholder = 'Select...',
  searchPlaceholder = 'Search models...',
  emptyLabel = 'No matching models',
  countNoun = 'models',
  ariaLabel,
  disabled = false,
  className,
  triggerClassName,
  searchableThreshold = 6,
}: SearchableSelectProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const listId = useId();
  const fieldControl = useFieldControl({});
  const optionId = (index: number) => `${listId}-${index}`;

  const selectedOption = useMemo(
    () => options.find((opt) => opt.value === value) ?? null,
    [options, value],
  );

  const showSearch = options.length > searchableThreshold;

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter(
      (opt) =>
        opt.label.toLowerCase().includes(q) ||
        opt.value.toLowerCase().includes(q) ||
        (opt.sublabel ?? '').toLowerCase().includes(q),
    );
  }, [options, query]);

  const highlighted = Math.min(activeIndex, Math.max(0, filtered.length - 1));

  const changeOpen = (next: boolean) => {
    setOpen(next);
    setQuery('');
    setActiveIndex(Math.max(0, options.findIndex((opt) => opt.value === value)));
  };

  const choose = (optValue: string) => {
    onValueChange(optValue);
    changeOpen(false);
  };

  const scrollToOption = (index: number) =>
    document.getElementById(optionId(index))?.scrollIntoView?.({ block: 'nearest' });

  // On the whole popover, so the arrows also work in short lists without a search box.
  const handleKeyDown = (event: KeyboardEvent) => {
    if (filtered.length === 0) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const delta = event.key === 'ArrowDown' ? 1 : -1;
      const next = (highlighted + delta + filtered.length) % filtered.length;
      setActiveIndex(next);
      scrollToOption(next);
    } else if (event.key === 'Enter') {
      event.preventDefault();
      choose(filtered[highlighted].value);
    }
  };

  const activeOption = filtered.length > 0 ? optionId(highlighted) : undefined;

  return (
    <div className={className}>
      <Popover open={open} onOpenChange={changeOpen}>
        <PopoverTrigger
          disabled={disabled}
          aria-label={ariaLabel}
          aria-haspopup="listbox"
          {...fieldControl}
          className={cn(
            'flex h-7 w-full items-center justify-between gap-2 rounded-md border border-input bg-background/90 px-2.5 text-xs text-foreground shadow-2xs transition-colors',
            'hover:border-border/90 hover:bg-accent/30',
            'focus:outline-none focus:ring-1 focus:ring-ring',
            'disabled:cursor-not-allowed disabled:opacity-45 cursor-pointer',
            triggerClassName,
          )}
        >
          <span className="truncate text-left font-mono text-[11px]">
            {selectedOption ? selectedOption.label : value || placeholder}
          </span>
          <ChevronDown
            className={cn(
              'h-3.5 w-3.5 shrink-0 text-muted-foreground opacity-80 transition-transform',
              open && 'rotate-180',
            )}
          />
        </PopoverTrigger>

        <PopoverContent
          align="end"
          sideOffset={4}
          aria-label={ariaLabel ?? 'Options'}
          aria-activedescendant={showSearch ? undefined : activeOption}
          onOpenAutoFocus={() => scrollToOption(highlighted)}
          onKeyDown={handleKeyDown}
          className="w-[var(--radix-popover-trigger-width)] min-w-[260px]"
        >
          {showSearch && (
            <div className="border-b border-border/80 p-1.5">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
                <input
                  value={query}
                  onChange={(e) => {
                    setQuery(e.target.value);
                    setActiveIndex(0);
                  }}
                  aria-label={searchPlaceholder}
                  aria-controls={listId}
                  aria-activedescendant={activeOption}
                  placeholder={searchPlaceholder}
                  className="h-6 w-full rounded bg-background/80 pl-7 pr-2 text-[11px] text-foreground placeholder:text-muted-foreground/70 focus:outline-none focus:ring-1 focus:ring-ring"
                />
              </div>
            </div>
          )}

          <div
            id={listId}
            role="listbox"
            aria-label={ariaLabel ? `${ariaLabel} options` : 'Options'}
            className="max-h-64 overflow-y-auto p-1"
          >
            {filtered.length === 0 ? (
              <div className="px-2.5 py-4 text-center text-[11px] text-muted-foreground">{emptyLabel}</div>
            ) : (
              filtered.map((opt, idx) => {
                const isSelected = opt.value === value;
                return (
                  <button
                    key={opt.value}
                    id={optionId(idx)}
                    type="button"
                    role="option"
                    tabIndex={-1}
                    aria-selected={isSelected}
                    onMouseMove={() => setActiveIndex(idx)}
                    onClick={() => choose(opt.value)}
                    className={cn(
                      'relative flex w-full cursor-pointer items-center justify-between gap-2 rounded-md py-1.5 pl-2.5 pr-7 text-left text-[11px] transition-colors',
                      idx === highlighted ? 'bg-accent text-accent-foreground' : 'text-foreground/90 hover:bg-accent/60',
                    )}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="truncate font-medium">{opt.label}</div>
                      {opt.sublabel && (
                        <div className="truncate font-mono text-[10px] text-muted-foreground">{opt.sublabel}</div>
                      )}
                    </div>
                    {isSelected && <Check className="absolute right-2 h-3.5 w-3.5 shrink-0 text-violet-400" />}
                  </button>
                );
              })
            )}
          </div>
          {showSearch && (
            <div className="flex justify-between border-t border-border/70 px-2.5 py-1 font-mono text-[10px] text-muted-foreground/80">
              <span>{filtered.length} {countNoun}</span>
              <span>↑↓ · enter</span>
            </div>
          )}
        </PopoverContent>
      </Popover>
    </div>
  );
}
