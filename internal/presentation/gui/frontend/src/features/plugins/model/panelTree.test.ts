import { describe, expect, it, vi } from 'vitest';
import { jsonSize, PANEL_COMPONENTS, PANEL_LIMITS, readPanelTree, reuseUnchanged, type PanelElement } from './panelTree';

const h = (type: string, props: Record<string, unknown> = {}, ...children: unknown[]) => ({ type, props, children });

function read(root: unknown) {
  const warn = vi.fn();
  const tree = readPanelTree(root, warn);
  return { root: tree.root as PanelElement, cut: tree.cut, warnings: warn.mock.calls.map(([text]) => text as string) };
}

describe('readPanelTree', () => {
  it('leaves out what is not in components.json and keeps the rest', () => {
    const { root, warnings } = read(
      h('Stack', { gap: 'huge', className: 'fixed inset-0', style: { color: 'red' }, dangerouslySetInnerHTML: { __html: 'x' } },
        h('script', {}, 'alert(1)'),
        h('constructor'),
        h('Text', { tone: 'muted' }, 'Hello', 7, null, false),
      ),
    );
    expect(root).toEqual({
      type: 'Stack',
      props: {},
      children: [{ type: 'Text', props: { tone: 'muted' }, children: ['Hello', 7] }],
    });
    expect(warnings).toEqual([
      'Stack: unknown property "className"',
      'Stack: unknown property "style"',
      'Stack: unknown property "dangerouslySetInnerHTML"',
      'Stack.gap: wrong value "huge"',
      'Stack: unknown component "script"',
      'Stack: unknown component "constructor"',
    ]);
  });

  it('takes only addresses that a browser may open', () => {
    for (const href of ['javascript:alert(1)', ' JavaScript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', '/api/v1/x']) {
      expect(read(h('Link', { href })).root).toBeNull();
    }
    expect(read(h('Link', { href: 'https:example.com' })).root.props.href).toBe('https://example.com/');
  });

  it('gives handlers only by their name', () => {
    expect(read(h('Button', { onClick: { $handler: 'h1', extra: 1 } })).root.props.onClick).toEqual({ handler: 'h1' });
    expect(read(h('Button', { onClick: 'alert(1)' })).root.props).toEqual({});
  });

  it('skips a component without something that it needs, and repeated ids', () => {
    expect(read(h('Stack', {}, h('Markdown'), 'after')).root.children).toEqual(['after']);
    const column = { id: 'a', header: 'A' };
    const row = { id: '1', cells: { a: h('Badge', {}, 'x') } };
    const { root, warnings } = read(h('Table', { columns: [column], rows: [row, row] }));
    expect(root.props.rows).toHaveLength(1);
    expect(warnings).toEqual(['Table.rows: "1" is there more than once']);
  });

  it('stops at the limits of the list', () => {
    const wide = read(h('Stack', {}, ...Array.from({ length: PANEL_LIMITS.nodes + 10 }, () => 'x')));
    expect(wide.cut).toBe(true);
    expect(wide.root.children).toHaveLength(PANEL_LIMITS.nodes - 1);

    let deep: unknown = 'end';
    for (let i = 0; i < PANEL_LIMITS.depth + 5; i++) deep = h('Stack', {}, deep);
    expect(read(deep).cut).toBe(true);
  });

  it('shows a table with more rows than the limit of elements', () => {
    const rows = Array.from({ length: PANEL_LIMITS.nodes * 2 }, (_, i) => ({ id: String(i), cells: { a: `row ${i}` } }));
    const { root, cut } = read(h('Table', { columns: [{ id: 'a', header: 'A' }], rows }));
    expect(cut).toBe(false);
    expect(root.props.rows).toHaveLength(rows.length);
  });

  it('knows every kind of value in components.json', () => {
    const kinds = new Set<string>();
    JSON.stringify(PANEL_COMPONENTS, (name, value: unknown) => {
      if (name === 'type' && typeof value === 'string') kinds.add(value);
      return value;
    });
    const known = ['string', 'number', 'boolean', 'enum', 'handler', 'array', 'object', 'record', 'node', 'ref'];
    expect([...kinds].filter((kind) => !known.includes(kind))).toEqual([]);
  });
});

describe('jsonSize', () => {
  it('counts bytes, and refuses what is not JSON or has no end', () => {
    expect(jsonSize({ a: 'жж' }, 1000)).toBeGreaterThanOrEqual(new TextEncoder().encode('{"a":"жж"}').length);
    expect(jsonSize('x'.repeat(50), 10)).toBeGreaterThan(10);
    expect(jsonSize(new Map(), 1000)).toBeNull();
    const loop: unknown[] = [];
    loop.push(loop);
    expect(jsonSize(loop, 1e6)).toBeNull();
  });
});

describe('reuseUnchanged', () => {
  it('keeps the same objects for rows that did not change, also at another place', () => {
    const before = { rows: [{ id: '1', name: 'a' }, { id: '2', name: 'b' }], columns: [{ id: 'name' }] };
    const after = reuseUnchanged(before, {
      rows: [{ id: '0', name: 'new' }, { id: '1', name: 'a' }, { id: '2', name: 'c' }],
      columns: [{ id: 'name' }],
    });
    expect(after.rows[1]).toBe(before.rows[0]);
    expect(after.rows[2]).not.toBe(before.rows[1]);
    expect(after.columns).toBe(before.columns);
    expect(reuseUnchanged(before, structuredClone(before))).toBe(before);
  });
});
