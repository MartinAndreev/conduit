import schema from '@panelui/components.json';
import { isKnownIcon } from './icons';

type PropSpec = {
  type: 'string' | 'number' | 'boolean' | 'enum' | 'handler' | 'array' | 'object' | 'record' | 'node' | 'ref';
  required?: boolean;
  nullable?: boolean;
  /** A list or a record of data: its items are bounded by this and not counted as elements. */
  maxItems?: number;
  values?: unknown;
  items?: PropSpec;
  fields?: Record<string, PropSpec>;
  ref?: string;
};

interface ComponentSpec {
  children: 'nodes' | 'text' | 'none';
  props: Record<string, PropSpec>;
}

export const PANEL_LIMITS = schema.limits;
export const PANEL_COMPONENTS = schema.components as unknown as Record<string, ComponentSpec>;
const TYPES = schema.types as unknown as Record<string, PropSpec>;

/** Names a function in the plugin. The app only sends the name back. */
export interface PanelHandler {
  handler: string;
}

export interface PanelElement {
  type: string;
  key?: string;
  /** Checked against `components.json`: only known names, with values of the right type. */
  props: Record<string, unknown>;
  children: PanelNode[];
}

export type PanelNode = string | number | PanelElement;

export interface PanelTree {
  root: PanelNode | null;
  /** Something was left out, because the panel is over the limits. */
  cut: boolean;
}

/** What a value takes as JSON, counted only up to the limit. Null when it is not JSON or is nested too deep. */
export function jsonSize(value: unknown, limit: number): number | null {
  const maxDepth = PANEL_LIMITS.depth * 8;
  const left: Array<[value: unknown, depth: number]> = [[value, 0]];
  let size = 0;
  while (left.length > 0 && size <= limit) {
    const [current, depth] = left.pop()!;
    if (depth > maxDepth) return null;
    if (typeof current === 'string') size += textSize(current, limit - size);
    else if (current === null || current === undefined || typeof current === 'boolean') size += 4;
    else if (typeof current === 'number') size += 8;
    else if (Array.isArray(current)) {
      size += 2 + current.length;
      if (size <= limit) for (const item of current) left.push([item, depth + 1]);
    } else if (isRecord(current)) {
      size += 2;
      for (const name of Object.keys(current)) {
        size += textSize(name, limit - size) + 2;
        if (size > limit) break;
        left.push([current[name], depth + 1]);
      }
    } else return null;
  }
  return size;
}

function textSize(text: string, limit: number): number {
  if (text.length > limit) return text.length + 2;
  let size = text.length + 2;
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code > 0x7f) size += code > 0x7ff ? 2 : 1;
  }
  return size;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== 'object' || value === null) return false;
  const proto = Object.getPrototypeOf(value) as object | null;
  // The message comes from another page, so its objects may have another Object.prototype.
  return proto === null || Object.getPrototypeOf(proto) === null;
}

const SKIP = Symbol('skip');

function preview(value: unknown): string {
  if (typeof value === 'string') return JSON.stringify(value.length > 40 ? `${value.slice(0, 40)}…` : value);
  if (typeof value === 'number' || typeof value === 'boolean' || value === null) return String(value);
  return Array.isArray(value) ? 'a list' : typeof value;
}

/** The full form of an address that may be opened. A short form like `https:host` could get past later checks. */
export function safeAddress(href: string): string | null {
  try {
    const url = new URL(href);
    return ['http:', 'https:', 'mailto:'].includes(url.protocol) ? url.href : null;
  } catch {
    return null;
  }
}

/**
 * Copies the parts of the tree that `components.json` allows. What is not known is left out with a warning
 * for the developer of the plugin; the rest is still drawn.
 */
