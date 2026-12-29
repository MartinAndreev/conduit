// Runs the components of a panel and turns them into the JSON tree that
// Conduit draws. Every change renders the whole panel again.

import schema from '../../../plugins/panelui/components.json';
import { Fragment, VNode, type ComponentFunction, type Props } from './jsx';

export type JSONNode = string | number | null | { type: string; key?: string; props?: Record<string, unknown>; children?: JSONNode[] };

interface PropType {
  type: string;
  items?: PropType;
  fields?: Record<string, PropType>;
  values?: PropType | unknown[];
  ref?: string;
}

const components = schema.components as unknown as Record<string, { children: string; props: Record<string, PropType> }>;
const namedTypes = schema.types as unknown as Record<string, PropType>;
const { limits } = schema;

const maxNestedRenders = 25;

interface Hook {
  kind: string;
  value?: unknown;
  deps?: readonly unknown[];
  cleanup?: (() => void) | void;
}

interface Instance {
  id: number;
  type: ComponentFunction;
  hooks: Hook[];
  children: Map<string, Instance>;
  pending: Map<string, Instance>;
  /** The children of a render that did not finish. They keep their state. */
  draft: Map<string, Instance>;
  live: boolean;
}

interface PendingEffect {
  hook: Hook;
  create: () => (() => void) | void;
  deps: readonly unknown[] | undefined;
}

type Warn = (text: string) => void;

function sameDeps(a: readonly unknown[] | undefined, b: readonly unknown[] | undefined): boolean {
  return a !== undefined && b !== undefined && a.length === b.length && a.every((value, i) => Object.is(value, b[i]));
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value) && !(value instanceof VNode);
}

let current: Renderer | null = null;

export function activeRenderer(): Renderer {
  if (!current) throw new Error('Hooks can only be called while a component renders');
  return current;
}

export class Renderer {
  private root: Instance;
  private nextInstance = 1;
  private nextHandler = 1;
  private handlers = new Map<string, (...args: unknown[]) => unknown>();
  private handlerIds = new Map<string, string>();
  private newHandlers = this.handlers;
  private newHandlerIds = this.handlerIds;
  private effects: PendingEffect[] = [];
  private instance: Instance | null = null;
  private hookIndex = 0;
  private nodes = 0;
  /** Plain text in a table does not count, because only the visible rows are drawn. */
  private inTable = false;
  private dirty = false;
  private warned = new Set<string>();

  constructor(
    component: ComponentFunction,
    private readonly requestRender: () => void,
    private readonly warn: Warn,
    private readonly reportError: (error: unknown) => void,
  ) {
    this.root = this.createInstance(component);
  }

  /** Renders the panel. The caller sends the result and then calls runEffects. */
  render(): JSONNode {
    for (let round = 0; round < maxNestedRenders; round++) {
      this.dirty = false;
      this.effects = [];
      this.nodes = 0;
      this.inTable = false;
      this.newHandlers = new Map();
      this.newHandlerIds = new Map();
      const out: JSONNode[] = [];
      const previous = current;
      current = this;
      try {
        this.renderInstance(this.root, {}, '0', out, 0);
      } finally {
        current = previous;
        this.instance = null;
      }
      if (this.dirty) continue;
      this.commit(this.root);
      this.handlers = this.newHandlers;
      this.handlerIds = this.newHandlerIds;
      return single(out);
    }
    throw new Error('Too many renders: a component changes its state every time it renders');
  }

  runEffects(): void {
    const effects = this.effects;
    this.effects = [];
    for (const { hook } of effects) this.cleanUp(hook);
    for (const { hook, create, deps } of effects) {
      hook.deps = deps;
      try {
        hook.cleanup = create();
      } catch (error) {
        this.reportError(error);
      }
    }
  }

  handler(id: string): ((...args: unknown[]) => unknown) | undefined {
    return this.handlers.get(id);
  }

  // Hooks.

  hook(kind: string, create: () => Hook): Hook {
    const instance = this.instance;
    if (!instance) throw new Error('Hooks can only be called while a component renders');
    const index = this.hookIndex++;
    const existing = instance.hooks[index];
    if (!existing) return (instance.hooks[index] = create());
    if (existing.kind !== kind) throw new Error('Hooks must be called in the same order on every render');
    return existing;
  }

  effect(create: PendingEffect['create'], deps: readonly unknown[] | undefined): void {
    const hook = this.hook('effect', () => ({ kind: 'effect' }));
    if (!sameDeps(hook.deps, deps)) this.effects.push({ hook, create, deps });
  }

  /** A state change during a render starts that render again. */
  invalidate(): void {
    if (current === this) this.dirty = true;
    else this.requestRender();
  }

