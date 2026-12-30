declare module '@conduit/plugin' {
  /** What a component shows. */
  export type Node = Element | string | number | bigint | boolean | null | undefined | readonly Node[];

  export interface Element {
    readonly type: unknown;
    readonly key: string | null;
  }

  export type Component<P = {}> = (props: P) => Node;

  /** Tells Conduit which component is the panel. Call it once. */
  export function definePanel<C extends () => Node>(panel: C): C;

  export type SetState<S> = (next: S | ((previous: S) => S)) => void;

  export function useState<S>(initial: S | (() => S)): [S, SetState<S>];
  export function useState<S = undefined>(): [S | undefined, SetState<S | undefined>];
  export function useReducer<S, A>(reducer: (state: S, action: A) => S, initial: S, init?: (initial: S) => S): [S, (action: A) => void];
  /** Runs after the panel is shown. The function it returns runs before the next time and when the component goes away. */
  export function useEffect(effect: () => void | (() => void), deps?: readonly unknown[]): void;
  export function useMemo<T>(create: () => T, deps: readonly unknown[]): T;
  export function useCallback<T>(callback: T, deps: readonly unknown[]): T;
  export function useRef<T>(initial: T): { current: T };
  export function useTheme(): Theme;
  /** What Conduit opened the panel with, or null. */
  export function useInput<T = unknown>(): T | null;
  /** Hears what the process of the plugin sends with `conduit.panel.send`. See `conduit plugin docs events`. */
  export function useBackendEvent<T = unknown>(name: string, listener: (data: T) => void): void;

  export interface Theme {
    colorScheme: 'light' | 'dark';
    /** CSS variables, for example `--background`. */
    vars: Record<string, string>;
  }

  export interface ConfirmOptions {
    title: string;
    text?: string;
    confirmLabel?: string;
    danger?: boolean;
  }

  /** The error of a host call. `code` is stable, for example `permission_denied`. */
  export class HostError extends Error {
    readonly code: string;
  }

  export interface Host {
    files: {
      /** Reads a file of the project. The path is relative. Needs the permission `files.read`. */
      read(path: string, options?: { encoding?: 'utf8' | 'base64' }): Promise<{ content: string; size: number }>;
    };
    backend: {
      /** Calls a method from `backend.methods` of the manifest. */
      call<T = unknown>(method: string, params?: unknown, options?: { signal?: AbortSignal }): Promise<T>;
    };
    /** Small JSON values that the plugin keeps between sessions. */
    storage: {
      get<T = unknown>(key: string): Promise<T | null>;
      /** null deletes the key. */
      set(key: string, value: unknown): Promise<void>;
    };
    clipboard: {
      /** Needs the permission `clipboard.write`. */
      write(text: string): Promise<void>;
    };
    chat: {
      /** Puts text in the message box. It never sends. Needs the permission `chat.compose`. */
      compose(text: string): Promise<void>;
    };
    /** Opens an http or https address in the browser, after the user agrees. */
    openExternal(url: string): Promise<void>;
    toast(message: string | { text: string; tone?: string }): Promise<void>;
    confirm(options: ConfirmOptions): Promise<boolean>;
  }

  export const host: Host;

  export type TableSort = NonNullable<TableProps['sort']>;

  /** A cell of a `Table`, by the ids of its row and column. */
  export interface TableCell {
    row: string;
    column: string;
  }

  /** `value` is the new text of the cell, null for NULL. */
  export interface TableEdit extends TableCell {
    value: string | null;
    /** What the user saw when the edit began. When the cell has something else by now, somebody else changed it. */
    old: string | null;
  }

  /** Places in the text of a `CodeEditor`. They are equal for a cursor without a selection. */
  export interface CodeSelection {
    from: number;
    to: number;
  }

  export interface CodeRun extends CodeSelection {
    text: string;
  }

  // <components>
}

declare module '@conduit/plugin/jsx-runtime' {
  import type { Element, Node } from '@conduit/plugin';

  export function jsx(type: unknown, props: unknown, key?: unknown): Element;
  export function jsxs(type: unknown, props: unknown, key?: unknown): Element;
  export const Fragment: (props: { children?: Node }) => Node;

  export namespace JSX {
    type ElementType = (props: any) => Node;
    type Element = import('@conduit/plugin').Element;
    interface ElementChildrenAttribute {
      children: {};
    }
    interface IntrinsicAttributes {
      key?: string | number;
    }
    interface IntrinsicElements {}
  }
}

declare module '@conduit/plugin/html' {
  import type { Host, Theme } from '@conduit/plugin';

  export { HostError } from '@conduit/plugin';

  /** The content that a renderer shows. */
  export interface RendererInput {
    source: 'project' | 'attachment';
    path?: string;
    name: string;
    size: number;
    encoding: string;
    /** Bytes when the renderer has `binary` in the manifest, otherwise text. */
    content: string | ArrayBuffer;
  }

  export interface Conduit extends Host {
    /** The language of the interface, for example `en`. */
    readonly locale: string;
    readonly panel: { id: string; title: string };
    readonly theme: Theme;
    readonly input: RendererInput | null;
    /** The theme is also set on the page as CSS variables. The result stops listening. */
    onTheme(listener: (theme: Theme) => void): () => void;
    onInput(listener: (input: RendererInput | null) => void): () => void;
    /** Hears what the process of the plugin sends with `conduit.panel.send`. The result stops listening. */
    onBackendEvent<T = unknown>(name: string, listener: (data: T) => void): () => void;
    /** Asks for a height in pixels when the page is shown inside a chat. */
    resize(height: number): void;
    log(text: string, level?: 'debug' | 'info' | 'warn' | 'error'): void;
  }

  /** Waits for Conduit. Every call returns the same object. */
  export function connect(): Promise<Conduit>;
}