export function readPanelTree(root: unknown, warn: (text: string) => void): PanelTree {
  let count = 0;
  let cut = false;

  /** Everything that is drawn counts. Plain text in a table does not, because only the visible rows are drawn. */
  const take = (): boolean => {
    if (count >= PANEL_LIMITS.nodes) {
      if (!cut) warn(`The panel has more than ${PANEL_LIMITS.nodes} elements. The rest is not shown.`);
      cut = true;
      return false;
    }
    count++;
    return true;
  };

  const readNode = (value: unknown, path: string, depth: number, inTable = false): PanelNode | null => {
    if (value === null || value === undefined || typeof value === 'boolean') return null;
    if (typeof value === 'string' || (typeof value === 'number' && Number.isFinite(value))) {
      return inTable || take() ? value : null;
    }
    if (!isRecord(value) || typeof value.type !== 'string') {
      warn(`${path || 'The panel'}: ${preview(value)} can't be shown`);
      return null;
    }
    if (!Object.hasOwn(PANEL_COMPONENTS, value.type)) {
      warn(`${path || 'The panel'}: unknown component ${preview(value.type)}`);
      return null;
    }
    if (depth > PANEL_LIMITS.depth) {
      warn(`${path}: more than ${PANEL_LIMITS.depth} levels. The rest is not shown.`);
      cut = true;
      return null;
    }
    if (!take()) return null;

    const { type } = value;
    const spec = PANEL_COMPONENTS[type];
    const own = path ? `${path} > ${type}` : type;
    const props = readFields(isRecord(value.props) ? value.props : {}, spec.props, own, depth, type === 'Table');
    if (props === SKIP) return null;

    const element: PanelElement = { type, props, children: [] };
    if (typeof value.key === 'string' || typeof value.key === 'number') element.key = String(value.key);
    const children = Array.isArray(value.children) ? value.children : [];
    if (spec.children === 'none') {
      if (children.length > 0) warn(`${own}: does not take children`);
      return element;
    }
    for (const child of children) {
      if (count >= PANEL_LIMITS.nodes) {
        take();
        break;
      }
      if (spec.children === 'text' && typeof child === 'object' && child !== null) {
        warn(`${own}: takes only text`);
        continue;
      }
      const node = readNode(child, own, depth + 1);
      if (node !== null) element.children.push(node);
    }
    return element;
  };

  const atMost = <T>(list: T[], limit: number | undefined, path: string): T[] => {
    if (limit === undefined || list.length <= limit) return list;
    warn(`${path}: more than ${limit} items. The rest is left out.`);
    cut = true;
    return list.slice(0, limit);
  };

  const readFields = (
    value: Record<string, unknown>,
    fields: Record<string, PropSpec>,
    path: string,
    depth: number,
    inTable: boolean,
    ids?: Set<string>,
  ): Record<string, unknown> | typeof SKIP => {
    for (const name of Object.keys(value)) {
      if (!Object.hasOwn(fields, name)) warn(`${path}: unknown property ${preview(name)}`);
    }
    const result: Record<string, unknown> = {};
    for (const [name, spec] of Object.entries(fields)) {
      const given = Object.hasOwn(value, name) ? value[name] : undefined;
      const read =
        given === undefined || (given === null && spec.type !== 'node')
          ? SKIP
          : readValue(given, spec, `${path}.${name}`, depth, inTable, ids);
      if (read !== SKIP) {
        result[name] = read;
        if ((name === 'icon' || path.endsWith('Icon')) && typeof read === 'string' && !isKnownIcon(read)) {
          warn(`${path}.${name}: unknown icon ${preview(read)}`);
        }
      } else if (spec.required) {
        warn(`${path}: needs ${name}`);
        return SKIP;
      }
    }
    return result;
  };

  const readValue = (
    value: unknown,
    spec: PropSpec,
    path: string,
    depth: number,
    inTable: boolean,
    ids?: Set<string>,
  ): unknown => {
    const wrong = () => {
      warn(`${path}: wrong value ${preview(value)}`);
      return SKIP;
    };
    switch (spec.type) {
      case 'string':
        if (typeof value !== 'string') return wrong();
        return path.endsWith('Link.href') ? (safeAddress(value) ?? wrong()) : value;
      case 'number':
        return typeof value === 'number' && Number.isFinite(value) ? value : wrong();
      case 'boolean':
        return typeof value === 'boolean' ? value : wrong();
      case 'enum':
        return (spec.values as unknown[]).includes(value) ? value : wrong();
      case 'handler': {
        const name = isRecord(value) ? value.$handler : undefined;
        return typeof name === 'string' && name.length <= 200 ? ({ handler: name } satisfies PanelHandler) : wrong();
      }
      case 'node':
        return readNode(value, path, depth + 1, inTable) ?? '';
      case 'record': {
        if (!isRecord(value)) return wrong();
        const values = spec.values as PropSpec;
        return Object.fromEntries(
          atMost(Object.entries(value), spec.maxItems, path).flatMap(([name, item]) => {
            if (item === null && values.nullable) return [[name, null]];
            const read = readValue(item, values, `${path}.${name}`, depth, inTable, ids);
            return read === SKIP ? [] : [[name, read]];
          }),
        );
      }
      case 'object':
        return isRecord(value) ? readFields(value, spec.fields!, path, depth, inTable, ids) : wrong();
      case 'ref':
        if (depth > PANEL_LIMITS.depth) {
          warn(`${path}: more than ${PANEL_LIMITS.depth} levels. The rest is not shown.`);
          cut = true;
          return SKIP;
        }
        return readValue(value, TYPES[spec.ref!], path, depth + 1, inTable, ids);
      case 'array': {
        if (!Array.isArray(value)) return wrong();
        const items = spec.items!;
        const drawn = items.type !== 'string' && spec.maxItems === undefined && !(inTable && path.endsWith('.rows'));
        // The app finds an item again by its id, and in a tree the ids of all levels are together.
        const seen = (items.type === 'ref' && ids) || new Set<string>();
        const result: unknown[] = [];
        for (const item of atMost(value, spec.maxItems, path)) {
          if (drawn && !take()) break;
          const read = readValue(item, items, `${path}[]`, depth, inTable, seen);
          if (read === SKIP) continue;
          const id = isRecord(read) ? (read.id ?? (items.fields?.value?.type === 'string' ? read.value : undefined)) : undefined;
          if (typeof id === 'string' && items.type !== 'string') {
            if (seen.has(id)) {
              warn(`${path}: ${preview(id)} is there more than once`);
              continue;
            }
            seen.add(id);
          }
          result.push(read);
        }
        return result;
      }
    }
  };

  const node = readNode(root, '', 1);
  return { root: node, cut };
}

