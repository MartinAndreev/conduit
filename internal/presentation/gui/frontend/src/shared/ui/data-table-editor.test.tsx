import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { createDataTableColumnHelper, DataTable, type DataTableEditing, type DataTableProps } from './data-table';
import type { CellEditorSpec } from './data-table-editing';

interface Item {
  id: string;
  name: string | null;
  count: string;
  locked?: string[];
  loading?: string[];
}

const helper = createDataTableColumnHelper<Item>();
const columns = helper.columns([
  helper.accessor('id', { header: 'Id', size: 80 }),
  helper.accessor('name', { header: 'Name' }),
  helper.accessor('count', { header: 'Count' }),
]);
const EDITORS: Record<string, CellEditorSpec & { label: string }> = {
  name: { type: 'text', nullable: true, label: 'Name' },
  count: { type: 'number', label: 'Count' },
};
const makeItems = (count: number): Item[] =>
  Array.from({ length: count }, (_, i) => ({ id: `r${i + 1}`, name: `Item ${i + 1}`, count: String(i + 1) }));

type Options = Partial<DataTableProps<Item>> & { editors?: typeof EDITORS; data?: Item[] };

function setup({ editors = EDITORS, data = makeItems(3), ...props }: Options = {}) {
  const onEdit = vi.fn();
  const onEditStart = vi.fn();
  const onEditableClick = vi.fn();
  const editing: DataTableEditing<Item> = {
    locale: 'en',
    editor: (column) => editors[column],
    cell: (row, column) => ({
      value: column === 'name' ? row.name : row.count,
      locked: row.locked?.includes(column),
      loading: row.loading?.includes(column),
    }),
    onEdit,
    onEditStart,
    onEditableClick,
  };
  const element = (items: Item[], more: Partial<DataTableProps<Item>> = {}) => (
    <div>
      <button type="button">elsewhere</button>
      <DataTable data={items} columns={columns} getRowId={(item) => item.id} editing={editing} {...props} {...more} />
    </div>
  );
  const view = render(element(data));
  return { onEdit, onEditStart, onEditableClick, update: (items: Item[], more?: Partial<DataTableProps<Item>>) => view.rerender(element(items, more)) };
}

const cell = (name: string) => screen.getByRole('gridcell', { name });
const field = () => screen.getByRole('textbox') as HTMLInputElement;
const type = (value: string) => fireEvent.change(field(), { target: { value } });
const press = (key: string, more: object = {}) => fireEvent.keyDown(document.activeElement!, { key, ...more });

