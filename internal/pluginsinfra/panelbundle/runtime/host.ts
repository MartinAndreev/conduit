// The commands that panels of both kinds call in Conduit.

export type Call = (command: string, params: unknown) => Promise<unknown>;

export class HostError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = 'HostError';
  }
}

/** Matches the answers of Conduit with the calls that wait for them. */
export class Calls {
  private nextId = 1;
  private waiting = new Map<number, { resolve: (value: unknown) => void; reject: (error: unknown) => void }>();

  constructor(private readonly send: (id: number, command: string, params: unknown) => void) {}

  readonly call: Call = (command, params) =>
    new Promise((resolve, reject) => {
      const id = this.nextId++;
      this.waiting.set(id, { resolve, reject });
      try {
        this.send(id, command, params);
      } catch (error) {
        this.waiting.delete(id);
        reject(error);
      }
    });

  settle(message: { id?: unknown; result?: unknown; error?: { code?: unknown; message?: unknown } }): void {
    const waiter = this.waiting.get(message.id as number);
    if (!waiter) return;
    this.waiting.delete(message.id as number);
    if (message.error) {
      waiter.reject(new HostError(String(message.error.code ?? 'error'), String(message.error.message ?? 'The command failed')));
    } else {
      waiter.resolve(message.result);
    }
  }
}

export interface ConfirmOptions {
  title: string;
  text?: string;
  confirmLabel?: string;
  danger?: boolean;
}

export function createHost(call: Call) {
  let nextCall = 1;
  return {
    files: {
      read: (path: string, options?: { encoding?: 'utf8' | 'base64' }) =>
        call('files.read', { path, encoding: options?.encoding ?? 'utf8' }),
    },
    backend: {
      async call(method: string, params?: unknown, options?: { signal?: AbortSignal }) {
        const signal = options?.signal;
        if (!signal) return call('backend.call', { method, params: params ?? null });
        if (signal.aborted) throw new HostError('cancelled', `The call to ${method} was stopped`);
        const callId = `c${nextCall++}`;
        const answer = call('backend.call', { method, params: params ?? null, call_id: callId });
        let onAbort = () => {};
        const aborted = new Promise<never>((_, reject) => {
          onAbort = () => {
            call('backend.cancel', { call_id: callId }).catch(() => {});
            reject(new HostError('cancelled', `The call to ${method} was stopped`));
          };
          signal.addEventListener('abort', onAbort, { once: true });
        });
        answer.catch(() => {});
        try {
          return await Promise.race([answer, aborted]);
        } finally {
          signal.removeEventListener('abort', onAbort);
        }
      },
    },
    storage: {
      async get(key: string) {
        const answer = (await call('storage.get', { key })) as { value?: unknown } | null;
        return answer?.value ?? null;
      },
      async set(key: string, value: unknown) {
        await call('storage.set', { key, value: value ?? null });
      },
    },
    clipboard: {
      async write(text: string) {
        await call('clipboard.write', { text });
      },
    },
    chat: {
      async compose(text: string) {
        await call('chat.compose', { text });
      },
    },
    async openExternal(url: string) {
      await call('openExternal', { url });
    },
    async toast(message: string | { text: string; tone?: string }) {
      await call('ui.toast', typeof message === 'string' ? { tone: 'default', text: message } : { tone: message.tone ?? 'default', text: message.text });
    },
    async confirm(options: ConfirmOptions) {
      const answer = (await call('ui.confirm', {
        title: options.title,
        text: options.text ?? '',
        confirm_label: options.confirmLabel ?? '',
        danger: options.danger ?? false,
      })) as { ok?: unknown } | null;
      return answer?.ok === true;
    },
  };
}
