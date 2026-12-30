// The page around the worker of a `components` panel. The code in the worker is
// not trusted: this page passes on only known messages, within limits, and stops
// a worker that does not answer.

import { formatPosition, mapStack, SourceMap, type SourceMapData } from './stack';

interface FrameData {
  code: string;
  map: SourceMapData | null;
  /** Why the code of the panel could not be built. */
  problem: string;
  limits: { bytes: number };
}

const tickTime = 500;
const silentTime = 5000;
const silentTicks = 5;
const maxMessagesPerTick = 2000;
const maxCallsPerTick = 100;
const maxLogsPerTick = 50;
const maxCallBytes = 1 << 20;
const maxTextLength = 8000;
const renderTime = 16;

const data = JSON.parse(document.getElementById('conduit-panel')!.textContent!) as FrameData;

function clip(value: unknown): string {
  const text = String(value ?? '');
  return text.length > maxTextLength ? `${text.slice(0, maxTextLength)}…` : text;
}

function byteLength(text: string): number {
  return text.length * 3 <= data.limits.bytes ? text.length : new TextEncoder().encode(text).length;
}

function run(port: MessagePort, init: Record<string, unknown>): void {
  if (data.problem) {
    port.postMessage({ type: 'error', message: data.problem });
    return;
  }
  const url = URL.createObjectURL(new Blob([data.code], { type: 'text/javascript' }));
  const worker = new Worker(url);
  const map = data.map && new SourceMap(data.map);
  let unanswered = 0;
  let silentSince = 0;
  let messages = 0;
  let callCount = 0;
  let logCount = 0;
  let nextRender: string | null = null;
  let renderTimer = 0;
  let lastRender = -Infinity;
  let stopped = false;

  const stop = () => {
    stopped = true;
    worker.terminate();
    clearInterval(watchdog);
    clearTimeout(renderTimer);
    URL.revokeObjectURL(url);
  };

  const reportError = (message: unknown, stack: unknown) => {
    const mapped = mapStack(clip(stack), (from, line, column) => {
      const position = from === url ? map?.find(line, column) : null;
      return position && !position.file.startsWith('conduit:') ? position : null;
    });
    const text = clip(message);
    port.postMessage({
      type: 'error',
      message: mapped.first ? `${text} (${formatPosition(mapped.first)})` : text,
      ...(mapped.stack && { stack: mapped.stack }),
    });
  };

  const flushRender = () => {
    renderTimer = 0;
    lastRender = performance.now();
    const text = nextRender;
    nextRender = null;
    if (text === null) return;
    if (byteLength(text) > data.limits.bytes) {
      reportError(`The panel is over ${data.limits.bytes >> 20} MB. Show fewer rows and use onLoadMore.`, '');
      return;
    }
    const { version, root } = JSON.parse(text);
    port.postMessage({ type: 'render', version, root });
  };

  const refuse = (id: unknown, code: string, message: string) => {
    worker.postMessage({ type: 'result', id, error: { code, message } });
  };

  const relay = (text: string) => {
    // A new state of the panel replaces the one that still waits.
    if (text.startsWith('{"type":"render"')) {
      nextRender = text;
      renderTimer ||= window.setTimeout(flushRender, Math.max(0, lastRender + renderTime - performance.now()));
      return;
    }
    if (text.length > data.limits.bytes) return;
    const message = JSON.parse(text);
    switch (message?.type) {
      case 'pong':
        unanswered = 0;
        return;
      case 'call': {
        const { id, command, params } = message;
        if (typeof id !== 'number' || typeof command !== 'string') return;
        if (text.length > maxCallBytes) refuse(id, 'too_large', 'The parameters are over 1 MB');
        else if (++callCount > maxCallsPerTick) refuse(id, 'rate_limited', 'Too many calls in a short time');
        else port.postMessage({ type: 'call', id, command, params });
        return;
      }
      case 'log':
        if (++logCount <= maxLogsPerTick) port.postMessage({ type: 'log', level: clip(message.level), text: clip(message.text) });
        return;
      case 'error':
        if (++logCount <= maxLogsPerTick) reportError(message.message, message.stack);
    }
  };

  worker.onmessage = ({ data: text }) => {
    if (stopped) return;
    if (++messages > maxMessagesPerTick) {
      stop();
      reportError('The panel was stopped: it sends too many messages', '');
      port.postMessage({ type: 'unresponsive' });
      return;
    }
    if (typeof text !== 'string') return;
    try {
      relay(text);
    } catch (error) {
      reportError(`The panel sent a message that cannot be read: ${error}`, '');
    }
  };
  worker.onerror = (event) => {
    event.preventDefault();
    if (!stopped) reportError(event.message || 'The code of the panel could not start', event.filename ? `${event.filename}:${event.lineno}:${event.colno}` : '');
  };

  // Time alone would stop a healthy panel after the computer slept. Ticks alone
  // would take long in a frame out of view, where the browser slows timers down.
  const watchdog = window.setInterval(() => {
    messages = callCount = logCount = 0;
    if (unanswered === 0) silentSince = performance.now();
    if (unanswered >= silentTicks && performance.now() - silentSince >= silentTime) {
      stop();
      port.postMessage({ type: 'unresponsive' });
      return;
    }
    unanswered++;
    worker.postMessage({ type: 'ping' });
  }, tickTime);

  port.onmessage = ({ data: message }) => {
    if (stopped) return;
    switch (message?.type) {
      case 'stop':
        stop();
        return;
      case 'result':
      case 'event':
      case 'theme':
      case 'input':
      case 'backend':
        worker.postMessage(message);
    }
  };

  worker.postMessage({ type: 'init', theme: init.theme, input: init.input });
  port.postMessage({ type: 'ready' });
}

const onMessage = (event: MessageEvent) => {
  if (event.source !== window.parent || event.data?.conduit !== 1 || event.data.type !== 'init' || !event.ports[0]) return;
  window.removeEventListener('message', onMessage);
  run(event.ports[0], event.data);
};
window.addEventListener('message', onMessage);
