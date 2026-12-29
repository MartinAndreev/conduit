// Elements, as the automatic JSX transform creates them.

export type Props = Record<string, unknown>;
export type ComponentFunction = (props: Props) => unknown;

export class VNode {
  constructor(
    readonly type: string | ComponentFunction,
    readonly key: string | null,
    readonly props: Props,
    /** The children were written one by one, so they need no keys. */
    readonly fixed: boolean,
  ) {}
}

export const Fragment = 'Fragment';

function create(type: string | ComponentFunction, props: Props | null, key: unknown, fixed: boolean): VNode {
  return new VNode(type, key === undefined || key === null ? null : String(key), props ?? {}, fixed);
}

export function jsx(type: string | ComponentFunction, props: Props | null, key?: unknown): VNode {
  return create(type, props, key, false);
}

export function jsxs(type: string | ComponentFunction, props: Props | null, key?: unknown): VNode {
  return create(type, props, key, true);
}
