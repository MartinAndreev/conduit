// The state of one panel: its component, its theme and its input, and the
// messages between it and the frame.

import { Calls, createHost } from './host';
import type { ComponentFunction } from './jsx';
import { activeRenderer, Renderer, useEffect, useRef } from './render';

export type ToFrame =
  | { type: 'render'; version: number; root: unknown }
  | { type: 'call'; id: number; command: string; params: unknown }
  | { type: 'log'; level: string; text: string }
  | { type: 'error'; message: string; stack?: string };

export interface Theme {
  colorScheme: string;
  vars: Record<string, string>;
}

const frameTime = 16;

let component: ComponentFunction | null = null;
let post: (message: ToFrame) => void = () => {};
let renderer: Renderer | null = null;
let theme: Theme = { colorScheme: 'dark', vars: {} };
let input: unknown = null;
let timer: ReturnType<typeof setTimeout> | null = null;
let lastRender = -Infinity;
let lastRoot = '';
let version = 0;

const calls = new Calls((id, command, params) => post({ type: 'call', id, command, params }));

export const host = createHost(calls.call);

export function definePanel<T>(panel: T): T {
  if (typeof panel !== 'function') throw new Error('definePanel needs a component, for example definePanel(App)');
  component = panel as unknown as ComponentFunction;
  return panel;
}

export function useTheme(): Theme {
  activeRenderer();
  return theme;
}

export function useInput<T>(): T | null {
  activeRenderer();
  return input as T | null;
}

const backendListeners = new Map<string, Set<(data: unknown) => void>>();

/** Hears what the process of the plugin sends with conduit.panel.send. */
export function useBackendEvent(name: string, listener: (data: unknown) => void): void {
  const latest = useRef(listener);
  latest.current = listener;
  useEffect(() => {
    const listeners = backendListeners.get(name) ?? new Set();
    backendListeners.set(name, listeners);
    const hear = (data: unknown) => latest.current(data);
    listeners.add(hear);
    return () => void listeners.delete(hear);
  }, [name]);
}

function tell(run: () => unknown): void {
  try {
    const result = run();
    if (result instanceof Promise) result.catch(reportError);
  } catch (error) {
    reportError(error);
  }
}

export function log(level: string, text: string): void {
  post({ type: 'log', level, text });
}

export function reportError(error: unknown): void {
  if (error instanceof Error) {
    post({ type: 'error', message: error.name === 'Error' ? error.message : `${error.name}: ${error.message}`, stack: error.stack });
  } else {
    post({ type: 'error', message: String(error) });
  }
}

function schedule(): void {
  if (timer !== null || !renderer) return;
  timer = setTimeout(update, Math.max(0, lastRender + frameTime - performance.now()));
}

function update(): void {
  timer = null;
  if (!renderer) return;
  lastRender = performance.now();
  try {
    const root = renderer.render();
    const text = JSON.stringify(root);
    if (text !== lastRoot) {
      post({ type: 'render', version: ++version, root });
      lastRoot = text;
    }
  } catch (error) {
    reportError(error);
    return;
  }
  renderer.runEffects();
}

export interface FromFrame {
  type: string;
  [field: string]: unknown;
}

export function connect(send: (message: ToFrame) => void): void {
  post = send;
}

/** Handles a message from the frame. The first one is "init". */
export function receive(message: FromFrame): void {
  switch (message.type) {
    case 'init':
      theme = (message.theme as Theme) ?? theme;
      input = message.input ?? null;
      if (!component) {
        reportError(new Error('The panel does not call definePanel(App)'));
        return;
      }
      renderer = new Renderer(component, schedule, (text) => log('warn', text), reportError);
      update();
      return;
    case 'theme':
      theme = (message.theme as Theme) ?? theme;
      schedule();
      return;
    case 'input':
      input = message.input ?? null;
      schedule();
      return;
    case 'result':
      calls.settle(message as Parameters<typeof calls.settle>[0]);
      return;
    case 'event': {
      const handler = renderer?.handler(String(message.handler));
      if (handler) tell(() => handler(...(Array.isArray(message.args) ? message.args : [])));
      return;
    }
    case 'backend':
      for (const listener of [...(backendListeners.get(String(message.name)) ?? [])]) tell(() => listener(message.data));
  }
}
