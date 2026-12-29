import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { createDataTableColumnHelper, DataTable, type DataTableProps } from './data-table';

interface Item {
  id: string;
  name: string;
}

const helper = createDataTableColumnHelper<Item>();
const columns = helper.columns([
  helper.accessor('id', { header: 'Id', size: 80 }),
  helper.accessor('name', { header: 'Name', cell: (info) => <button type="button">{info.getValue()}</button> }),
]);
const makeItems = (count: number): Item[] =>
  Array.from({ length: count }, (_, i) => ({ id: `r${i + 1}`, name: `Item ${i + 1}` }));

function Example(props: Partial<DataTableProps<Item>>) {
  return <DataTable data={makeItems(3)} columns={columns} getRowId={(item) => item.id} {...props} />;
}

const rowOf = (id: string) => screen.getByRole('cell', { name: id }).closest('tr')!;
const press = (key: string) => fireEvent.keyDown(document.activeElement!, { key });

describe('DataTable', () => {
  it('keeps the given order and only asks for another one when its owner sorts', () => {
    const onSortChange = vi.fn();
    render(<Example data={makeItems(3).reverse()} sort={{ id: 'id', desc: true }} onSortChange={onSortChange} />);
    expect(screen.getAllByRole('row')[1]).toBe(rowOf('r3'));
    expect(screen.getByRole('columnheader', { name: 'Id' })).toHaveAttribute('aria-sort', 'descending');
    fireEvent.click(screen.getByRole('button', { name: 'Id' }));
    expect(onSortChange).toHaveBeenCalledWith({ id: 'id', desc: false });
    expect(screen.getAllByRole('row')[1]).toBe(rowOf('r3'));
  });

  it('opens a row by click and by keyboard, but not from a button inside it', () => {
    const onRowClick = vi.fn();
    render(<Example onRowClick={onRowClick} />);
    fireEvent.click(rowOf('r1'));
    expect(onRowClick).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'r1' }));

    act(() => rowOf('r1').focus());
    press('ArrowDown');
    expect(rowOf('r2')).toHaveFocus();
    press('Enter');
    expect(onRowClick).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'r2' }));
    press('End');
    expect(rowOf('r3')).toHaveFocus();

    onRowClick.mockClear();
    fireEvent.keyDown(screen.getByRole('button', { name: 'Item 1' }), { key: 'Enter' });
    expect(onRowClick).not.toHaveBeenCalled();
  });

  it('has no tab stops when its rows do nothing', () => {
    render(<Example />);
    expect(rowOf('r1')).not.toHaveAttribute('tabindex');
  });

  it('selects rows, all of the filtered rows, and keeps the rest', () => {
    const onChange = vi.fn();
    function Selectable({ filter }: { filter?: string }) {
      const [ids, setIds] = useState<ReadonlySet<string>>(new Set());
      return (
        <Example
          globalFilter={filter}
          selectedIds={ids}
          onSelectedIdsChange={(next) => {
            setIds(next);
            onChange([...next]);
          }}
        />
      );
    }
    const { rerender } = render(<Selectable />);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select row 1' }));
    expect(onChange).toHaveBeenLastCalledWith(['r1']);
    expect(screen.getByRole('checkbox', { name: 'Select all rows' })).toBePartiallyChecked();

    rerender(<Selectable filter="Item 3" />);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select all rows' }));
    expect(onChange).toHaveBeenLastCalledWith(['r1', 'r3']);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select all rows' }));
    expect(onChange).toHaveBeenLastCalledWith(['r1']);
  });

  it('selects by Space without opening the row', () => {
    const onRowClick = vi.fn();
    const onSelectedIdsChange = vi.fn();
    render(<Example onRowClick={onRowClick} selectedIds={new Set()} onSelectedIdsChange={onSelectedIdsChange} />);
    act(() => rowOf('r1').focus());
    press(' ');
    expect(onSelectedIdsChange).toHaveBeenCalledWith(new Set(['r1']));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select row 2' }));
    expect(onRowClick).not.toHaveBeenCalled();
  });

  it('shows loading, empty and load more', () => {
    const onLoadMore = vi.fn();
    const { rerender } = render(<Example data={[]} loading />);
    expect(screen.getByRole('status')).toHaveTextContent('Loading');

    rerender(<Example data={[]} emptyMessage="Nothing here" />);
    expect(screen.getByText('Nothing here')).toBeInTheDocument();

    rerender(<Example hasMore onLoadMore={onLoadMore} />);
    fireEvent.click(screen.getByRole('button', { name: 'Load more' }));
    expect(onLoadMore).toHaveBeenCalledTimes(1);

    rerender(<Example hasMore loadingMore onLoadMore={onLoadMore} />);
    expect(screen.getByRole('button', { name: 'Loading more…' })).toBeDisabled();
  });
});

describe('DataTable with many rows', () => {
  // jsdom has no layout, so the scroller gets a size here.
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(29);
    vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(400);
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(600);
  });
  afterEach(() => vi.restoreAllMocks());

  it('draws only the rows on screen and still tells how many there are', () => {
    render(<Example virtual data={makeItems(10_000)} />);
    expect(screen.getByRole('table')).toHaveAttribute('aria-rowcount', '10001');
    expect(screen.getAllByRole('row').length).toBeLessThan(40);
    expect(rowOf('r1')).toHaveAttribute('aria-rowindex', '2');
  });

  it('keeps the row with the focus while the table scrolls away', () => {
    render(<Example virtual data={makeItems(10_000)} onRowClick={() => {}} />);
    act(() => rowOf('r2').focus());
    const scroller = screen.getByRole('table').parentElement!;
    act(() => {
      scroller.scrollTop = 100_000;
      fireEvent.scroll(scroller);
    });
    expect(screen.queryByRole('cell', { name: 'r1' })).not.toBeInTheDocument();
    expect(rowOf('r2')).toHaveFocus();
  });

  it('asks for the next page once near the end, and not while filtering', () => {
    const onLoadMore = vi.fn();
    const { rerender } = render(<Example virtual data={makeItems(12)} hasMore onLoadMore={onLoadMore} />);
    expect(onLoadMore).toHaveBeenCalledTimes(1);
    rerender(<Example virtual data={makeItems(12)} hasMore loadingMore onLoadMore={onLoadMore} />);
    rerender(<Example virtual data={makeItems(12)} hasMore onLoadMore={onLoadMore} />);
    expect(onLoadMore).toHaveBeenCalledTimes(1);
    rerender(<Example virtual data={makeItems(14)} hasMore globalFilter="Item 1" onLoadMore={onLoadMore} />);
    expect(onLoadMore).toHaveBeenCalledTimes(1);
    rerender(<Example virtual data={makeItems(14)} hasMore onLoadMore={onLoadMore} />);
    expect(onLoadMore).toHaveBeenCalledTimes(2);
    expect(within(screen.getByRole('table')).getByRole('button', { name: 'Load more' })).toBeInTheDocument();
  });
});
