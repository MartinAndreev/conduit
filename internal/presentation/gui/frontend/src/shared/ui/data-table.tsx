import {
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
} from 'react';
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
import type { Locale } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';
import { Button } from './button';
import { CellEditor, type CellMove } from './cell-editor';
import { Checkbox } from './checkbox';
import {
  cellEditingReducer,
  decideEdit,
  nextCell,
  type CellEditorSpec,
  type CellPosition,
  type CellValue,
} from './data-table-editing';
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

/** Lets cells be edited in place. It needs `getRowId`. */
export interface DataTableEditing<TData> {
  locale: Locale;
  /** Undefined for a column that can't be edited. */
  editor: (columnId: string) => (CellEditorSpec & { label: string }) | undefined;
  cell: (row: TData, columnId: string) => CellValue;
  /**
   * Only when the value really changed. The table keeps no draft: give it new data. `old` is the value that the user saw
   * when the edit began, and the row may be gone from the data by now.
   */
  onEdit?: (rowId: string, columnId: string, value: string | null, old: string | null) => void;
  onEditStart?: (rowId: string, columnId: string) => void;
  /** Instead of `onRowClick` for a cell that can be edited: a double click there must not open the row. */
  onEditableClick?: (row: TData) => void;
}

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
  editing?: DataTableEditing<TData>;
  getCellClassName?: (row: TData, columnId: string) => string | undefined;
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
  editing,
  getCellClassName,
}: DataTableProps<TData>) {
  const [{ open }, dispatch] = useReducer(cellEditingReducer, { sessions: 0 });
  // The row that is being edited stays, also when the next data does not have it: what was typed must not vanish.
  const editedRow = useRef<TData | undefined>(undefined);
  const stableData = useMemo(() => {
    if (open && getRowId) {
      const found = data.find((item) => getRowId(item) === open.row);
      if (found) editedRow.current = found;
      else if (editedRow.current) {
        return [...data.slice(0, open.index), editedRow.current, ...data.slice(open.index)];
      }
    }
    return data.length > 0 ? data : (EMPTY_DATA as TData[]);
  }, [data, open?.row, open?.session]);

  // New columns may come without editors while one is open. It stays with what was typed, and only can't save.
  const lastEditing = useRef(editing);
  if (editing) lastEditing.current = editing;
  const openEditing = editing ?? lastEditing.current;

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
  const columnIds = table.getAllLeafColumns().map((column) => column.id);
  const grid = Boolean(editing) && columnIds.some((id) => editing!.editor(id));
  const editingIndex = useMemo(() => (open ? rows.findIndex((row) => row.id === open.row) : -1), [rows, open?.row]);
  const selectable = Boolean(onSelectedIdsChange);
  const focusable = Boolean(onRowClick) || selectable;
  const columnCount = Math.max(columns.length, 1) + (selectable ? 1 : 0);

  const scrollRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<HTMLTableSectionElement>(null);
  const [activeId, setActiveId] = useState<string>();
  const [activeColumn, setActiveColumn] = useState<string>();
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
    // The rows with the focus and with the editor stay drawn, or they would be lost when they scroll away.
    rangeExtractor: (range) => {
      const indexes = defaultRangeExtractor(range);
      const kept = [activeIndex, editingIndex].filter((i) => i >= 0 && i < range.count && !indexes.includes(i));
      if (kept.length === 0) return indexes;
      return [...new Set([...indexes, ...kept])].sort((a, b) => a - b);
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
    const row = bodyRef.current?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`);
    const column = grid ? columnIds.indexOf(activeColumn ?? columnIds[0]) : -1;
    const target = column < 0 ? row : row?.querySelector<HTMLElement>(`[data-column="${column}"]`);
    target?.focus({ preventScroll: virtual });
  });

  // Moving a row, after sorting or new data, takes the focus away from the field in it.
  const editorFocus = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    const field = editorFocus.current;
    if (open && field?.isConnected && document.activeElement === document.body) field.focus({ preventScroll: true });
  }, [rows]);

  const owner = useId();
  const openRef = useRef(open);
  openRef.current = open;

  const cellAt = (row: number, column: number) => {
    const spec = editing?.editor(columnIds[column]);
    const value = spec && editing!.cell(rows[row].original, columnIds[column]);
    return value && !value.locked ? spec : undefined;
  };

  const startEditing = (row: number, column: number) => {
    const spec = cellAt(row, column);
    // One editor at a time: one that could not save stays.
    if (!spec || (openRef.current && !save('stay'))) return false;
    const position: CellPosition = { row: rows[row].id, column: columnIds[column] };
    moveFocus.current = false;
    editedRow.current = rows[row].original;
    if (virtual) virtualizer.scrollToIndex(row);
    setActiveId(position.row);
    setActiveColumn(position.column);
    dispatch({ type: 'open', position, editor: spec, index: row });
    editing!.onEditStart?.(position.row, position.column);
    return true;
  };

  const closeEditor = () => {
    openRef.current = undefined;
    editorFocus.current = null;
    dispatch({ type: 'close' });
  };

  const focusCell = (row: string, column: string) => {
    moveFocus.current = true;
    setActiveId(row);
    setActiveColumn(column);
  };

  /** False when the value was refused and the editor stays. */
  const save = (move: CellMove | 'away', given?: string | null): boolean => {
    const current = openRef.current;
    if (!current || !openEditing) return true;
    const row = rows.findIndex((item) => item.id === current.row);
    if (row >= 0) {
      const { value } = openEditing.cell(rows[row].original, current.column);
      const old = current.draft === undefined ? value : (current.base ?? null);
      const draft = given !== undefined ? given : current.draft;
      const decision = draft === value ? ({ kind: 'unchanged' } as const) : decideEdit(current.editor, draft, old);
      const problem =
        decision.kind === 'invalid'
          ? decision.problem
          : decision.kind === 'changed' && !cellAt(row, columnIds.indexOf(current.column))
            ? 'locked'
            : undefined;
      if (problem) {
        dispatch({ type: 'refuse', problem });
        return false;
      }
      closeEditor();
      if (decision.kind === 'changed') editing!.onEdit?.(current.row, current.column, decision.value, old);
    } else closeEditor();
    if (move === 'away') return true;
    const column = columnIds.indexOf(current.column);
    const next =
      move !== 'stay' && row >= 0
        ? nextCell({ row, column }, move === 'next' ? 1 : -1, { rows: rows.length, columns: columnIds.length }, (r, c) =>
            Boolean(cellAt(r, c)),
          )
        : undefined;
    if (next) startEditing(next.row, next.column);
    else focusCell(current.row, current.column);
    return true;
  };

  const cancel = () => {
    const current = openRef.current;
    if (!current) return;
    closeEditor();
    focusCell(current.row, current.column);
  };

  // A click elsewhere saves. Not blur: the field also loses the focus when its row moves.
  const saveRef = useRef(save);
  saveRef.current = save;
  const isOpen = open !== undefined;
  useEffect(() => {
    if (!isOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Element;
      if (target.closest(`[data-cell-editor="${CSS.escape(owner)}"]`) || isOnScrollbar(event)) return;
      saveRef.current('away');
    };
    document.addEventListener('pointerdown', onPointerDown, true);
    return () => document.removeEventListener('pointerdown', onPointerDown, true);
  }, [isOpen, owner]);

  // The new data may no longer have the column.
  const gone = isOpen && !columnIds.includes(open.column);
  useEffect(() => {
    if (gone) closeEditor();
  }, [gone]);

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

  const onCellKeyDown = (event: KeyboardEvent, index: number, column: number) => {
    if (event.target !== event.currentTarget || event.altKey) return;
    const row = rows[index];
    const move = (toRow: number, toColumn: number) => {
      const r = Math.max(0, Math.min(rows.length - 1, toRow));
      const c = Math.max(0, Math.min(columnIds.length - 1, toColumn));
      if (virtual && r !== index) virtualizer.scrollToIndex(r);
      focusCell(rows[r].id, columnIds[c]);
    };
    const whole = event.metaKey || event.ctrlKey;
    if (event.key === 'Home') move(whole ? 0 : index, 0);
    else if (event.key === 'End') move(whole ? rows.length - 1 : index, columnIds.length - 1);
    else if (whole) return;
    else if (event.key === 'ArrowDown') move(index + 1, column);
    else if (event.key === 'ArrowUp') move(index - 1, column);
    else if (event.key === 'ArrowLeft') move(index, column - 1);
    else if (event.key === 'ArrowRight') move(index, column + 1);
    else if (event.key === 'PageDown') move(index + 10, column);
    else if (event.key === 'PageUp') move(index - 10, column);
    else if (event.key === ' ' && selectable) toggleRow(row.id);
    else if ((event.key === 'Enter' || event.key === 'F2') && cellAt(index, column)) startEditing(index, column);
    else if (event.key === ' ' && cellAt(index, column)) editing?.onEditableClick?.(row.original);
    else if ((event.key === 'Enter' || event.key === ' ') && onRowClick) onRowClick(row.original);
    else return;
    event.preventDefault();
  };

  // The cell that Tab comes to.
  const tabRow = Math.max(activeIndex, 0);
  const tabColumn = Math.max(columnIds.indexOf(activeColumn ?? ''), 0);

  const headerGroups = table.getHeaderGroups();
  const leafHeaders = headerGroups[headerGroups.length - 1]?.headers ?? [];

  return (
    <div
      ref={scrollRef}
      aria-busy={loading || loadingMore || undefined}
      className={cn('w-full', virtual ? 'h-full overflow-auto' : 'overflow-x-auto', className)}
    >
      <table
        role={grid ? 'grid' : undefined}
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
            {/* The last column has what is left, or a wide panel would stretch the checkboxes too. */}
            {leafHeaders.map((header, index) => (
              <col key={header.id} style={index < leafHeaders.length - 1 ? { width: header.column.getSize() } : undefined} />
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
                tabIndex={focusable && !grid ? (index === tabRow ? 0 : -1) : undefined}
                onFocus={focusable && !grid ? () => setActiveId(row.id) : undefined}
                onKeyDown={focusable && !grid ? (event) => onRowKeyDown(event, index) : undefined}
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
                {row.getAllCells().map((cell, column) => {
                  const columnId = cell.column.id;
                  const editable = grid && Boolean(cellAt(index, column));
                  const edited = open?.row === row.id && open.column === columnId ? open : undefined;
                  const content = <table.FlexRender cell={cell} />;
                  return (
                    <td
                      key={cell.id}
                      // jsdom and some readers don't take it from the grid around it.
                      role={grid ? 'gridcell' : undefined}
                      data-column={grid ? column : undefined}
                      tabIndex={grid ? (index === tabRow && column === tabColumn ? 0 : -1) : undefined}
                      aria-readonly={grid ? !editable : undefined}
                      onFocus={
                        grid
                          ? (event) => {
                              if (event.target !== event.currentTarget) return;
                              setActiveId(row.id);
                              setActiveColumn(columnId);
                            }
                          : undefined
                      }
                      onKeyDown={grid ? (event) => onCellKeyDown(event, index, column) : undefined}
                      // Otherwise the second click marks the word under the pointer.
                      onMouseDown={editable ? (event: MouseEvent) => event.detail > 1 && event.preventDefault() : undefined}
                      onClick={
                        editable
                          ? (event) => {
                              event.stopPropagation();
                              editing!.onEditableClick?.(row.original);
                            }
                          : undefined
                      }
                      onDoubleClick={editable ? () => startEditing(index, column) : undefined}
                      className={cn(
                        'px-3 py-2 align-middle',
                        grid && 'relative focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-ring',
                        editable && 'cursor-text',
                        getCellClassName?.(row.original, columnId),
                      )}
                    >
                      {/* Always there, so that a table that becomes long does not make the editor anew. */}
                      <div className={cn(virtual && 'truncate')}>{content}</div>
                      {edited && openEditing && (
                        <CellEditor
                          key={edited.session}
                          open={edited}
                          cell={openEditing.cell(row.original, columnId)}
                          locale={openEditing.locale}
                          label={openEditing.editor(columnId)?.label ?? columnId}
                          alignEnd={column > 0 && column === columnIds.length - 1}
                          owner={owner}
                          onDraft={(value) =>
                            dispatch({ type: 'draft', value, from: openEditing.cell(row.original, columnId).value })
                          }
                          onSave={save}
                          onCancel={cancel}
                          focusRef={editorFocus}
                        />
                      )}
                    </td>
                  );
                })}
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

/** A press on a scrollbar only scrolls, so it is not "elsewhere". */
function isOnScrollbar(event: PointerEvent): boolean {
  const target = event.target as HTMLElement;
  if (!target.clientWidth || (target.scrollHeight <= target.clientHeight && target.scrollWidth <= target.clientWidth)) return false;
  return event.offsetX > target.clientWidth || event.offsetY > target.clientHeight;
}

/** Stands for the rows that are not drawn. */
function Gap({ height }: { height: number }) {
  return <tr aria-hidden style={{ height }} />;
}
