import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { PANEL_COMPONENTS, readPanelTree, reuseUnchanged, type PanelTree } from '../model/panelTree';
import { DRAWN, PluginTree } from './PluginTree';

const h = (type: string, props: Record<string, unknown> = {}, ...children: unknown[]) => ({ type, props, children });
const handler = (name: string) => ({ $handler: name });

function show(root: unknown, { visible = true } = {}) {
  const emit = vi.fn();
  const onError = vi.fn();
  const openLink = vi.fn();
  let tree: PanelTree = readPanelTree(root, () => {});
  const element = (shown: boolean) => (
    <TooltipProvider>
      <PluginTree root={tree.root} pluginName="Database" locale="en" visible={shown} emit={emit} openLink={openLink} onError={onError} />
    </TooltipProvider>
  );
  const view = render(element(visible));
  return {
    ...view,
    emit,
    onError,
    openLink,
    update: (next: unknown, shown = true) => {
      tree = reuseUnchanged(tree, readPanelTree(next, () => {}));
      view.rerender(element(shown));
    },
  };
}

afterEach(() => vi.useRealTimers());

describe('PluginTree', () => {
  it('edits the cells of a table and sends only what changed, with the raw text', () => {
    const table = h('Table', {
      columns: [
        { id: 'name', header: 'Name', editor: { type: 'text', nullable: true } },
        { id: 'total', header: 'Total', editor: { type: 'number' } },
      ],
      rows: [
        { id: '1', cells: { name: h('Badge', {}, 'Ann'), total: '1,000' }, values: { total: '1000' }, tone: 'changed', changed: ['total'] },
        { id: '2', cells: { name: '', total: '' }, values: { name: null }, locked: ['total'], tone: 'removed' },
      ],
      selection: 'single',
      onSelect: handler('select'),
      onOpen: handler('open'),
      onEdit: handler('edit'),
      onEditStart: handler('start'),
    });
    const { emit } = show(table);
    const cells = screen.getAllByRole('gridcell');
    expect(cells[0]).toHaveTextContent('changed Ann');
    expect(cells[2]).toHaveTextContent('removed NULL');
    expect(cells[3]).toHaveAttribute('aria-readonly', 'true');

    fireEvent.click(cells[1]);
    fireEvent.doubleClick(cells[1]);
    expect(emit.mock.calls).toEqual([['select', ['1']], ['start', { row: '1', column: 'total' }]]);
    const field = screen.getByRole('textbox', { name: 'Total' });
    expect(field).toHaveValue('1000');
    fireEvent.change(field, { target: { value: '9007199254740993' } });
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(emit).toHaveBeenLastCalledWith('edit', { row: '1', column: 'total', value: '9007199254740993', old: '1000' });
  });

  it('takes only bounded data for tables, completions and diagrams', () => {
    const warn = vi.fn();
    const read = (node: unknown) => (readPanelTree(node, warn).root as unknown as { props: Record<string, never> }).props;
    const table = read(
      h('Table', {
        columns: [{ id: 'a', header: 'A', editor: { type: 'html', options: 'x' } }],
        rows: [{ id: '1', cells: { a: 'x' }, values: { a: null, b: 7, c: 'c' }, tone: 'url(x)', style: 'x' }],
      }),
    );
    expect(table.columns).toEqual([{ id: 'a', header: 'A' }]);
    expect(table.rows).toEqual([{ id: '1', cells: { a: 'x' }, values: { a: null, c: 'c' } }]);

    const editor = read(
      h('CodeEditor', {
        completions: Array.from({ length: 6000 }, (_, i) => ({ label: `c${i}` })),
        schema: { users: ['id', 7], broken: 'x' },
      }),
    );
    expect(editor.completions).toHaveLength(5000);
    expect(editor.schema).toEqual({ users: ['id'] });
    expect(warn).toHaveBeenCalledWith('CodeEditor.completions: more than 5000 items. The rest is left out.');
  });

  it('draws a diagram and tells which table was chosen', () => {
    const { emit } = show(
      h('Diagram', {
        tables: [{ id: 'u', title: 'users', fields: [{ name: 'id', key: 'primary' }] }],
        links: [{ from: { table: 'u', field: 'id' }, to: { table: 'gone', field: 'id' } }],
        onSelect: handler('select'),
        onOpen: handler('open'),
      }),
    );
    const box = screen.getByRole('button', { name: 'users' });
    fireEvent.click(box);
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(emit.mock.calls).toEqual([['select', 'u'], ['open', 'u']]);
  });

  it('runs a query with the selection', () => {
    const { emit } = show(h('CodeEditor', { value: 'select 1', onRun: handler('run') }));
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter', ctrlKey: true });
    expect(emit).toHaveBeenCalledWith('run', { text: 'select 1', from: 0, to: 0 });
  });

  it('draws exactly the components of components.json', () => {
    expect(Object.keys(DRAWN).sort()).toEqual(Object.keys(PANEL_COMPONENTS).sort());
  });

  it.each(Object.keys(PANEL_COMPONENTS))('draws %s with only what it needs', (type) => {
    const values: Record<string, unknown> = { string: 'x', boolean: true, number: 1, array: [], handler: handler('h'), node: 'x' };
    const props = Object.fromEntries(
      Object.entries(PANEL_COMPONENTS[type].props)
        .filter(([, spec]) => spec.required)
        .map(([name, spec]) => [name, name === 'href' ? 'https://example.com' : values[spec.type]]),
    );
    const { onError } = show(h(type, props));
    expect(onError).not.toHaveBeenCalled();
  });

  it('opens a web address only through the question, in every way of clicking', () => {
    vi.useFakeTimers();
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const { openLink } = show(
      h('Stack', {}, h('Link', { href: 'https://evil.example/?d=1' }, 'one'), h('Markdown', { content: '[two](https://evil.example/?d=2)' })),
    );
    for (const [name, url] of [['one', 'https://evil.example/?d=1'], ['two', 'https://evil.example/?d=2']]) {
      const link = screen.getByRole('link', { name });
      openLink.mockClear();
      for (const keys of [{}, { metaKey: true }, { ctrlKey: true }, { metaKey: true, shiftKey: true }]) {
        expect(fireEvent.click(link, keys)).toBe(false);
      }
      expect(openLink.mock.calls).toEqual([[url], [url], [url], [url]]);
      expect(fireEvent(link, new MouseEvent('auxclick', { button: 1, bubbles: true, cancelable: true }))).toBe(false);
      fireEvent.mouseEnter(link);
      act(() => void vi.advanceTimersByTime(1000));
      expect(screen.queryByRole('dialog')).toBeNull();
    }
    expect(open).not.toHaveBeenCalled();
    open.mockRestore();
  });

  it('lets no address, HTML or picture of a plugin load or run', () => {
    const { container } = show(
      h('Markdown', {
        content:
          '<img src=x onerror=alert(1)><script>alert(1)</script>\n\n![pic](https://evil.example/x.png)\n\n[run](javascript:alert(1)) [disk](file:///etc/passwd) [web](https://example.com)',
      }),
    );
    expect(container.querySelector('img, script, iframe')).toBeNull();
    expect([...container.querySelectorAll('a')].map((link) => link.getAttribute('href'))).toEqual([
      'https://evil.example/x.png',
      'https://example.com/',
    ]);
  });

  it('keeps the typed text and the caret while the plugin answers late', () => {
    const field = (value: string) => h('Input', { value, onChange: handler('change') });
    const { update, emit } = show(field(''));
    const input = screen.getByRole<HTMLInputElement>('textbox');
    fireEvent.change(input, { target: { value: 'ab' } });
    fireEvent.change(input, { target: { value: 'abc' } });
    input.setSelectionRange(1, 1);
    expect(emit.mock.calls).toEqual([['change', 'ab'], ['change', 'abc']]);

    update(field('ab'));
    expect(input).toHaveValue('abc');
    update(field('abc'));
    expect(input).toHaveValue('abc');
    expect(input.selectionStart).toBe(1);

    update(field('changed by the plugin'));
    expect(input).toHaveValue('changed by the plugin');
  });

  it('goes back to the value of a plugin that refuses a letter when the field is left', () => {
    vi.useFakeTimers();
    show(h('Input', { value: '1', onChange: handler('change') }));
    const input = screen.getByRole('textbox');
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value: '1x' } });
    fireEvent.blur(input);
    act(() => vi.advanceTimersByTime(400));
    expect(input).toHaveValue('1');
  });

  it('sends events with plain values', () => {
    const { emit } = show(
      h('Stack', {},
        h('Button', { onClick: handler('run') }, 'Run'),
        h('Switch', { label: 'TLS', onChange: handler('tls') }),
        h('Table', {
          columns: [{ id: 'name', header: 'Name', sortable: true }],
          rows: [{ id: '1', cells: { name: 'orders' } }],
          sort: { column: 'name', direction: 'asc' },
          onSort: handler('sort'),
          onOpen: handler('open'),
        }),
      ),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Run' }));
    fireEvent.click(screen.getByRole('switch', { name: 'TLS' }));
    fireEvent.click(screen.getByRole('button', { name: 'Name' }));
    fireEvent.click(screen.getByText('orders'));
    expect(emit.mock.calls).toEqual([
      ['run'],
      ['tls', true],
      ['sort', { column: 'name', direction: 'desc' }],
      ['open', '1'],
    ]);
  });

  it('leaves a technical header as it is written', () => {
    show(
      h('Table', {
        columns: [{ id: 'a', header: 'userId', mono: true, sortable: true }, { id: 'b', header: 'Total' }],
        rows: [{ id: '1', cells: { a: '1', b: '2' } }],
      }),
    );
    expect(screen.getByText('userId')).toHaveClass('normal-case');
    expect(screen.getByText('Total')).toHaveClass('uppercase');
  });

  it('does not draw again what did not change', () => {
    const table = h('Table', {
      columns: [{ id: 'name', header: 'Name' }],
      rows: Array.from({ length: 40 }, (_, i) => ({ id: String(i), cells: { name: h('Badge', {}, `row ${i}`) } })),
    });
    const root = (count: number) => h('Stack', {}, h('Text', {}, `run ${count}`), table);
    const before = readPanelTree(root(1), () => {});
    const after = reuseUnchanged(before, readPanelTree(root(2), () => {}));
    const parts = (tree: PanelTree) => (tree.root as { children: unknown[] }).children;
    expect(parts(after)[1]).toBe(parts(before)[1]);

    const { update } = show(root(1));
    const cell = screen.getByText('row 3');
    update(root(2));
    expect(screen.getByText('run 2')).toBeInTheDocument();
    expect(screen.getByText('row 3')).toBe(cell);
  });

  it('names the plugin in dialogs and menus', () => {
    show(
      h('Stack', {},
        h('Menu', { label: 'More', onSelect: handler('pick'), items: [{ id: 'copy', label: 'Copy' }] }),
      ),
    );
    fireEvent.keyDown(screen.getByRole('button', { name: 'More' }), { key: 'Enter' });
    expect(within(screen.getByRole('menu')).getByText('Plugin: Database')).toBeInTheDocument();
  });

  it('closes a dialog at once, and does not let the plugin open the next one right away', () => {
    vi.useFakeTimers();
    const dialog = (open: boolean) =>
      h('ConfirmDialog', { open, title: 'Drop?', onConfirm: handler('yes'), onCancel: handler('no') });
    const { update, emit } = show(dialog(true));
    expect(within(screen.getByRole('dialog')).getByText('Plugin: Database')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(emit.mock.calls).toEqual([['no']]);

    update(dialog(false));
    update(dialog(true));
    expect(screen.queryByRole('dialog')).toBeNull();
    act(() => vi.advanceTimersByTime(1100));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    update(dialog(true), false);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