/**
 * Gives back the parts of the previous tree that are the same in the next one, so that only the changed parts are
 * drawn again. Items with an id or a key are compared with the same item, also when its place is different.
 */
export function reuseUnchanged<T>(previous: unknown, next: T): T {
  if (Object.is(previous, next)) return next;
  if (Array.isArray(next)) {
    if (!Array.isArray(previous)) return next;
    const byId = new Map<unknown, unknown>();
    for (const item of previous) {
      const id = identity(item);
      if (id !== undefined) byId.set(id, item);
    }
    let same = previous.length === next.length;
    const result = next.map((item, index) => {
      const id = identity(item);
      const reused = reuseUnchanged(id === undefined ? previous[index] : byId.get(id), item);
      if (reused !== previous[index]) same = false;
      return reused;
    });
    return (same ? previous : result) as T;
  }
  if (typeof next !== 'object' || next === null) return next;
  if (typeof previous !== 'object' || previous === null || Array.isArray(previous)) return next;
  const before = previous as Record<string, unknown>;
  const after = next as Record<string, unknown>;
  const names = Object.keys(after);
  let same = names.length === Object.keys(before).length;
  const result = Object.fromEntries(
    names.map((name) => {
      const reused = reuseUnchanged(before[name], after[name]);
      if (!Object.hasOwn(before, name) || reused !== before[name]) same = false;
      return [name, reused];
    }),
  );
  return (same ? previous : result) as T;
}

function identity(item: unknown): unknown {
  if (typeof item !== 'object' || item === null) return undefined;
  const { id, key } = item as { id?: unknown; key?: unknown };
  return id ?? key;
}
