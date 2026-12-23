import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DaemonEventStream } from './ws';
import type { WSConnectionState } from './types';

class FakeWebSocket {
  static instances: FakeWebSocket[] = [];
  url: string;
  onopen: (() => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  onclose: (() => void) | null = null;
  closed = false;

  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
  }

  emitOpen() {
    this.onopen?.();
  }

  emitJSON(payload: unknown) {
    this.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent);
  }

  emitClose() {
    this.onclose?.();
  }

  close() {
    this.closed = true;
  }
}

describe('DaemonEventStream WS reconnect & cursor resume', () => {
  beforeEach(() => {
    FakeWebSocket.instances = [];
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('connects with ticket, tracks cursor, reconnects with after+instance_id, and handles resync_required', async () => {
    let ticketSeq = 0;
    const states: WSConnectionState[] = [];
    const events: string[] = [];
    const resyncs: string[] = [];

    const stream = new DaemonEventStream(
      {
        baseURL: 'http://127.0.0.1:4242',
        issueTicket: async () => ({ ticket: `tkt_${++ticketSeq}` }),
        WebSocketImpl: FakeWebSocket as unknown as typeof WebSocket,
        initialBackoffMs: 100,
      },
      {
        onStateChange: (s) => states.push(s),
        onEvent: (env) => events.push(env.kind),
        onResyncRequired: (reason) => resyncs.push(reason),
      },
    );

    stream.start();
    await vi.waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));

    const first = FakeWebSocket.instances[0];
    expect(first.url).toBe('ws://127.0.0.1:4242/api/v1/events?ticket=tkt_1');
    first.emitOpen();
    expect(states).toContain('connected');

    first.emitJSON({
      cursor: 0,
      instance_id: 'daemon_inst_1',
      event_id: 'ctl_1',
      kind: 'stream.hello',
      occurred_at: new Date().toISOString(),
      payload_version: 1,
      payload: { head_cursor: 10 },
    });
    first.emitJSON({
      cursor: 11,
      instance_id: 'daemon_inst_1',
      event_id: 'evt_11',
      kind: 'chat.message_created',
      occurred_at: new Date().toISOString(),
      payload_version: 1,
      payload: {},
    });
    expect(events).toEqual(['chat.message_created']);
    expect(stream.cursor).toBe(11);

    // Drop connection -> automatic reconnect with fresh ticket + after=11 + instance_id
    first.emitClose();
    await vi.advanceTimersByTimeAsync(120);
    await vi.waitFor(() => expect(FakeWebSocket.instances.length).toBe(2));

    const second = FakeWebSocket.instances[1];
    expect(second.url).toContain('ticket=tkt_2');
    expect(second.url).toContain('after=11');
    expect(second.url).toContain('instance_id=daemon_inst_1');

    // Server signals resync_required (e.g. daemon restarted with new instance)
    second.emitJSON({
      cursor: 0,
      instance_id: 'daemon_inst_2',
      event_id: 'ctl_2',
      kind: 'stream.resync_required',
      occurred_at: new Date().toISOString(),
      payload_version: 1,
      payload: { head_cursor: 2, reason: 'instance_changed' },
    });
    expect(resyncs).toEqual(['instance_changed']);
    expect(stream.currentInstanceId).toBe('daemon_inst_2');

    stream.stop();
    expect(states[states.length - 1]).toBe('disconnected');
  });
});
