import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import {
  columnFilteringFeature,
  columnSizingFeature,
  createColumnHelper,
  createFilteredRowModel,
  createSortedRowModel,
  filterFns,
  globalFilteringFeature,
  rowSortingFeature,
  sortFns,
  tableFeatures,
  useTable,
  type ColumnDef,
  type RowData,
} from '@tanstack/react-table';
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { Button } from './button';
import { Checkbox } from './checkbox';
import { EmptyState } from './empty-state';
import { LoadingState, Spinner } from './spinner';

export const dataTableFeatures = tableFeatures({
  columnFilteringFeature,
  columnSizingFeature,
  globalFilteringFeature,
  rowSortingFeature,
  filteredRowModel: createFilteredRowModel(),
  sortedRowModel: createSortedRowModel(),
  filterFns,
  sortFns,
});

export type DataTableFeatures = typeof dataTableFeatures;
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type DataTableColumnDef<TData extends RowData> = ColumnDef<DataTableFeatures, TData, any>;

export function createDataTableColumnHelper<TData extends RowData>() {
  return createColumnHelper<DataTableFeatures, TData>();
}

const EMPTY_DATA: never[] = [];

// One line of text. Taller rows are measured when they are drawn.
const ROW_HEIGHT = 29;
const HEADER_HEIGHT = 29;
/** How close to the last row the next page is asked for. */
const LOAD_AHEAD = 10;

export interface DataTableProps<TData extends RowData> {
  data: TData[];
  columns: ReadonlyArray<DataTableColumnDef<TData>>;
  globalFilter?: string;
  emptyMessage?: string;
  className?: string;
  /** By click, or by Enter when the row has the focus. */
  onRowClick?: (row: TData) => void;
  getRowClassName?: (row: TData) => string;
  /** Needed for selection, so that it stays on the same rows after sorting or loading more. */
  getRowId?: (row: TData) => string;
  selectedIds?: ReadonlySet<string>;
  /** Adds a column of checkboxes. "Select all" takes the rows that match the filter. */
  onSelectedIdsChange?: (ids: Set<string>) => void;
  /** With `onSortChange` the rows are drawn in the given order, and a click on a header only asks for another one. */
  sort?: { id: string; desc: boolean };
  onSortChange?: (sort: { id: string; desc: boolean }) => void;
  loading?: boolean;
  hasMore?: boolean;
  loadingMore?: boolean;
  onLoadMore?: () => void;
  /**
   * For long tables: draws only the rows on screen. The table then scrolls by itself, so it needs a
   * height from `className` or its parent, and each column takes its width from `size`.
   */
  virtual?: boolean;
}

