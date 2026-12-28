import type { DaemonEnvelope, WSConnectionState } from './types';

export interface EventStreamCallbacks {
  onStateChange: (state: WSConnectionState) => void;
  onEvent: (env: DaemonEnvelope) => void;
  onResyncRequired: (reason: string) => void;
}

export interface EventStreamOptions {
  baseURL: string;
  issueTicket: () => Promise<{ ticket: string }>;
  WebSocketImpl?: typeof WebSocket;
  initialBackoffMs?: number;
  maxBackoffMs?: number;
}

/**
 * Reconnecting cursor-tracked WebSocket client for Conduit's /api/v1/events.
 * Authenticates via single-use /api/v1/ws-tickets, resumes from lastCursor +
 * instanceId on drop, and triggers full HTTP snapshot resync on stream.resync_required.
 */
export class DaemonEventStream {
  private readonly opts: EventStreamOptions;
  private readonly cb: EventStreamCallbacks;
  private socket: WebSocket | null = null;
  private closed = false;
  private attempt = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private lastCursor = 0;
  private instanceId = '';

  constructor(opts: EventStreamOptions, cb: EventStreamCallbacks) {
    this.opts = opts;
    this.cb = cb;
  }

  get cursor(): number {
    return this.lastCursor;
  }

  get currentInstanceId(): string {
    return this.instanceId;
  }

  start(): void {
    this.closed = false;
    void this.connect();
  }

  stop(): void {
    this.closed = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.socket) {
      this.socket.onclose = null;
      this.socket.onerror = null;
      this.socket.onmessage = null;
      this.socket.onopen = null;
      try {
        this.socket.close(1000, 'client_stop');
      } catch {
        // ignore close errors
      }
      this.socket = null;
    }
    this.cb.onStateChange('disconnected');
  }

  private async connect(): Promise<void> {
    if (this.closed) return;
    this.cb.onStateChange(this.attempt === 0 ? 'connecting' : 'reconnecting');

    let ticket = '';
    try {
      const issued = await this.opts.issueTicket();
      ticket = issued.ticket;
    } catch {
      this.scheduleReconnect();
      return;
    }
    if (this.closed) return;

    const wsBase = this.resolveWSBase(this.opts.baseURL);
    const params = new URLSearchParams({ ticket });
    if (this.lastCursor > 0) {
      params.set('after', String(this.lastCursor));
    }
    if (this.instanceId) {
      params.set('instance_id', this.instanceId);
    }
    const url = `${wsBase}/api/v1/events?${params.toString()}`;
    const WS = this.opts.WebSocketImpl ?? WebSocket;

    try {
      const ws = new WS(url);
      this.socket = ws;

      ws.onopen = () => {
        this.attempt = 0;
        this.cb.onStateChange('connected');
      };

      ws.onmessage = (ev: MessageEvent) => {
        if (typeof ev.data !== 'string') return;
        let env: DaemonEnvelope;
        try {
          env = JSON.parse(ev.data) as DaemonEnvelope;
        } catch {
          return;
        }
        if (env.instance_id) {
          this.instanceId = env.instance_id;
        }
        if (typeof env.cursor === 'number' && env.cursor > this.lastCursor) {
          this.lastCursor = env.cursor;
        }
        if (env.kind === 'stream.hello') {
          const head = Number(env.payload?.head_cursor ?? 0);
          if (this.lastCursor === 0 && head > 0) {
            this.lastCursor = head;
          }
          return;
        }
        if (env.kind === 'stream.replay_end') {
          return;
        }
        if (env.kind === 'stream.resync_required') {
          const head = Number(env.payload?.head_cursor ?? 0);
          if (head >= 0) {
            this.lastCursor = head;
          }
          this.cb.onResyncRequired(String(env.payload?.reason ?? 'resync_required'));
          return;
        }
        this.cb.onEvent(env);
      };

      ws.onerror = () => {
        // onclose will drive reconnect
      };

      ws.onclose = () => {
        this.socket = null;
        if (!this.closed) {
          this.scheduleReconnect();
        }
      };
    } catch {
      this.scheduleReconnect();
    }
  }

  private scheduleReconnect(): void {
    if (this.closed) return;
    this.attempt += 1;
    this.cb.onStateChange('reconnecting');
    const base = this.opts.initialBackoffMs ?? 400;
    const max = this.opts.maxBackoffMs ?? 8000;
    const delay = Math.min(max, base * Math.pow(2, Math.min(this.attempt - 1, 5)));
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      void this.connect();
    }, delay);
  }

  private resolveWSBase(baseURL: string): string {
    const clean = baseURL.replace(/\/+$/, '');
    if (clean.startsWith('https://')) return clean.replace(/^https:\/\//, 'wss://');
    if (clean.startsWith('http://')) return clean.replace(/^http:\/\//, 'ws://');
    if (typeof window !== 'undefined' && window.location) {
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      return `${proto}//${window.location.host}${clean}`;
    }
    return `ws://127.0.0.1:0${clean}`;
  }
}
