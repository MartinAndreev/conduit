// Conduit puts this at the start of every html page of a plugin. It keeps the
// first message of the app until the page calls connect, and reports errors.

import { bootKey, type Boot } from './html-shared';
import { formatPosition, mapStack, SourceMap } from './stack';

interface Failure {
  error: unknown;
  message: string;
}

const maxEarlyFailures = 20;
const maxStackLength = 8000;
const pageRoot = /^(.*\/plugin-panels\/[^/]+\/)/.exec(location.href)?.[1] ?? location.href;
const maps = new Map<string, Promise<SourceMap | null>>();

let port: MessagePort | null = null;
let resolveBoot!: (boot: Boot) => void;
const early: Failure[] = [];

Object.defineProperty(window, bootKey, { value: new Promise<Boot>((resolve) => (resolveBoot = resolve)) });

/** TypeScript files are served as JavaScript with their source map inside. */
async function loadMap(url: string): Promise<SourceMap | null> {
  try {
    const text = await (await fetch(url)).text();
    const encoded = /\/\/# sourceMappingURL=data:application\/json;base64,([A-Za-z0-9+/=]+)\s*$/.exec(text);
    return encoded && new SourceMap(JSON.parse(atob(encoded[1])));
  } catch {
    return null;
  }
}

async function report({ error, message }: Failure): Promise<void> {
  const text = error instanceof Error ? error.message : String(error ?? message);
  const stack = error instanceof Error ? String(error.stack ?? '').slice(0, maxStackLength) : '';
  const loaded = new Map<string, SourceMap | null>();
  for (const [url] of stack.matchAll(/[a-z][a-z0-9+.-]*:\/\/[^\s():]*(?::\d+)?\/[^\s():]*\.ts(?=:)/gi)) {
    if (!url.startsWith(pageRoot)) continue;
    if (!maps.has(url)) maps.set(url, loadMap(url));
    loaded.set(url, await maps.get(url)!);
  }
  const mapped = mapStack(stack, (url, line, column) => {
    const file = url.startsWith(pageRoot) ? url.slice(pageRoot.length) : '';
    if (!file || file.startsWith('_conduit/')) return null;
    const position = loaded.get(url)?.find(line, column);
    return { file, line: position?.line ?? line, column: position?.column ?? column };
  });
  port?.postMessage({
    type: 'error',
    message: mapped.first ? `${text} (${formatPosition(mapped.first)})` : text,
    ...(mapped.stack && { stack: mapped.stack }),
  });
}

function fail(failure: Failure): void {
  if (port) void report(failure);
  else if (early.length < maxEarlyFailures) early.push(failure);
}

window.addEventListener('error', ({ error, message }) => fail({ error, message }));
window.addEventListener('unhandledrejection', ({ reason }) => fail({ error: reason, message: 'error' }));

const onMessage = (event: MessageEvent) => {
  if (event.source !== window.parent || event.data?.conduit !== 1 || event.data.type !== 'init' || !event.ports[0]) return;
  window.removeEventListener('message', onMessage);
  port = event.ports[0];
  resolveBoot({ port, init: event.data });
  for (const failure of early.splice(0)) void report(failure);
};
window.addEventListener('message', onMessage);
