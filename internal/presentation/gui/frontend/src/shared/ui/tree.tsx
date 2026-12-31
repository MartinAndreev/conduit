import { Fragment, useEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { NameField } from './name-field';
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

/** A row with an empty field for the name of something new. */
export interface TreeDraft {
  /** The open item that gets it, or the top of the tree. */
  parentId?: string;
  label: string;
  icon?: ReactNode;
  /** Gives back the new id, or nothing when it was not created, and then the field stays open. */
  onCreate: (name: string) => Promise<string | undefined>;
  onClose: () => void;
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
  /**
   * Lets F2 rename a row in place. Gives back the new id, or nothing when the item was not renamed, and then
   * the field stays open.
   */
  onRename?: (item: TreeItem, name: string) => Promise<string | undefined>;
  /** The item that has a field in place of its label. */
  renamingId?: string;
  onRenamingChange?: (id: string | undefined) => void;
  draft?: TreeDraft;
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

const indent = (level: number) => ({ paddingLeft: `${(level - 1) * 12 + 6}px` });

export function Tree({
  items,
  expandedIds,
  onExpandedChange,
  selectedId,
  onSelect,
  onLoadChildren,
  loadingIds,
  onRename,
  renamingId,
  onRenamingChange,
  draft,
  className,
  'aria-label': ariaLabel,
}: TreeProps) {
  const rows = useMemo(() => visibleRows(items, expandedIds), [items, expandedIds]);
  const [focusedId, setFocusedId] = useState<string>();
  const [loads, setLoads] = useState<Record<string, 'loading' | 'failed' | undefined>>({});
  const elements = useRef(new Map<string, HTMLElement>());
  const typed = useRef({ text: '', at: 0 });
  // The row that gets the focus after a name was given. A new one can come later.
  const returnTo = useRef<string | undefined>(undefined);

  useEffect(() => {
    if (renamingId !== undefined || draft || returnTo.current === undefined) return;
    elements.current.get(returnTo.current)?.focus();
  }, [rows, renamingId, draft]);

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
      case 'F2':
        if (!onRename) return;
        onRenamingChange?.(row.item.id);
        break;
      default:
        if (event.key.length !== 1) return;
        focusRow(findTyped(event.key, index));
    }
    event.preventDefault();
    event.stopPropagation();
  };

  const draftRow = (level: number) =>
    draft && (
      <div role="none" style={indent(level)} className="flex w-full items-center gap-1.5 py-1 pr-2 text-[11px]">
        <span className="w-3 shrink-0" />
        {draft.icon}
        <NameField
          name=""
          label={draft.label}
          onSubmit={async (name) => {
            const id = await draft.onCreate(name);
            returnTo.current = id;
            return id !== undefined;
          }}
          onClose={(byKey) => {
            if (byKey) returnTo.current ??= draft.parentId ?? tabStop;
            draft.onClose();
          }}
        />
      </div>
    );

  return (
    <div role="tree" aria-label={ariaLabel} className={className}>
      {draft && draft.parentId === undefined && draftRow(1)}
      {rows.map((row, index) => {
        const { item, level, expandable, expanded } = row;
        const load = loadingIds?.has(item.id) ? 'loading' : loads[item.id];
        const selected = item.id === selectedId;
        const renaming = Boolean(onRename) && item.id === renamingId;
        const Arrow = expanded ? ChevronDown : ChevronRight;
        return (
          <Fragment key={item.id}>
            <div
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
              onFocus={() => {
                returnTo.current = undefined;
                setFocusedId(item.id);
              }}
              onKeyDown={(event) => onKeyDown(event, row, index)}
              onClick={() => activate(row)}
              style={indent(level)}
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
              {renaming ? (
                <NameField
                  name={item.label}
                  label={`New name of ${item.label}`}
                  keepExtension={!expandable}
                  onSubmit={async (name) => {
                    const id = await onRename?.(item, name);
                    returnTo.current = id;
                    return id !== undefined;
                  }}
                  onClose={(byKey) => {
                    if (byKey) returnTo.current ??= item.id;
                    onRenamingChange?.(undefined);
                  }}
                />
              ) : (
                <span className="truncate">{item.label}</span>
              )}
              {!renaming && (load === 'failed' || item.detail) && (
                <span className={cn('ml-auto shrink-0 pl-2 text-[10px]', load === 'failed' ? 'text-destructive' : 'text-muted-foreground')}>
                  {load === 'failed' ? 'Could not load' : item.detail}
                </span>
              )}
            </div>
            {draft?.parentId === item.id && draftRow(level + 1)}
          </Fragment>
        );
      })}
    </div>
  );
}
