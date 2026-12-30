// `@conduit/plugin/html`, for the pages of a plugin.

import { Calls, createHost, HostError } from './host';
import { bootKey, type Boot } from './html-shared';
import type { Theme } from './panel';

export { HostError };

type Listener<T> = (value: T) => void;

function applyTheme(theme: Theme): void {
  const { style } = document.documentElement;
  style.colorScheme = theme.colorScheme;
  for (const [name, value] of Object.entries(theme.vars ?? {})) {
    if (name.startsWith('--')) style.setProperty(name, value);
  }
}

async function open() {
  const { port, init } = await ((window as unknown as Record<symbol, Promise<Boot>>)[bootKey]);
  const calls = new Calls((id, command, params) => port.postMessage({ type: 'call', id, command, params }));
  const themeListeners = new Set<Listener<Theme>>();
  const inputListeners = new Set<Listener<unknown>>();
  const backendListeners = new Map<string, Set<Listener<unknown>>>();
  let theme = init.theme as Theme;
  let input = (init.input ?? null) as unknown;
  const listen = <T>(listeners: Set<Listener<T>>, listener: Listener<T>) => {
    listeners.add(listener);
    return () => void listeners.delete(listener);
  };

  port.onmessage = ({ data: message }) => {
    switch (message?.type) {
      case 'result':
        calls.settle(message);
        return;
      case 'theme':
        theme = message.theme;
        applyTheme(theme);
        themeListeners.forEach((listener) => listener(theme));
        return;
      case 'input':
        input = message.input ?? null;
        inputListeners.forEach((listener) => listener(input));
        return;
      case 'backend':
        backendListeners.get(message.name)?.forEach((listener) => listener(message.data));
    }
  };
  if (theme) applyTheme(theme);
  port.postMessage({ type: 'ready' });

  return {
    ...createHost(calls.call),
    locale: String(init.locale ?? 'en'),
    panel: init.panel as { id: string; title: string },
    get theme() {
      return theme;
    },
    get input() {
      return input;
    },
    onTheme: (listener: Listener<Theme>) => listen(themeListeners, listener),
    onInput: (listener: Listener<unknown>) => listen(inputListeners, listener),
    onBackendEvent: (name: string, listener: Listener<unknown>) => {
      const listeners = backendListeners.get(name) ?? new Set();
      backendListeners.set(name, listeners);
      return listen(listeners, listener);
    },
    resize: (height: number) => port.postMessage({ type: 'resize', height }),
    log: (text: string, level = 'info') => port.postMessage({ type: 'log', level, text: String(text) }),
  };
}

let connection: ReturnType<typeof open> | undefined;

/** Waits for Conduit and returns its commands. Every call returns the same object. */
export function connect() {
  return (connection ??= open());
}
