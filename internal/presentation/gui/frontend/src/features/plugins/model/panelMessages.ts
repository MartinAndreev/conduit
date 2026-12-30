import type { HostTheme } from '@/shared/lib/hostTheme';

/** What a renderer has to show. `content` is an ArrayBuffer when `encoding` is `binary`. */
export interface PanelInput {
  source: 'project' | 'attachment';
  path: string;
  name: string;
  size: number;
  encoding: 'utf8' | 'binary';
  content: string | ArrayBuffer;
}

export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface PanelProblem {
  message: string;
  /** Has the file and the line. */
  stack?: string;
}

export type CallId = string | number;

export type FrameMessage =
  | { type: 'ready' }
  | { type: 'render'; root: unknown }
  | { type: 'call'; id: CallId; command: string; params: Record<string, unknown> }
  | { type: 'log'; level: LogLevel; text: string }
  | { type: 'error'; problem: PanelProblem }
  | { type: 'unresponsive' }
  | { type: 'resize'; height: number };

export type HostMessage =
  | { type: 'result'; id: CallId; result: unknown }
  | { type: 'result'; id: CallId; error: { code: string; message: string } }
  | { type: 'event'; handler: string; args: unknown[] }
  | { type: 'theme'; theme: HostTheme }
  | { type: 'input'; input: PanelInput }
  | { type: 'backend'; name: string; data: unknown }
  | { type: 'stop' };

export interface InitMessage {
  conduit: 1;
  type: 'init';
  theme: HostTheme;
  locale: string;
  panel: { id: string; title: string };
  input?: PanelInput;
}

export const MAX_TEXT = 4000;

const cutText = (value: unknown) => {
  const text = typeof value === 'string' ? value : String(value ?? '');
  return text.length > MAX_TEXT ? `${text.slice(0, MAX_TEXT)}…` : text;
};

const LEVELS: Record<string, LogLevel> = {
  debug: 'debug',
  log: 'info',
  info: 'info',
  warn: 'warn',
  warning: 'warn',
  error: 'error',
};

/** Reads a message from the frame. Nothing in it can be trusted. Null means that it is not a known message. */
export function readFrameMessage(data: unknown): FrameMessage | null {
  if (typeof data !== 'object' || data === null) return null;
  const message = data as Record<string, unknown>;
  switch (message.type) {
    case 'ready':
      return { type: 'ready' };
    case 'unresponsive':
      return { type: 'unresponsive' };
    case 'render':
      return { type: 'render', root: message.root };
    case 'log':
      return { type: 'log', level: LEVELS[String(message.level)] ?? 'info', text: cutText(message.text) };
    case 'error':
      return {
        type: 'error',
        problem: { message: cutText(message.message), stack: message.stack ? cutText(message.stack) : undefined },
      };
    case 'resize':
      return typeof message.height === 'number' && Number.isFinite(message.height)
        ? { type: 'resize', height: message.height }
        : null;
    case 'call': {
      const { id, command, params } = message;
      if ((typeof id !== 'string' && typeof id !== 'number') || typeof command !== 'string') return null;
      const isObject = typeof params === 'object' && params !== null && !Array.isArray(params);
      return { type: 'call', id, command, params: isObject ? (params as Record<string, unknown>) : {} };
    }
    default:
      return null;
  }
}

/** Lets `burst` things through at once, and then `perSecond`. */
export function createRateLimit(burst: number, perSecond: number, now: () => number = () => performance.now()) {
  let tokens = burst;
  let last = now();
  return () => {
    const at = now();
    tokens = Math.min(burst, tokens + ((at - last) / 1000) * perSecond);
    last = at;
    if (tokens < 1) return false;
    tokens -= 1;
    return true;
  };
}
