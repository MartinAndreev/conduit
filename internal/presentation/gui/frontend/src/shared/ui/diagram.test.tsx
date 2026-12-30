import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Diagram, type DiagramLink, type DiagramTable } from './diagram';
import { DIAGRAM_MAX_FIELDS, DIAGRAM_MAX_TABLES, fieldY, layoutDiagram, type Box } from './diagram-layout';
import { fitView, scrollView, zoomView } from './diagram-view';

const table = (id: string, fields = 3): DiagramTable => ({
  id,
  title: id,
  fields: Array.from({ length: fields }, (_, i) => ({ name: i === 0 ? 'id' : `f${i}`, type: 'int' })),
});
const link = (from: string, to: string): DiagramLink => ({ from: { table: from, field: 'f1' }, to: { table: to, field: 'id' } });

const overlaps = (boxes: Box[]) =>
  boxes.some((a, i) =>
    boxes.slice(i + 1).some((b) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height),
  );

describe('layoutDiagram', () => {
  it('puts what is referred to on the left, and tables without links at the end', () => {
    const { tables, height } = layoutDiagram(
      [table('lines'), table('alone'), table('orders'), table('users')],
      [link('lines', 'orders'), link('orders', 'users')],
    );
    const at = Object.fromEntries(tables.map((item) => [item.id, item]));
    expect(at.users.x).toBeLessThan(at.orders.x);
    expect(at.orders.x).toBeLessThan(at.lines.x);
    expect(at.alone.y).toBeGreaterThan(Math.max(at.users.y, at.orders.y, at.lines.y));
    expect(height).toBeGreaterThanOrEqual(at.alone.y + at.alone.height);
  });

  it('gives no overlapping boxes and the same picture every time, also with circles', () => {
    const tables = Array.from({ length: 150 }, (_, i) => table(`t${i}`, 2 + (i % 9)));
    // A hub with many, chains, a circle, a link to itself and groups apart.
    const links = [
      ...Array.from({ length: 60 }, (_, i) => link(`t${i + 1}`, 't0')),
      ...Array.from({ length: 30 }, (_, i) => link(`t${i + 70}`, `t${i + 69}`)),
      link('t69', 't99'),
      link('t5', 't5'),
      link('t120', 't121'),
    ];
    const first = layoutDiagram(tables, links);
    expect(overlaps(first.tables)).toBe(false);
    expect(first.tables.every((box) => box.x >= 0 && box.y >= 0 && box.x + box.width <= first.width)).toBe(true);
    expect(layoutDiagram(tables, links)).toEqual(first);
  });

  it('shows up to the limits and ignores links to unknown tables', () => {
    const many = layoutDiagram(
      Array.from({ length: DIAGRAM_MAX_TABLES + 5 }, (_, i) => table(`t${i}`, 80)),
      [link('t0', 'nowhere'), link('t0', `t${DIAGRAM_MAX_TABLES + 1}`), link('t0', 't1')],
    );
    expect(many.tables).toHaveLength(DIAGRAM_MAX_TABLES);
    expect(many.more).toBe(5);
    expect(many.tables[0].shown).toHaveLength(DIAGRAM_MAX_FIELDS);
    expect(many.tables[0].more).toBe(20);
    expect(many.links).toEqual([link('t0', 't1')]);
    // A hidden field is at the last row, an unknown one at the title.
    expect(fieldY(many.tables[0], 'f70')).toBeGreaterThan(fieldY(many.tables[0], 'f59'));
    expect(fieldY(many.tables[0], 'gone')).toBeLessThan(fieldY(many.tables[0], 'id'));
    expect(layoutDiagram([])).toMatchObject({ tables: [], width: 0, height: 0 });
  });
});

describe('the view of a diagram', () => {
  it('fits, keeps the point of a zoom and lets the page scroll on at the end', () => {
    const content = { width: 1000, height: 500 };
    const box = { width: 532, height: 432 };
    const fitted = fitView(content, box);
    expect(fitted).toEqual({ scale: 0.5, x: 16, y: 91 });
    const zoomed = zoomView(fitted, 2, { x: 100, y: 100 });
    expect((100 - zoomed.x) / zoomed.scale).toBeCloseTo((100 - fitted.x) / fitted.scale);
    expect(scrollView(fitted, 0, 100, content, box)).toEqual(fitted);
    const end = scrollView(zoomed, 0, 10_000, content, box);
    expect(end.y).toBeLessThan(zoomed.y);
    expect(scrollView(end, 0, 100, content, box)).toEqual(end);
  });
});

describe('Diagram', () => {
  beforeEach(() => {
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(600);
    vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(400);
  });
  afterEach(() => vi.restoreAllMocks());

  const tables: DiagramTable[] = [
    { id: 'u', title: 'users', group: 'public', fields: [{ name: 'id', type: 'int', key: 'primary' }] },
    { id: 'o', title: 'orders', fields: [{ name: 'user_id', key: 'foreign' }] },
  ];
  const show = (props: Partial<Parameters<typeof Diagram>[0]> = {}) =>
    render(<Diagram aria-label="Schema" tables={tables} {...props} />);
  const scale = () => Number(/scale\((.+)\)/.exec(screen.getByTestId('diagram-content').style.transform)![1]);

  it('selects by click and Space, opens by double click and Enter', () => {
    const onSelect = vi.fn();
    const onOpen = vi.fn();
    show({ onSelect, onOpen, selected: 'o' });
    const users = screen.getByRole('button', { name: 'users (public)' });
    expect(users).toHaveAccessibleDescription(/primary key.*id.*int/);
    expect(screen.getByRole('button', { name: 'orders' })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(users);
    fireEvent.keyDown(users, { key: ' ' });
    expect(onSelect.mock.calls).toEqual([['u'], ['u']]);
    fireEvent.doubleClick(users);
    fireEvent.keyDown(users, { key: 'Enter' });
    expect(onOpen.mock.calls).toEqual([['u'], ['u']]);
  });

  it('zooms by its buttons and Cmd with the wheel, and fits again', () => {
    show();
    const before = scale();
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }));
    expect(scale()).toBeGreaterThan(before);
    fireEvent.click(screen.getByRole('button', { name: 'Fit to view' }));
    expect(scale()).toBe(before);
    expect(fireEvent.wheel(screen.getByRole('group', { name: 'Schema' }), { deltaY: 100, metaKey: true })).toBe(false);
    expect(scale()).toBeLessThan(before);
    // All of it is in sight, so the wheel belongs to the page.
    fireEvent.click(screen.getByRole('button', { name: 'Fit to view' }));
    expect(fireEvent.wheel(screen.getByRole('group', { name: 'Schema' }), { deltaY: 100 })).toBe(true);
  });

  it('moves a box by dragging it, without selecting it', () => {
    const onSelect = vi.fn();
    show({ onSelect });
    const users = screen.getByRole('button', { name: 'users (public)' });
    const before = users.style.left;
    // jsdom has no PointerEvent, and without it the events have no coordinates.
    const pointer = (type: string, clientX: number, clientY: number) =>
      fireEvent(users, Object.assign(new MouseEvent(type, { bubbles: true, button: 0, clientX, clientY }), { pointerId: 1 }));
    pointer('pointerdown', 10, 10);
    pointer('pointermove', 90, 40);
    pointer('pointerup', 90, 40);
    fireEvent.click(users);
    expect(users.style.left).not.toBe(before);
    expect(onSelect).not.toHaveBeenCalled();
  });
});