  private createInstance(type: ComponentFunction): Instance {
    return { id: this.nextInstance++, type, hooks: [], children: new Map(), pending: new Map(), draft: new Map(), live: false };
  }

  private renderInstance(instance: Instance, props: Props, key: string, out: JSONNode[], depth: number): void {
    const outer = this.instance;
    const outerIndex = this.hookIndex;
    const outerEffects = this.effects;
    this.instance = instance;
    this.hookIndex = 0;
    this.effects = [];
    instance.draft = instance.pending;
    instance.pending = new Map();
    const result = instance.type(props);
    const ownEffects = this.effects;
    if (instance.live && this.hookIndex !== instance.hooks.length) {
      throw new Error('Hooks must be called in the same order on every render');
    }
    this.instance = outer;
    this.hookIndex = outerIndex;
    this.effects = outerEffects;
    this.visit(result, instance, 'r', key, out, depth);
    // Effects of the components inside run first.
    this.effects.push(...ownEffects);
  }

  private commit(instance: Instance): void {
    for (const [slot, child] of instance.children) {
      if (instance.pending.get(slot) !== child) this.unmount(child);
    }
    instance.children = instance.pending;
    instance.live = true;
    for (const child of instance.children.values()) this.commit(child);
  }

  private unmount(instance: Instance): void {
    for (const hook of instance.hooks) this.cleanUp(hook);
    for (const child of instance.children.values()) this.unmount(child);
  }

  private cleanUp(hook: Hook): void {
    const { cleanup } = hook;
    hook.cleanup = undefined;
    if (typeof cleanup !== 'function') return;
    try {
      cleanup();
    } catch (error) {
      this.reportError(error);
    }
  }

  /**
   * Adds what value shows to out. slot names the place in the component, so
   * state stays with it. key names the place in the parent of the JSON tree:
   * lists are flattened there, and a node keeps its key when its neighbours go.
   */
  private visit(value: unknown, owner: Instance, slot: string, key: string, out: JSONNode[], depth: number): void {
    if (value === null || value === undefined || typeof value === 'boolean') return;
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'bigint') {
      if (!this.inTable) this.countNode();
      out.push(typeof value === 'number' && Number.isFinite(value) ? value : String(value));
      return;
    }
    if (Array.isArray(value)) {
      this.visitList(value, owner, slot, key, out, depth, false);
      return;
    }
    if (!(value instanceof VNode)) {
      this.warnOnce(`A ${typeof value === 'function' ? 'function' : 'plain object'} cannot be shown. Show text or components.`);
      return;
    }
    if (typeof value.type === 'function') {
      const known = [owner.children.get(slot), owner.draft.get(slot)].find((instance) => instance?.type === value.type);
      const instance = known ?? this.createInstance(value.type);
      owner.pending.set(slot, instance);
      this.renderInstance(instance, value.props, key, out, depth);
      return;
    }
    if (typeof value.type !== 'string') {
      throw new Error('A component is undefined. Check the names in the import.');
    }
    if (value.type === Fragment) {
      this.visitChildren(value, owner, `${slot}/f`, key, out, depth);
      return;
    }
    this.countNode();
    if (depth >= limits.depth) throw new Error(`The panel has more than ${limits.depth} components inside each other`);
    const place = `${slot}:${value.type}`;
    const known = Object.hasOwn(components, value.type) ? components[value.type].props : {};
    const props: Record<string, unknown> = {};
    const outside = this.inTable;
    this.inTable = value.type === 'Table';
    for (const [name, prop] of Object.entries(value.props)) {
      const type = Object.hasOwn(known, name) ? known[name] : undefined;
      if (name === 'children' || prop === undefined || (prop === null && type?.type !== 'node')) continue;
      props[name] = this.convert(prop, type, owner, `${place}.${name}`, depth + 1);
    }
    this.inTable = false;
    const children: JSONNode[] = [];
    this.visitChildren(value, owner, place, '', children, depth + 1);
    this.inTable = outside;
    out.push({
      type: value.type,
      key,
      ...(Object.keys(props).length > 0 && { props }),
      ...(children.length > 0 && { children }),
    });
  }

  private visitChildren(node: VNode, owner: Instance, slot: string, key: string, out: JSONNode[], depth: number): void {
    const { children } = node.props;
    if (Array.isArray(children)) this.visitList(children, owner, slot, key, out, depth, node.fixed);
    else this.visit(children, owner, `${slot}/0`, key === '' ? '0' : `${key}/0`, out, depth);
  }

  private visitList(list: unknown[], owner: Instance, slot: string, key: string, out: JSONNode[], depth: number, fixed: boolean): void {
    const seen = new Set<string>();
    list.forEach((child, index) => {
      let name = String(index);
      if (child instanceof VNode && child.key !== null) {
        name = `$${child.key}`;
        if (seen.has(name)) {
          this.warnOnce(`Two items of a list have the key "${child.key}".`);
          name = String(index);
        }
        seen.add(name);
      } else if (child instanceof VNode && !fixed) {
        this.warnOnce('The items of a list need a key, for example <Badge key={item.id}>.');
      }
      this.visit(child, owner, `${slot}/${name}`, key === '' ? name : `${key}/${name}`, out, depth);
    });
  }

  private convert(value: unknown, type: PropType | undefined, owner: Instance, slot: string, depth: number): unknown {
    if (type?.type === 'ref' && type.ref) return this.convert(value, namedTypes[type.ref], owner, slot, depth);
    if (type?.type === 'node') return this.convertNode(value, owner, slot, depth);
    if (typeof value === 'function') {
      if (type?.type !== 'handler') return null;
      return { $handler: this.registerHandler(`${owner.id}|${slot}`, value as (...args: unknown[]) => unknown) };
    }
    if (value instanceof VNode) return null;
    if (Array.isArray(value)) {
      return value.map((item, index) => {
        const id = isPlainObject(item) && typeof item.id === 'string' ? `$${item.id}` : String(index);
        return this.convert(item, type?.items, owner, `${slot}/${id}`, depth);
      });
    }
    if (isPlainObject(value) && (type?.type === 'object' || type?.type === 'record')) {
      const out: Record<string, unknown> = {};
      for (const [name, field] of Object.entries(value)) {
        if (field === undefined) continue;
        const fieldType = type.type === 'record' ? (type.values as PropType) : type.fields?.[name];
        out[name] = this.convert(field, fieldType, owner, `${slot}.${name}`, depth);
      }
      return out;
    }
    return value;
  }

  private convertNode(value: unknown, owner: Instance, slot: string, depth: number): JSONNode {
    const out: JSONNode[] = [];
    this.visit(value, owner, slot, '0', out, depth);
    return single(out);
  }

  private registerHandler(place: string, handler: (...args: unknown[]) => unknown): string {
    const id = this.handlerIds.get(place) ?? this.newHandlerIds.get(place) ?? `h${this.nextHandler++}`;
    this.newHandlerIds.set(place, id);
    this.newHandlers.set(id, handler);
    return id;
  }

  private countNode(): void {
    if (++this.nodes > limits.nodes) {
      throw new Error(`The panel shows more than ${limits.nodes} components. Show fewer rows and use onLoadMore.`);
    }
  }

  private warnOnce(text: string): void {
    if (this.warned.has(text)) return;
    this.warned.add(text);
    this.warn(text);
  }
}