export function DataTable<TData extends RowData>({
  data,
  columns,
  globalFilter,
  emptyMessage = 'No matching rows.',
  className,
  onRowClick,
  getRowClassName,
  getRowId,
  selectedIds,
  onSelectedIdsChange,
  sort,
  onSortChange,
  loading = false,
  hasMore = false,
  loadingMore = false,
  onLoadMore,
  virtual = false,
}: DataTableProps<TData>) {
  const stableData = useMemo(() => (data.length > 0 ? data : (EMPTY_DATA as TData[])), [data]);

  const sorting = useMemo(() => (sort ? [{ id: sort.id, desc: sort.desc }] : []), [sort?.id, sort?.desc]);
  const table = useTable({
    features: dataTableFeatures,
    data: stableData,
    columns,
    ...(getRowId && { getRowId }),
    state: {
      ...(globalFilter !== undefined && { globalFilter }),
      ...(onSortChange && { sorting }),
    },
    ...(onSortChange && {
      manualSorting: true,
      enableSortingRemoval: false,
      onSortingChange: (update) => {
        const [next] = typeof update === 'function' ? update(sorting) : update;
        if (next) onSortChange({ id: next.id, desc: next.desc });
      },
    }),
  });

  const rows = table.getRowModel().rows;
  const selectable = Boolean(onSelectedIdsChange);
  const focusable = Boolean(onRowClick) || selectable;
  const columnCount = Math.max(columns.length, 1) + (selectable ? 1 : 0);

  const scrollRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<HTMLTableSectionElement>(null);
  const [activeId, setActiveId] = useState<string>();
  const moveFocus = useRef(false);
  const activeIndex = useMemo(() => rows.findIndex((row) => row.id === activeId), [rows, activeId]);

  const virtualizer = useVirtualizer({
    count: rows.length,
    enabled: virtual,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index) => rows[index]?.id ?? index,
    overscan: 10,
    // The header is above the rows and stays on top while they scroll.
    scrollMargin: HEADER_HEIGHT,
    scrollPaddingStart: HEADER_HEIGHT,
    // The row with the focus stays drawn, or the focus would be lost when it scrolls away.
    rangeExtractor: (range) => {
      const indexes = defaultRangeExtractor(range);
      if (activeIndex < 0 || activeIndex >= range.count || indexes.includes(activeIndex)) return indexes;
      return [...indexes, activeIndex].sort((a, b) => a - b);
    },
  });
  const virtualItems = virtual ? virtualizer.getVirtualItems() : [];

  // Rows to draw, with the empty space before each one.
  let drawnTo = HEADER_HEIGHT;
  const drawn = virtual
    ? virtualItems.flatMap((item) => {
        const row = rows[item.index];
        const gap = item.start - drawnTo;
        drawnTo = item.end;
        return row ? [{ row, index: item.index, gap }] : [];
      })
    : rows.map((row, index) => ({ row, index, gap: 0 }));
  const gapAfter = virtual ? virtualizer.getTotalSize() + HEADER_HEIGHT - drawnTo : 0;

  useLayoutEffect(() => {
    if (!moveFocus.current || activeIndex < 0) return;
    moveFocus.current = false;
    bodyRef.current?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`)?.focus({ preventScroll: virtual });
  }, [activeIndex, virtual]);

  const lastDrawn = virtualizer.range?.endIndex ?? -1;
  const nearEnd = virtual && rows.length > 0 && lastDrawn >= rows.length - LOAD_AHEAD;
  // With a filter the end is always near, and this would load the whole table. The button is still there.
  const loadByScroll = nearEnd && hasMore && !loading && !loadingMore && !globalFilter;
  const requestedAt = useRef(-1);
  useEffect(() => {
    // Once for a given number of rows, so that a failed request is not repeated by itself.
    if (!loadByScroll || requestedAt.current === data.length) return;
    requestedAt.current = data.length;
    onLoadMore?.();
  }, [loadByScroll, data.length, onLoadMore]);

  const selectedCount = useMemo(
    () => (selectedIds?.size ? rows.reduce((count, row) => count + (selectedIds.has(row.id) ? 1 : 0), 0) : 0),
    [rows, selectedIds],
  );
  const toggleRow = (id: string) => {
    const next = new Set(selectedIds);
    if (!next.delete(id)) next.add(id);
    onSelectedIdsChange?.(next);
  };
  const toggleAll = () => {
    const next = new Set(selectedIds);
    const remove = selectedCount === rows.length;
    for (const row of rows) {
      if (remove) next.delete(row.id);
      else next.add(row.id);
    }
    onSelectedIdsChange?.(next);
  };

  const focusRow = (index: number) => {
    const target = Math.max(0, Math.min(rows.length - 1, index));
    if (target === activeIndex) return;
    moveFocus.current = true;
    if (virtual) virtualizer.scrollToIndex(target);
    setActiveId(rows[target]?.id);
  };

  const onRowKeyDown = (event: KeyboardEvent, index: number) => {
    // Not for keys pressed in a button or a field inside the row.
    if (event.target !== event.currentTarget || event.metaKey || event.ctrlKey || event.altKey) return;
    const row = rows[index];
    if (event.key === 'ArrowDown') focusRow(index + 1);
    else if (event.key === 'ArrowUp') focusRow(index - 1);
    else if (event.key === 'PageDown') focusRow(index + 10);
    else if (event.key === 'PageUp') focusRow(index - 10);
    else if (event.key === 'Home') focusRow(0);
    else if (event.key === 'End') focusRow(rows.length - 1);
    else if (event.key === ' ' && selectable) toggleRow(row.id);
    else if ((event.key === 'Enter' || event.key === ' ') && onRowClick) onRowClick(row.original);
    else return;
    event.preventDefault();
  };

  const headerGroups = table.getHeaderGroups();
  const leafHeaders = headerGroups[headerGroups.length - 1]?.headers ?? [];

  return (
    <div
      ref={scrollRef}
      aria-busy={loading || loadingMore || undefined}
      className={cn('w-full', virtual ? 'h-full overflow-auto' : 'overflow-x-auto', className)}
    >
      <table
        aria-rowcount={virtual ? (hasMore ? -1 : rows.length + 1) : undefined}
        className={cn('w-full border-collapse text-left text-xs', virtual && 'table-fixed')}
        style={
          virtual
            ? { minWidth: leafHeaders.reduce((sum, header) => sum + header.column.getSize(), selectable ? 36 : 0) }
            : undefined
        }
      >
        {virtual && (
          <colgroup>
            {selectable && <col style={{ width: 36 }} />}
            {leafHeaders.map((header) => (
              <col key={header.id} style={{ width: header.column.getSize() }} />
            ))}
          </colgroup>
        )}
        <thead className="sticky top-0 z-10 border-b border-border/80 bg-panel/95 backdrop-blur-xs text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
          {headerGroups.map((headerGroup, groupIndex) => (
            <tr key={headerGroup.id} aria-rowindex={virtual ? groupIndex + 1 : undefined}>
              {selectable && (
                <th className="w-9 py-2 pl-3">
                  <Checkbox
                    aria-label="Select all rows"
                    disabled={rows.length === 0}
                    checked={rows.length > 0 && selectedCount === rows.length ? true : selectedCount > 0 && 'indeterminate'}
                    onCheckedChange={toggleAll}
                  />
                </th>
              )}
              {headerGroup.headers.map((header) => {
                const canSort = header.column.getCanSort();
                const sorted = header.column.getIsSorted();
                return (
                  <th
                    key={header.id}
                    aria-sort={sorted === 'asc' ? 'ascending' : sorted === 'desc' ? 'descending' : undefined}
                    className={cn('px-3 py-2 font-semibold select-none has-data-[align=end]:text-right', virtual && 'truncate')}
                  >
                    {header.isPlaceholder ? null : canSort ? (
                      <button
                        type="button"
                        onClick={header.column.getToggleSortingHandler()}
                        className="inline-flex items-center gap-1 hover:text-foreground transition-colors cursor-pointer"
                      >
                        <table.FlexRender header={header} />
                        {sorted === 'asc' ? (
                          <ArrowUp className="h-3 w-3 text-violet-300" />
                        ) : sorted === 'desc' ? (
                          <ArrowDown className="h-3 w-3 text-violet-300" />
                        ) : (
                          <ArrowUpDown className="h-2.5 w-2.5 opacity-45" />
                        )}
                      </button>
                    ) : (
                      <table.FlexRender header={header} />
                    )}
                  </th>
                );
              })}
            </tr>
          ))}
        </thead>
        <tbody ref={bodyRef} className={cn('divide-y divide-border/50', loading && rows.length > 0 && 'opacity-60')}>
          {/* One flat list: in nested ones a row would be made again when its place changes, and lose the focus. */}
          {drawn.flatMap(({ row, index, gap }) => {
            const selected = selectedIds?.has(row.id) ?? false;
            return [
              gap > 0 && <Gap key={`gap-${row.id}`} height={gap} />,
              <tr
                key={row.id}
                ref={virtual ? virtualizer.measureElement : undefined}
                data-index={index}
                aria-rowindex={virtual ? index + 2 : undefined}
                tabIndex={focusable ? (index === Math.max(activeIndex, 0) ? 0 : -1) : undefined}
                onFocus={focusable ? () => setActiveId(row.id) : undefined}
                onKeyDown={focusable ? (event) => onRowKeyDown(event, index) : undefined}
                onClick={onRowClick ? () => onRowClick(row.original) : undefined}
                className={cn(
                  'transition-colors hover:bg-accent/45',
                  onRowClick && 'cursor-pointer',
                  focusable && 'focus-visible:bg-accent/60 focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-ring',
                  selected && 'bg-primary/10',
                  getRowClassName?.(row.original),
                )}
              >
                {selectable && (
                  <td className="w-9 py-2 pl-3 align-middle" onClick={(event) => event.stopPropagation()}>
                    <Checkbox
                      aria-label={`Select row ${index + 1}`}
                      tabIndex={-1}
                      checked={selected}
                      onCheckedChange={() => toggleRow(row.id)}
                    />
                  </td>
                )}
                {row.getAllCells().map((cell) => (
                  <td key={cell.id} className="px-3 py-2 align-middle">
                    {virtual ? (
                      <div className="truncate">
                        <table.FlexRender cell={cell} />
                      </div>
                    ) : (
                      <table.FlexRender cell={cell} />
                    )}
                  </td>
                ))}
              </tr>,
            ];
          })}
          {gapAfter > 0 && <Gap height={gapAfter} />}
          {rows.length === 0 && (
            <tr>
              <td colSpan={columnCount}>
                {loading ? (
                  <LoadingState>Loading…</LoadingState>
                ) : (
                  <EmptyState className="px-4 py-10 text-xs">{emptyMessage}</EmptyState>
                )}
              </td>
            </tr>
          )}
          {hasMore && onLoadMore && !(loading && rows.length === 0) && (
            <tr>
              <td colSpan={columnCount} className="px-3 py-1.5 text-center">
                <Button size="sm" variant="ghost" disabled={loadingMore} onClick={onLoadMore}>
                  {loadingMore && <Spinner size="sm" />}
                  {loadingMore ? 'Loading more…' : 'Load more'}
                </Button>
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

/** Stands for the rows that are not drawn. */
function Gap({ height }: { height: number }) {
  return <tr aria-hidden style={{ height }} />;
}
