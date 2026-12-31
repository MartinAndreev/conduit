import { useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { Spinner } from './spinner';

export interface TreeItem {
  id: string;
  label: string;
  icon?: ReactNode;
  /** Instead of `icon` while the item is open. */
  openIcon?: ReactNode;
  /** At the end of the row, like a type or a count. */
  detail?: ReactNode;
  /** `undefined` means not loaded yet, `[]` means loaded and empty. */
  children?: TreeItem[];
  /** Can be opened. Needed only when `children` are not loaded yet. */
  expandable?: boolean;
  /** For an item that opens and can also be selected: then only the arrow opens it. */
  selectable?: boolean;
}

export interface TreeProps {
  items: TreeItem[];
  'aria-label': string;
  expandedIds: ReadonlySet<string>;
  onExpandedChange: (id: string, expanded: boolean) => void;
  selectedId?: string;
  onSelect?: (item: TreeItem) => void;
  /** Called when an item without `children` is opened. If it fails, opening the item again retries. */
  onLoadChildren?: (item: TreeItem) => Promise<unknown>;
  /** Items whose children are being loaded outside of `onLoadChildren`. */
  loadingIds?: ReadonlySet<string>;
  className?: string;
}

interface Row {
  item: TreeItem;
  level: number;
  position: number;
  siblings: number;
  parentId?: string;
  expandable: boolean;
  expanded: boolean;
}

function visibleRows(items: TreeItem[], expandedIds: ReadonlySet<string>, level = 1, parentId?: string): Row[] {
  return items.flatMap((item, index) => {
    const expandable = item.expandable ?? Boolean(item.children?.length);
    const expanded = expandable && expandedIds.has(item.id);
    const row = { item, level, position: index + 1, siblings: items.length, parentId, expandable, expanded };
    return expanded && item.children
      ? [row, ...visibleRows(item.children, expandedIds, level + 1, item.id)]
      : [row];
  });
}

export function Tree({
  items,
  expandedIds,
  onExpandedChange,
  selectedId,
  onSelect,
  onLoadChildren,
  loadingIds,
  className,
  'aria-label': ariaLabel,
}: TreeProps) {
  const rows = useMemo(() => visibleRows(items, expandedIds), [items, expandedIds]);
  const [focusedId, setFocusedId] = useState<string>();
  const [loads, setLoads] = useState<Record<string, 'loading' | 'failed' | undefined>>({});
  const elements = useRef(new Map<string, HTMLElement>());
  const typed = useRef({ text: '', at: 0 });

  const has = (id?: string) => id !== undefined && rows.some((row) => row.item.id === id);
  // Tab stops at one row only; the arrows move inside.
  const tabStop = has(focusedId) ? focusedId : has(selectedId) ? selectedId : rows[0]?.item.id;

  const setExpanded = (row: Row, expanded: boolean) => {
    const { id, children } = row.item;
    onExpandedChange(id, expanded);
    if (!expanded || children || !onLoadChildren || loads[id] === 'loading') return;
    setLoads((current) => ({ ...current, [id]: 'loading' }));
    onLoadChildren(row.item).then(
      () => setLoads((current) => ({ ...current, [id]: undefined })),
      () => setLoads((current) => ({ ...current, [id]: 'failed' })),
    );
  };

  const activate = (row: Row) => {
    if (row.item.selectable ?? !row.expandable) onSelect?.(row.item);
    else setExpanded(row, !row.expanded);
  };

  const focusRow = (row?: Row) => row && elements.current.get(row.item.id)?.focus();

  const findTyped = (key: string, from: number) => {
    const now = Date.now();
    const text = now - typed.current.at < 700 ? typed.current.text + key.toLowerCase() : key.toLowerCase();
    typed.current = { text, at: now };
    // A first letter looks at the next rows, more letters may stay on this one.
    const start = text.length === 1 ? from + 1 : from;
    return [...rows.slice(start), ...rows.slice(0, start)].find((row) =>
      row.item.label.toLowerCase().startsWith(text),
    );
  };

  const onKeyDown = (event: KeyboardEvent, row: Row, index: number) => {
    if (event.metaKey || event.ctrlKey || event.altKey) return;
    switch (event.key) {
      case 'ArrowDown':
        focusRow(rows[index + 1]);
        break;
      case 'ArrowUp':
        focusRow(rows[index - 1]);
        break;
      case 'Home':
        focusRow(rows[0]);
        break;
      case 'End':
        focusRow(rows[rows.length - 1]);
        break;
      case 'ArrowRight':
        if (row.expandable && !row.expanded) setExpanded(row, true);
        else if (row.expanded && rows[index + 1]?.parentId === row.item.id) focusRow(rows[index + 1]);
        break;
      case 'ArrowLeft':
        if (row.expanded) setExpanded(row, false);
        else focusRow(rows.find((candidate) => candidate.item.id === row.parentId));
        break;
      case 'Enter':
      case ' ':
        activate(row);
        break;
      default:
        if (event.key.length !== 1) return;
        focusRow(findTyped(event.key, index));
    }
    event.preventDefault();
    event.stopPropagation();
  };

  return (
    <div role="tree" aria-label={ariaLabel} className={className}>
      {rows.map((row, index) => {
        const { item, level, expandable, expanded } = row;
        const load = loadingIds?.has(item.id) ? 'loading' : loads[item.id];
        const selected = item.id === selectedId;
        const Arrow = expanded ? ChevronDown : ChevronRight;
        return (
          <div
            key={item.id}
            ref={(element) => {
              if (element) elements.current.set(item.id, element);
              else elements.current.delete(item.id);
            }}
            role="treeitem"
            aria-level={level}
            aria-posinset={row.position}
            aria-setsize={row.siblings}
            aria-expanded={expandable ? expanded : undefined}
            aria-selected={selected}
            aria-busy={load === 'loading' || undefined}
            tabIndex={item.id === tabStop ? 0 : -1}
            onFocus={() => setFocusedId(item.id)}
            onKeyDown={(event) => onKeyDown(event, row, index)}
            onClick={() => activate(row)}
            style={{ paddingLeft: `${(level - 1) * 12 + 6}px` }}
            className={cn(
              'group flex w-full cursor-pointer items-center gap-1.5 rounded py-1 pr-2 text-left text-[11px] outline-none transition-colors focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring',
              selected
                ? 'bg-accent font-medium text-foreground'
                : 'text-foreground/80 hover:bg-accent/50 hover:text-foreground',
            )}
          >
            {expandable ? (
              <span
                className="flex w-3 shrink-0 text-muted-foreground"
                onClick={(event) => {
                  event.stopPropagation();
                  setExpanded(row, !expanded);
                }}
              >
                {load === 'loading' ? <Spinner size="sm" /> : <Arrow aria-hidden className="h-3 w-3" />}
              </span>
            ) : (
              <span className="w-3 shrink-0" />
            )}
            {(expanded && item.openIcon) || item.icon}
            <span className="truncate">{item.label}</span>
            {(load === 'failed' || item.detail) && (
              <span className={cn('ml-auto shrink-0 pl-2 text-[10px]', load === 'failed' ? 'text-destructive' : 'text-muted-foreground')}>
                {load === 'failed' ? 'Could not load' : item.detail}
              </span>
            )}
          </div>
        );
      })}
    </div>
  );
}
