// Where the boxes and lines of a Diagram go. Pure and deterministic: the same tables give the same picture.

export interface DiagramField {
  name: string;
  type?: string;
  key?: 'primary' | 'foreign';
}

export interface DiagramTable {
  id: string;
  title: string;
  group?: string;
  fields: DiagramField[];
}

export interface DiagramEnd {
  table: string;
  field: string;
}

export interface DiagramLink {
  from: DiagramEnd;
  to: DiagramEnd;
}

export const DIAGRAM_MAX_TABLES = 200;
export const DIAGRAM_MAX_FIELDS = 60;

export const HEADER_HEIGHT = 30;
export const FIELD_HEIGHT = 20;
const BOX_PADDING = 6;
const MIN_WIDTH = 168;
const MAX_WIDTH = 300;
/** About one character of the monospace text of a field. */
const CHARACTER = 6.7;
const COLUMN_GAP = 88;
const ROW_GAP = 24;
const GROUP_GAP = 56;
/** A layer with more than fits in this height goes on in another column. */
const MIN_COLUMN_HEIGHT = 900;

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface LaidTable extends DiagramTable, Box {
  shown: DiagramField[];
  /** Fields that are not shown. */
  more: number;
}

export interface DiagramLayout {
  tables: LaidTable[];
  /** Links between two shown tables. */
  links: DiagramLink[];
  width: number;
  height: number;
  /** Tables that are not shown. */
  more: number;
}

function sized(table: DiagramTable): LaidTable {
  const shown = table.fields.slice(0, DIAGRAM_MAX_FIELDS);
  const more = table.fields.length - shown.length;
  // The key icon takes room beside the name, and the title has the group after it.
  const characters = shown.reduce(
    (most, field) => Math.max(most, field.name.length + (field.type ? field.type.length + 2 : 0) + 3),
    table.title.length + (table.group ? table.group.length + 3 : 0) + 2,
  );
  return {
    ...table,
    shown,
    more,
    x: 0,
    y: 0,
    width: Math.round(Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, characters * CHARACTER + 20))),
    height: HEADER_HEIGHT + (shown.length + (more > 0 ? 1 : 0)) * FIELD_HEIGHT + BOX_PADDING,
  };
}

interface Block {
  boxes: LaidTable[];
  width: number;
  height: number;
}

/**
 * Columns by foreign keys: what is referred to is on the left of what refers to it. A link that closes a circle does
 * not count.
 */
function layersOf(members: number[], targets: number[][]): Map<number, number> {
  const layer = new Map<number, number>();
  const visiting = new Set<number>();
  for (const start of members) {
    const stack = [start];
    while (stack.length > 0) {
      const node = stack[stack.length - 1];
      if (layer.has(node)) {
        stack.pop();
        continue;
      }
      visiting.add(node);
      const waiting = targets[node].filter((target) => !layer.has(target) && !visiting.has(target));
      if (waiting.length > 0) {
        stack.push(waiting[0]);
        continue;
      }
      layer.set(node, targets[node].reduce((most, target) => Math.max(most, (layer.get(target) ?? -1) + 1), 0));
      visiting.delete(node);
      stack.pop();
    }
  }
  return layer;
}

function connectedBlock(members: number[], boxes: LaidTable[], targets: number[][], neighbours: number[][]): Block {
  const layer = layersOf(members, targets);
  const layers: number[][] = [];
  for (const node of members) (layers[layer.get(node)!] ??= []).push(node);
  const filled = layers.filter(Boolean);

  // Puts each box near the ones it is linked with, so that fewer lines cross.
  const place = new Map<number, number>();
  const remember = (column: number[]) => column.forEach((node, at) => place.set(node, (at + 0.5) / column.length));
  filled.forEach(remember);
  for (let sweep = 0; sweep < 4; sweep++) {
    const order = sweep % 2 === 0 ? filled : [...filled].reverse();
    for (const column of order) {
      const wanted = new Map(
        column.map((node) => {
          const near = neighbours[node];
          return [node, near.reduce((sum, other) => sum + place.get(other)!, 0) / (near.length || 1)];
        }),
      );
      column.sort((a, b) => wanted.get(a)! - wanted.get(b)! || a - b);
      remember(column);
    }
  }

  const area = members.reduce((sum, node) => sum + (boxes[node].width + COLUMN_GAP) * (boxes[node].height + ROW_GAP), 0);
  const limit = Math.max(MIN_COLUMN_HEIGHT, Math.sqrt(area / 1.6));
  const columns: Array<{ nodes: number[]; height: number }> = [];
  for (const nodes of filled) {
    let column = { nodes: [] as number[], height: 0 };
    columns.push(column);
    for (const node of nodes) {
      const { height } = boxes[node];
      if (column.nodes.length > 0 && column.height + ROW_GAP + height > limit) {
        column = { nodes: [], height: 0 };
        columns.push(column);
      }
      column.height += (column.nodes.length > 0 ? ROW_GAP : 0) + height;
      column.nodes.push(node);
    }
  }

  const height = Math.max(...columns.map((column) => column.height));
  let x = 0;
  for (const column of columns) {
    let y = Math.round((height - column.height) / 2);
    const width = Math.max(...column.nodes.map((node) => boxes[node].width));
    for (const node of column.nodes) {
      Object.assign(boxes[node], { x, y, width });
      y += boxes[node].height + ROW_GAP;
    }
    x += width + COLUMN_GAP;
  }
  return { boxes: members.map((node) => boxes[node]), width: x - COLUMN_GAP, height };
}