describe('DataTable with editors', () => {
  it('has tab stops in its cells only when a column has an editor', () => {
    setup({ editors: {} });
    expect(screen.queryByRole('grid')).not.toBeInTheDocument();
    expect(screen.getByRole('cell', { name: 'Item 1' })).not.toHaveAttribute('tabindex');
  });

  it('moves over the cells by arrows, and saves by Enter only what changed', () => {
    const { onEdit, onEditStart } = setup();
    act(() => cell('r1').focus());
    press('ArrowRight');
    press('ArrowDown');
    expect(cell('Item 2')).toHaveFocus();
    press('Enter');
    expect(onEditStart).toHaveBeenCalledWith('r2', 'name');
    expect(field()).toHaveFocus();
    expect(field()).toHaveValue('Item 2');
    press('Enter');
    expect(onEdit).not.toHaveBeenCalled();
    expect(cell('Item 2')).toHaveFocus();

    press('F2');
    type('Two');
    press('Enter');
    expect(onEdit).toHaveBeenCalledWith('r2', 'name', 'Two', 'Item 2');
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    // The table keeps no draft: it shows the old data until it gets new one.
    expect(cell('Item 2')).toHaveFocus();
  });

  it('cancels by Escape and saves by a press elsewhere', () => {
    const { onEdit } = setup();
    fireEvent.doubleClick(cell('Item 1'));
    type('x');
    press('Escape');
    expect(onEdit).not.toHaveBeenCalled();
    fireEvent.doubleClick(cell('Item 1'));
    type('y');
    fireEvent.pointerDown(field());
    expect(onEdit).not.toHaveBeenCalled();
    fireEvent.pointerDown(screen.getByRole('button', { name: 'elsewhere' }));
    expect(onEdit).toHaveBeenCalledWith('r1', 'name', 'y', 'Item 1');
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('goes to the next and the previous cell by Tab, past what is locked', () => {
    const data = makeItems(3);
    data[1].locked = ['name'];
    const { onEdit, onEditStart } = setup({ data });
    fireEvent.doubleClick(cell('Item 1'));
    press('Tab');
    expect(field()).toHaveValue('1');
    type('10');
    press('Tab');
    expect(onEdit).toHaveBeenCalledWith('r1', 'count', '10', '1');
    expect(onEditStart).toHaveBeenLastCalledWith('r2', 'count');
    press('Tab', { shiftKey: true });
    expect(onEditStart).toHaveBeenLastCalledWith('r1', 'count');
  });

  it('keeps a wrong value in the editor and says why', () => {
    const { onEdit } = setup();
    fireEvent.doubleClick(cell('1'));
    type('1,5');
    press('Enter');
    expect(screen.getByRole('alert')).toHaveTextContent('not a number');
    fireEvent.pointerDown(screen.getByRole('button', { name: 'elsewhere' }));
    fireEvent.doubleClick(cell('Item 2'));
    expect(field()).toHaveValue('1,5');
    expect(field()).toHaveAttribute('aria-invalid', 'true');
    expect(onEdit).not.toHaveBeenCalled();
  });

  it('sets NULL by the button and by the keys, only where it may', () => {
    const { onEdit } = setup();
    fireEvent.doubleClick(cell('Item 1'));
    fireEvent.click(screen.getByRole('button', { name: 'Set NULL' }));
    expect(onEdit).toHaveBeenLastCalledWith('r1', 'name', null, 'Item 1');
    fireEvent.doubleClick(cell('Item 2'));
    press('n', { code: 'KeyN', ctrlKey: true, altKey: true });
    expect(onEdit).toHaveBeenLastCalledWith('r2', 'name', null, 'Item 2');
    fireEvent.doubleClick(cell('3'));
    expect(screen.queryByRole('button', { name: 'Set NULL' })).not.toBeInTheDocument();
  });

  it('shows NULL in the editor apart from an empty text', () => {
    const data = makeItems(1);
    data[0].name = null;
    const { onEdit } = setup({ data });
    fireEvent.doubleClick(screen.getAllByRole('gridcell')[1]);
    expect(field()).toHaveAttribute('placeholder', 'NULL');
    press('Enter');
    expect(onEdit).not.toHaveBeenCalled();
  });

  it('waits for a value that is loading', () => {
    const data = makeItems(1);
    data[0] = { ...data[0], name: 'Ite…', loading: ['name'] };
    const { onEdit, update } = setup({ data });
    fireEvent.doubleClick(cell('Ite…'));
    expect(field()).toHaveAttribute('readonly');
    expect(field()).toHaveValue('');
    update([{ ...data[0], name: 'The whole text', loading: [] }]);
    expect(field()).toHaveValue('The whole text');
    press('Enter');
    expect(onEdit).not.toHaveBeenCalled();
  });

  it('keeps the editor and what was typed through new data, sorting and a row that is gone', () => {
    const { onEdit, update } = setup();
    fireEvent.doubleClick(cell('Item 2'));
    type('typed');
    update([...makeItems(3)].reverse());
    expect(field()).toHaveValue('typed');
    expect(field()).toHaveFocus();
    update(makeItems(3).filter((item) => item.id !== 'r2'));
    expect(field()).toHaveValue('typed');
    press('Enter');
    expect(onEdit).toHaveBeenCalledWith('r2', 'name', 'typed', 'Item 2');
    expect(screen.queryByRole('gridcell', { name: 'r2' })).not.toBeInTheDocument();
  });

  it('opens the row from a cell that can not be edited, never from one that can', () => {
    const onRowClick = vi.fn();
    const { onEditableClick } = setup({ onRowClick });
    fireEvent.click(cell('Item 1'));
    fireEvent.click(cell('Item 1'));
    fireEvent.doubleClick(cell('Item 1'));
    expect(onRowClick).not.toHaveBeenCalled();
    expect(onEditableClick).toHaveBeenCalledTimes(2);
    fireEvent.click(field());
    expect(onRowClick).not.toHaveBeenCalled();
    press('Escape');
    fireEvent.click(cell('r1'));
    expect(onRowClick).toHaveBeenCalledTimes(1);
    act(() => cell('r1').focus());
    press('Enter');
    expect(onRowClick).toHaveBeenCalledTimes(2);
  });

  it('chooses from a list by keys and by click', () => {
    const editors: typeof EDITORS = {
      name: { type: 'select', nullable: true, label: 'Name', options: [{ value: 'Item 1', label: 'One' }, { value: 'b', label: 'Bee' }] },
      count: { type: 'boolean', label: 'Count' },
    };
    const { onEdit } = setup({ editors });
    fireEvent.doubleClick(cell('Item 1'));
    expect(screen.getByRole('listbox', { name: 'Name' })).toHaveFocus();
    expect(screen.getByRole('option', { name: 'One' })).toHaveAttribute('aria-selected', 'true');
    press('ArrowDown');
    press('Enter');
    expect(onEdit).toHaveBeenLastCalledWith('r1', 'name', 'b', 'Item 1');
    fireEvent.doubleClick(cell('Item 2'));
    fireEvent.click(screen.getByRole('option', { name: 'NULL' }));
    expect(onEdit).toHaveBeenLastCalledWith('r2', 'name', null, 'Item 2');
    // "1" is already true.
    onEdit.mockClear();
    fireEvent.doubleClick(cell('1'));
    expect(screen.getByRole('option', { name: 'true' })).toHaveAttribute('aria-selected', 'true');
    press('Enter');
    expect(onEdit).not.toHaveBeenCalled();
  });

  it('edits long text and JSON in a window of its own', () => {
    const editors: typeof EDITORS = { name: { type: 'multiline', label: 'Name' }, count: { type: 'json', label: 'Count' } };
    const { onEdit } = setup({ editors });
    fireEvent.doubleClick(cell('Item 1'));
    type('two\nlines');
    // The browser makes the new line itself.
    press('Enter', { shiftKey: true });
    expect(onEdit).not.toHaveBeenCalled();
    press('Enter');
    expect(onEdit).toHaveBeenLastCalledWith('r1', 'name', 'two\nlines', 'Item 1');

    fireEvent.doubleClick(cell('1'));
    const json = screen.getByRole('textbox', { name: 'Count' });
    expect(json).toHaveFocus();
    press('Enter', { ctrlKey: true });
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(onEdit).toHaveBeenCalledTimes(1);
  });

  it('tells what the user saw when the edit began, and warns when the cell has changed since', () => {
    const { onEdit, update } = setup();
    fireEvent.doubleClick(cell('Item 1'));
    const changed = makeItems(3);
    changed[0].name = 'Theirs';
    // Nothing typed yet: the newer value is shown, and the edit begins from it.
    update(changed);
    expect(field()).toHaveValue('Theirs');
    type('Mine');
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    const again = makeItems(3);
    again[0].name = 'Theirs again';
    update(again);
    expect(field()).toHaveValue('Mine');
    expect(screen.getByRole('status')).toHaveTextContent('changed while you were typing');
    press('Enter');
    expect(onEdit).toHaveBeenCalledWith('r1', 'name', 'Mine', 'Theirs');
  });

  it('keeps what was typed when the columns lose their editors, and saves when they are back', () => {
    const { onEdit, update } = setup();
    fireEvent.doubleClick(cell('Item 1'));
    type('typed');
    update(makeItems(3), { editing: undefined });
    expect(field()).toHaveValue('typed');
    press('Enter');
    expect(screen.getByRole('alert')).toHaveTextContent('can no longer be edited');
    expect(onEdit).not.toHaveBeenCalled();
    update(makeItems(3));
    press('Enter');
    expect(onEdit).toHaveBeenCalledWith('r1', 'name', 'typed', 'Item 1');
  });

  it('takes several pasted lines into a long field', () => {
    const { onEdit } = setup();
    const paste = (text: string) => fireEvent.paste(field(), { clipboardData: { getData: () => text } });
    fireEvent.doubleClick(cell('Item 1'));
    // The line break at the end of a copied cell is not a second line.
    expect(paste('one\r\n')).toBe(true);
    expect(field().tagName).toBe('INPUT');
    field().setSelectionRange(4, 6);
    expect(paste('one\r\ntwo')).toBe(false);
    expect(field().tagName).toBe('TEXTAREA');
    expect(field()).toHaveFocus();
    expect(field()).toHaveValue('Itemone\ntwo');
    press('Enter');
    expect(onEdit).toHaveBeenCalledWith('r1', 'name', 'Itemone\ntwo', 'Item 1');
  });

  it('does not save by the Enter that ends the input of a word', () => {
    const { onEdit } = setup();
    fireEvent.doubleClick(cell('Item 1'));
    type('漢字');
    press('Enter', { keyCode: 229 });
    expect(onEdit).not.toHaveBeenCalled();
    press('Enter', { keyCode: 13 });
    expect(onEdit).toHaveBeenCalledWith('r1', 'name', '漢字', 'Item 1');
  });

  it('uses a long field for a text with line breaks, so that they stay', () => {
    const data = makeItems(1);
    data[0].name = 'a\nb';
    setup({ data });
    fireEvent.doubleClick(screen.getAllByRole('gridcell')[1]);
    expect(field().tagName).toBe('TEXTAREA');
    expect(field()).toHaveValue('a\nb');
    expect(field().selectionStart).toBe(3);
  });
});

describe('DataTable with editors and many rows', () => {
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(29);
    vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(400);
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(600);
  });
  afterEach(() => vi.restoreAllMocks());

  it('keeps the editor and its text while the table scrolls away', () => {
    const { onEdit } = setup({ virtual: true, data: makeItems(5000) });
    fireEvent.doubleClick(cell('Item 2'));
    type('still here');
    const scroller = screen.getByRole('grid').parentElement!;
    act(() => {
      scroller.scrollTop = 50_000;
      fireEvent.scroll(scroller);
    });
    expect(screen.queryByRole('gridcell', { name: 'r1' })).not.toBeInTheDocument();
    expect(field()).toHaveValue('still here');
    expect(onEdit).not.toHaveBeenCalled();
  });
});

it('keeps the editor when its short table becomes a long one', () => {
  function Growing() {
    const [long, setLong] = useState(false);
    return (
      <>
        <button type="button" onClick={() => setLong(true)}>
          grow
        </button>
        <DataTable
          data={makeItems(2)}
          columns={columns}
          getRowId={(item) => item.id}
          virtual={long}
          editing={{ locale: 'en', editor: (id) => EDITORS[id], cell: (row) => ({ value: row.name }) }}
        />
      </>
    );
  }
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(400);
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(29);
  render(<Growing />);
  fireEvent.doubleClick(cell('Item 1'));
  type('z');
  fireEvent.click(screen.getByRole('button', { name: 'grow' }));
  expect(field()).toHaveValue('z');
  vi.restoreAllMocks();
});