function single(out: JSONNode[]): JSONNode {
  if (out.length === 0) return null;
  if (out.length === 1) return out[0];
  return { type: Fragment, children: out };
}

// Hooks for authors.

export type SetState<S> = (next: S | ((previous: S) => S)) => void;

export function useReducer<S, A>(reducer: (state: S, action: A) => S, initial: S, init?: (initial: S) => S): [S, (action: A) => void] {
  const renderer = activeRenderer();
  interface Slot {
    state: S;
    reducer: (state: S, action: A) => S;
    dispatch: (action: A) => void;
  }
  const hook = renderer.hook('state', () => {
    const slot: Slot = {
      state: init ? init(initial) : initial,
      reducer,
      dispatch(action) {
        const next = slot.reducer(slot.state, action);
        if (Object.is(next, slot.state)) return;
        slot.state = next;
        renderer.invalidate();
      },
    };
    return { kind: 'state', value: slot };
  });
  const slot = hook.value as Slot;
  slot.reducer = reducer;
  return [slot.state, slot.dispatch];
}

function basicReducer<S>(state: S, action: S | ((previous: S) => S)): S {
  return typeof action === 'function' ? (action as (previous: S) => S)(state) : action;
}

export function useState<S>(initial?: S | (() => S)): [S, SetState<S>] {
  return useReducer(
    basicReducer<S>,
    initial as S,
    typeof initial === 'function' ? () => (initial as () => S)() : undefined,
  );
}

export function useEffect(create: () => (() => void) | void, deps?: readonly unknown[]): void {
  activeRenderer().effect(create, deps);
}

export function useMemo<T>(create: () => T, deps: readonly unknown[]): T {
  const hook = activeRenderer().hook('memo', () => ({ kind: 'memo' }));
  if (!sameDeps(hook.deps, deps)) {
    hook.value = create();
    hook.deps = deps;
  }
  return hook.value as T;
}

export function useCallback<T>(callback: T, deps: readonly unknown[]): T {
  return useMemo(() => callback, deps);
}

export function useRef<T>(initial: T): { current: T } {
  return activeRenderer().hook('ref', () => ({ kind: 'ref', value: { current: initial } })).value as { current: T };
}