/** Puts blocks in lines from the left, in their order. Returns how far down they go. */
function pack(blocks: Block[], top: number, limit: number, gap: number): number {
  let x = 0;
  let y = top;
  let line = 0;
  for (const block of blocks) {
    if (x > 0 && x + block.width > limit) {
      x = 0;
      y += line + gap;
      line = 0;
    }
    for (const box of block.boxes) {
      box.x += x;
      box.y += y;
    }
    x += block.width + gap;
    line = Math.max(line, block.height);
  }
  return blocks.length > 0 ? y + line : top;
}

export function layoutDiagram(tables: DiagramTable[], links: DiagramLink[] = []): DiagramLayout {
  const seen = new Set<string>();
  const unique = tables.filter((table) => !seen.has(table.id) && Boolean(seen.add(table.id)));
  const boxes = unique.slice(0, DIAGRAM_MAX_TABLES).map(sized);
  const index = new Map(boxes.map((box, at) => [box.id, at]));
  const known = links.filter((link) => index.has(link.from.table) && index.has(link.to.table));

  const targets = boxes.map(() => new Set<number>());
  const neighbours = boxes.map(() => new Set<number>());
  for (const link of known) {
    const from = index.get(link.from.table)!;
    const to = index.get(link.to.table)!;
    if (from === to) continue;
    targets[from].add(to);
    neighbours[from].add(to);
    neighbours[to].add(from);
  }
  const targetLists = targets.map((set) => [...set]);
  const neighbourLists = neighbours.map((set) => [...set]);

  const blocks: Block[] = [];
  const alone: Block[] = [];
  const placed = new Set<number>();
  boxes.forEach((box, start) => {
    if (placed.has(start)) return;
    placed.add(start);
    const members = [start];
    for (let i = 0; i < members.length; i++) {
      for (const next of neighbourLists[members[i]]) {
        if (!placed.has(next)) {
          placed.add(next);
          members.push(next);
        }
      }
    }
    if (members.length === 1) alone.push({ boxes: [box], width: box.width, height: box.height });
    else blocks.push(connectedBlock(members.sort((a, b) => a - b), boxes, targetLists, neighbourLists));
  });
  // The big groups first; the tables without links are at the end.
  blocks.sort((a, b) => b.boxes.length - a.boxes.length);

  const all = [...blocks, ...alone];
  const area = all.reduce((sum, block) => sum + (block.width + GROUP_GAP) * (block.height + GROUP_GAP), 0);
  const limit = Math.max(...all.map((block) => block.width), Math.sqrt(area * 1.6), 0);
  const linked = pack(blocks, 0, limit, GROUP_GAP);
  const height = pack(alone, blocks.length > 0 && alone.length > 0 ? linked + GROUP_GAP : linked, limit, ROW_GAP);

  return {
    tables: boxes,
    links: known,
    width: boxes.reduce((most, box) => Math.max(most, box.x + box.width), 0),
    height,
    more: unique.length - boxes.length,
  };
}

/** The middle of the row of a field. The header when the table has no such field. */
export function fieldY(table: LaidTable, field: string): number {
  const at = table.fields.findIndex((item) => item.name === field);
  if (at < 0) return table.y + HEADER_HEIGHT / 2;
  // A hidden field is at the "and N more" row.
  return table.y + HEADER_HEIGHT + Math.min(at, table.shown.length) * FIELD_HEIGHT + FIELD_HEIGHT / 2;
}

export interface LinkLine {
  path: string;
  start: { x: number; y: number };
  end: { x: number; y: number };
}

/** A curve from field to field, leaving each box on the side that faces the other one. */
export function linkLine(from: LaidTable, fromField: string, to: LaidTable, toField: string): LinkLine {
  const y1 = fieldY(from, fromField);
  const y2 = fieldY(to, toField);
  const rightOf = from.x >= to.x + to.width;
  const leftOf = from.x + from.width <= to.x;
  // Boxes above each other, or one box: the line goes around on the right.
  const x1 = rightOf ? from.x : from.x + from.width;
  const x2 = leftOf ? to.x : to.x + to.width;
  const bend = rightOf || leftOf ? Math.max(32, Math.abs(x2 - x1) / 2) : 48;
  const c1 = rightOf ? x1 - bend : x1 + bend;
  const c2 = leftOf ? x2 - bend : x2 + bend;
  return { path: `M ${x1} ${y1} C ${c1} ${y1}, ${c2} ${y2}, ${x2} ${y2}`, start: { x: x1, y: y1 }, end: { x: x2, y: y2 } };
}
