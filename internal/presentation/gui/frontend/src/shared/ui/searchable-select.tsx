import { useEffect, useMemo, useReducer, useRef } from 'react';
import { Check, ChevronDown, Search } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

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

interface State {
  open: boolean;
  query: string;
  activeIndex: number;
}

type Action =
  | { type: 'toggle' }
  | { type: 'close' }
  | { type: 'set_query'; query: string }
  | { type: 'move'; delta: number; count: number }
  | { type: 'set_index'; index: number };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case 'toggle':
      return state.open
        ? { open: false, query: '', activeIndex: 0 }
        : { open: true, query: '', activeIndex: 0 };
    case 'close':
      return { open: false, query: '', activeIndex: 0 };
    case 'set_query':
      return { ...state, query: action.query, activeIndex: 0 };
    case 'move':
      if (action.count <= 0) return state;
      return { ...state, activeIndex: (state.activeIndex + action.delta + action.count) % action.count };
    case 'set_index':
      return { ...state, activeIndex: action.index };
    default:
      return state;
  }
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
  const [state, dispatch] = useReducer(reducer, { open: false, query: '', activeIndex: 0 });
  const containerRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  const selectedOption = useMemo(
    () => options.find((opt) => opt.value === value) ?? null,
    [options, value],
  );

  const showSearch = options.length > searchableThreshold;

  const filtered = useMemo(() => {
    const q = state.query.trim().toLowerCase();
    if (!q) return options;
    return options.filter(
      (opt) =>
        opt.label.toLowerCase().includes(q) ||
        opt.value.toLowerCase().includes(q) ||
        (opt.sublabel ?? '').toLowerCase().includes(q),
    );
  }, [options, state.query]);

  useEffect(() => {
    if (!state.open) return;
    if (showSearch) {
      searchRef.current?.focus();
    }
    const handleOutside = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        dispatch({ type: 'close' });
      }
    };
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') dispatch({ type: 'close' });
    };
    document.addEventListener('mousedown', handleOutside);
    document.addEventListener('keydown', handleEsc);
    return () => {
      document.removeEventListener('mousedown', handleOutside);
      document.removeEventListener('keydown', handleEsc);
    };
  }, [state.open, showSearch]);

  const choose = (optValue: string) => {
    onValueChange(optValue);
    dispatch({ type: 'close' });
  };

  const clampedIdx = filtered.length > 0 ? Math.min(state.activeIndex, filtered.length - 1) : 0;

  return (
    <div ref={containerRef} className={cn('relative', className)}>
      <button
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={state.open}
        onClick={() => dispatch({ type: 'toggle' })}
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
            state.open && 'rotate-180',
          )}
        />
      </button>

      {state.open && (
        <div
          role="listbox"
          aria-label={ariaLabel ? `${ariaLabel} options` : 'Options'}
          className="absolute right-0 top-full z-50 mt-1 w-full min-w-[260px] overflow-hidden rounded-lg border border-border bg-popover text-popover-foreground shadow-xl"
        >
          {showSearch && (
            <div className="border-b border-border/80 p-1.5">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
                <input
                  ref={searchRef}
                  value={state.query}
                  onChange={(e) => dispatch({ type: 'set_query', query: e.target.value })}
                  onKeyDown={(e) => {
                    if (e.key === 'ArrowDown') {
                      e.preventDefault();
                      dispatch({ type: 'move', delta: 1, count: filtered.length });
                    } else if (e.key === 'ArrowUp') {
                      e.preventDefault();
                      dispatch({ type: 'move', delta: -1, count: filtered.length });
                    } else if (e.key === 'Enter' && filtered[clampedIdx]) {
                      e.preventDefault();
                      choose(filtered[clampedIdx].value);
                    }
                  }}
                  placeholder={searchPlaceholder}
                  className="h-6 w-full rounded bg-background/80 pl-7 pr-2 text-[11px] text-foreground placeholder:text-muted-foreground/70 focus:outline-none focus:ring-1 focus:ring-ring"
                />
              </div>
            </div>
          )}

          <div className="max-h-64 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <div className="px-2.5 py-4 text-center text-[11px] text-muted-foreground">{emptyLabel}</div>
            ) : (
              filtered.map((opt, idx) => {
                const isSelected = opt.value === value;
                const isHighlighted = idx === clampedIdx;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    role="option"
                    aria-selected={isSelected}
                    onMouseEnter={() => dispatch({ type: 'set_index', index: idx })}
                    onClick={() => choose(opt.value)}
                    className={cn(
                      'relative flex w-full cursor-pointer items-center justify-between gap-2 rounded-md py-1.5 pl-2.5 pr-7 text-left text-[11px] transition-colors',
                      isHighlighted ? 'bg-accent text-accent-foreground' : 'text-foreground/90 hover:bg-accent/60',
                    )}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="truncate font-medium">{opt.label}</div>
                      {opt.sublabel && (
                        <div className="truncate font-mono text-[10px] text-muted-foreground">
                          {opt.sublabel}
                        </div>
                      )}
                    </div>
                    {isSelected && (
                      <Check className="absolute right-2 h-3.5 w-3.5 shrink-0 text-violet-400" />
                    )}
                  </button>
                );
              })
            )}
          </div>
          {showSearch && (
            <div className="border-t border-border/70 px-2.5 py-1 text-[10px] font-mono text-muted-foreground/80 flex justify-between">
              <span>{filtered.length} {countNoun}</span>
              <span>↑↓ · enter</span>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
