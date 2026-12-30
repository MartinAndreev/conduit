import { afterEach, describe, expect, it, vi } from 'vitest';
import { DaemonAPIError } from '@/shared/api/http';
import { PANEL_LIMITS } from '../model/panelTree';
import { createPanelCommands } from './panelCommands';
import { PanelConnection, type PanelConnectionOptions } from './panelConnection';
import { PanelLog } from './panelLog';

const pushToast = vi.hoisted(() => vi.fn());
vi.mock('@/shared/ui/toast', () => ({ pushToast }));

const theme = { colorScheme: 'dark' as const, vars: {} };
const open: PanelConnection[] = [];
afterEach(() => open.splice(0).forEach((connection) => connection.close()));

function start(options: Partial<PanelConnectionOptions> = {}, input?: Parameters<PanelConnection['sendInput']>[0]) {
  const handlers = {
    onReady: vi.fn(),
    onRender: vi.fn(),
    onTooBig: vi.fn(),
    onProblem: vi.fn(),
    onUnresponsive: vi.fn(),
    onFlood: vi.fn(),
    onResize: vi.fn(),
  };
  const log = new PanelLog();
  const connection = new PanelConnection({ kind: 'components', log, runCommand: async () => null, ...handlers, ...options });
  open.push(connection);
  const postMessage = vi.fn();
  connection.connect({ postMessage } as unknown as Window, { theme, locale: 'en', panel: { id: 'p', title: 'P' }, input });
  const [init, origin, transfer] = postMessage.mock.calls[0] as [Record<string, unknown>, string, [MessagePort, ...Transferable[]]];
  const received: Array<Record<string, unknown>> = [];
  transfer[0].onmessage = (event) => received.push(event.data as Record<string, unknown>);
  return { connection, postMessage, init, origin, transfer, port: transfer[0], received, log, ...handlers };
}

describe('PanelConnection', () => {
  it('gives the frame one port, and only once', () => {
    const { connection, postMessage, init, origin, transfer } = start();
    expect(init).toMatchObject({ conduit: 1, type: 'init', locale: 'en', panel: { id: 'p', title: 'P' } });
    expect(origin).toBe('*');
    expect(transfer).toHaveLength(1);
    connection.connect({ postMessage } as unknown as Window, { theme, locale: 'en', panel: { id: 'p', title: 'P' } });
    expect(postMessage).toHaveBeenCalledTimes(1);
  });

  it('moves a copy of the bytes, so that they can be sent again', () => {
    const content = new Uint8Array([1, 2, 3]).buffer;
    const { init, transfer } = start({}, { source: 'project', path: 'a.stl', name: 'a.stl', size: 3, encoding: 'binary', content });
    const sent = (init.input as { content: ArrayBuffer }).content;
    expect(sent).not.toBe(content);
    expect(transfer[1]).toBe(sent);
    expect(content.byteLength).toBe(3);
  });

  it('answers calls, and tells the plugin only about errors that are meant for it', async () => {
    const runCommand = vi.fn(async (command: string) => {
      if (command === 'denied') throw new DaemonAPIError(403, 'permission_denied', 'Not allowed');
      if (command === 'broken') throw new Error('secret detail');
      return { rows: 1 };
    });
    const { port, received, log } = start({ runCommand });
    for (const [id, command] of ['works', 'denied', 'broken'].entries()) port.postMessage({ type: 'call', id, command, params: {} });
    await vi.waitFor(() => expect(received).toHaveLength(3));
    expect(received).toEqual(
      expect.arrayContaining([
        { type: 'result', id: 0, result: { rows: 1 } },
        { type: 'result', id: 1, error: { code: 'permission_denied', message: 'Not allowed' } },
        { type: 'result', id: 2, error: { code: 'failed', message: 'The command failed.' } },
      ]),
    );
    expect(log.snapshot().at(-1)?.text).toContain('secret detail');
  });

  it('ignores messages that are too big, unknown or not for this kind of panel', async () => {
    const { port, onRender, onTooBig, onResize, onReady, log } = start();
    port.postMessage({ type: 'render', version: 1, root: 'x'.repeat(PANEL_LIMITS.bytes) });
    port.postMessage({ type: 'eval', code: '1' });
    port.postMessage('text');
    port.postMessage({ type: 'resize', height: 10 });
    port.postMessage({ type: 'ready' });
    await vi.waitFor(() => expect(onReady).toHaveBeenCalled());
    expect(onRender).not.toHaveBeenCalled();
    expect(onTooBig).toHaveBeenCalledTimes(1);
    expect(onResize).not.toHaveBeenCalled();
    expect(log.snapshot().filter((entry) => entry.level === 'warn')).toHaveLength(3);
  });

  it('passes on what the process of the plugin sends', async () => {
    const { connection, received } = start();
    connection.sendBackendEvent('progress', { done: 3 });
    await vi.waitFor(() => expect(received).toEqual([{ type: 'backend', name: 'progress', data: { done: 3 } }]));
  });

  it('stops a panel that floods the app', async () => {
    const { port, onFlood } = start();
    for (let i = 0; i < 3000; i++) port.postMessage({ type: 'log', level: 'info', text: 'x' });
    await vi.waitFor(() => expect(onFlood).toHaveBeenCalled());
  });
});

describe('panel commands', () => {
  function commands() {
    const session = { call: vi.fn().mockResolvedValue('daemon'), check: vi.fn().mockResolvedValue(undefined), end: vi.fn() };
    const host = { session, pluginName: 'Database', confirm: vi.fn().mockResolvedValue(true), openLink: vi.fn().mockResolvedValue(true), compose: vi.fn() };
    return { ...host, run: createPanelCommands(host) };
  }

  it('sends daemon commands to the daemon and checks the permission for its own', async () => {
    const { run, session, compose } = commands();
    await expect(run('files.read', { path: 'a' })).resolves.toBe('daemon');
    await run('chat.compose', { text: 'Hello' });
    expect(session.check).toHaveBeenCalledWith('chat.compose');
    expect(compose).toHaveBeenCalledWith('Hello');

    session.check.mockRejectedValue(new DaemonAPIError(403, 'permission_denied', 'no'));
    await expect(run('chat.compose', { text: 'Again' })).rejects.toThrow('no');
    await expect(run('clipboard.write', { text: 'Again' })).rejects.toThrow('no');
    expect(compose).toHaveBeenCalledTimes(1);
  });

  it('opens only web addresses, after a question', async () => {
    const { run, openLink } = commands();
    await expect(run('openExternal', { url: 'https://example.com' })).resolves.toEqual({ ok: true });
    expect(openLink).toHaveBeenCalledWith('https://example.com/');
    for (const url of ['javascript:alert(1)', 'file:///etc/passwd', 'x']) {
      await expect(run('openExternal', { url })).rejects.toMatchObject({ code: 'invalid_params' });
    }
    expect(openLink).toHaveBeenCalledTimes(1);
  });

  it('shows notices with the name of the plugin, and not without an end', async () => {
    const { run } = commands();
    for (let i = 0; i < 3; i++) await run('ui.toast', { text: 'Saved', tone: 'success' });
    expect(pushToast).toHaveBeenLastCalledWith({ title: 'Database', description: 'Saved', variant: 'success' });
    await expect(run('ui.toast', { text: 'Saved' })).rejects.toMatchObject({ code: 'rate_limited' });
    await expect(run('shell.run', {})).rejects.toMatchObject({ code: 'unknown_command' });
  });
});
