// Runs in the worker, around the code of the plugin. Messages to the frame are
// text, so a panel can only send plain data and the frame sees its size.

import { connect, log, receive, reportError, type FromFrame } from './panel';

interface WorkerScope {
  postMessage(message: string): void;
  addEventListener(type: string, listener: (event: any) => void): void;
}

// WebKit gives all workers without an origin the same caches, so plugins could
// share data there. A new worker would get them back. `caches` itself is a
// property of a prototype, where it could still be read.
for (const name of ['caches', 'Worker']) {
  for (let owner: object | null = globalThis; owner; owner = Object.getPrototypeOf(owner)) {
    if (owner !== globalThis && !Object.hasOwn(owner, name)) continue;
    Object.defineProperty(owner, name, { value: undefined, configurable: false, writable: false });
  }
}

const scope = globalThis as unknown as WorkerScope;
const post = scope.postMessage.bind(globalThis);

function show(value: unknown): string {
  if (typeof value === 'string') return value;
  if (value instanceof Error) return value.stack?.includes(value.message) ? value.stack : `${value.name}: ${value.message}`;
  try {
    return JSON.stringify(value) ?? String(value);
  } catch {
    return String(value);
  }
}

connect((message) => post(JSON.stringify(message)));

for (const level of ['debug', 'log', 'info', 'warn', 'error'] as const) {
  const original = console[level].bind(console);
  console[level] = (...args: unknown[]) => {
    original(...args);
    log(level === 'log' ? 'info' : level, args.map(show).join(' '));
  };
}

scope.addEventListener('error', (event) => {
  event.preventDefault();
  reportError(event.error ?? event.message);
});
scope.addEventListener('unhandledrejection', (event) => {
  event.preventDefault();
  reportError(event.reason);
});

let waiting: FromFrame[] | null = [];

scope.addEventListener('message', ({ data }) => {
  if (data.type === 'ping') post('{"type":"pong"}');
  else if (waiting) waiting.push(data);
  else receive(data);
});

/** Called after the code of the plugin ran. */
export function start(): void {
  const messages = waiting ?? [];
  waiting = null;
  messages.forEach(receive);
}
