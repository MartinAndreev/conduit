import { useMemo } from 'react';
import {
  columnFilteringFeature,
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
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

export const dataTableFeatures = tableFeatures({
  columnFilteringFeature,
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

export interface DataTableProps<TData extends RowData> {
  data: TData[];
  columns: ReadonlyArray<DataTableColumnDef<TData>>;
  globalFilter?: string;
  emptyMessage?: string;
  className?: string;
  onRowClick?: (row: TData) => void;
  getRowClassName?: (row: TData) => string;
}

export function DataTable<TData extends RowData>({
  data,
  columns,
  globalFilter,
  emptyMessage = 'No matching rows.',
  className,
  onRowClick,
  getRowClassName,
}: DataTableProps<TData>) {
  const stableData = useMemo(() => (data.length > 0 ? data : (EMPTY_DATA as TData[])), [data]);

  const table = useTable({
    features: dataTableFeatures,
    data: stableData,
    columns,
    state: globalFilter !== undefined ? { globalFilter } : undefined,
  });

  const rows = table.getRowModel().rows;

  return (
    <div className={cn('w-full overflow-x-auto', className)}>
      <table className="w-full border-collapse text-left text-xs">
        <thead className="sticky top-0 z-10 border-b border-border/80 bg-panel/95 backdrop-blur-xs text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
          {table.getHeaderGroups().map((headerGroup) => (
            <tr key={headerGroup.id}>
              {headerGroup.headers.map((header) => {
                const canSort = header.column.getCanSort();
                const sorted = header.column.getIsSorted();
                return (
                  <th key={header.id} className="px-3 py-2 font-semibold select-none">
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
        <tbody className="divide-y divide-border/50">
          {rows.map((row) => (
            <tr
              key={row.id}
              onClick={onRowClick ? () => onRowClick(row.original) : undefined}
              className={cn(
                'transition-colors hover:bg-accent/45',
                onRowClick && 'cursor-pointer',
                getRowClassName?.(row.original),
              )}
            >
              {row.getAllCells().map((cell) => (
                <td key={cell.id} className="px-3 py-2 align-middle">
                  <table.FlexRender cell={cell} />
                </td>
              ))}
            </tr>
          ))}
          {rows.length === 0 && (
            <tr>
              <td
                colSpan={Math.max(columns.length, 1)}
                className="px-4 py-10 text-center text-xs text-muted-foreground"
              >
                {emptyMessage}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
