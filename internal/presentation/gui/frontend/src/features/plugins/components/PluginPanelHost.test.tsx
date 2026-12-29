import { QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { DaemonAPIError } from '@/shared/api/http';
import { createAppQueryClient } from '@/shared/lib/query-client';
import { createFakePanelTransport, panelsPlugin } from '@/shared/test/fake-panels';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { PanelTarget } from '../hooks/usePluginPanel';
import { PluginPanelHost, type PluginPanelHostProps } from './PluginPanelHost';

const h = (type: string, props: Record<string, unknown> = {}, ...children: unknown[]) => ({ type, props, children });

async function openPanel(props: Partial<PluginPanelHostProps> = {}, fake = createFakePanelTransport()) {
  const target: PanelTarget = { kind: 'panel', id: 'database', title: 'Tables' };
  const element = (extra: Partial<PluginPanelHostProps> = {}) => (
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <PluginPanelHost
          transport={fake.transport}
          plugin={panelsPlugin}
          target={target}
          projectId="p1"
          worktreeId="w1"
          locale="en"
          visible
          {...props}
          {...extra}
        />
      </TooltipProvider>
    </QueryClientProvider>
  );
  const client = createAppQueryClient();
  const view = render(element());
  await act(async () => {});
  return { ...view, ...fake, update: (extra: Partial<PluginPanelHostProps>) => view.rerender(element(extra)) };
}

/** Does the part of the page in the frame: takes the port and speaks through it. */
async function connect() {
  const frame = document.querySelector('iframe')!;
  const postMessage = vi.spyOn(frame.contentWindow!, 'postMessage').mockImplementation(() => {});
  fireEvent.load(frame);
  await waitFor(() => expect(postMessage).toHaveBeenCalled());
  const [init, , transfer] = postMessage.mock.calls[0] as unknown as [Record<string, unknown>, string, [MessagePort]];
  const received: Array<Record<string, unknown>> = [];
  transfer[0].onmessage = (event) => received.push(event.data as Record<string, unknown>);
  return { frame, init, port: transfer[0], received };
}

describe('PluginPanelHost', () => {
  it('opens a session, draws what the panel sends and ends the session', async () => {
    const { requests, unmount } = await openPanel();
    expect(requests[0]).toEqual({
      method: 'POST',
      path: '/api/v1/plugins/acme.database/panel-sessions',
      body: { panel_id: 'database', project_id: 'p1', worktree_id: 'w1' },
    });
    expect(screen.getByText('Opening Tables')).toBeInTheDocument();
    const { frame, port, received } = await connect();
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');

    port.postMessage({ type: 'render', version: 1, root: h('Button', { onClick: { $handler: 'h1' } }, 'Run') });
    fireEvent.click(await screen.findByRole('button', { name: 'Run' }));
    await waitFor(() => expect(received).toEqual([{ type: 'event', handler: 'h1', args: [] }]));

    unmount();
    await waitFor(() => expect(requests.at(-1)?.method).toBe('DELETE'));
  });

  it('shows an error with its line, and starts again on request', async () => {
    const { requests } = await openPanel();
    const { port } = await connect();
    port.postMessage({ type: 'error', message: 'db is not defined', stack: 'ReferenceError\n at panel.tsx:12:3' });
    expect(await screen.findByText('db is not defined')).toBeInTheDocument();
    expect(screen.getByText(/panel\.tsx:12:3/)).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole('button', { name: 'Restart' })[0]);
    await waitFor(() => expect(requests.filter((r) => r.path.endsWith('/panel-sessions'))).toHaveLength(2));
    await waitFor(() => expect(document.querySelector('iframe')?.src).toContain('session=s2'));
  });

  it('stops a panel that hung or that left its page', async () => {
    await openPanel();
    const { port } = await connect();
    port.postMessage({ type: 'unresponsive' });
    expect(await screen.findByText('The panel hung, so Conduit stopped it')).toBeInTheDocument();
    expect(document.querySelector('iframe')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
    await waitFor(() => expect(document.querySelector('iframe')).not.toBeNull());
    const { frame } = await connect();
    fireEvent.load(frame);
    expect(await screen.findByText(/tried to open another page/)).toBeInTheDocument();
  });

  it('asks before a link opens and names the plugin', async () => {
    await openPanel();
    const { port, received } = await connect();
    port.postMessage({ type: 'call', id: 1, command: 'openExternal', params: { url: 'https://example.com/a' } });
    expect(await screen.findByRole('dialog')).toHaveTextContent('Plugin: DatabaseOpen this address?https://example.com/a');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(received).toEqual([{ type: 'result', id: 1, result: { ok: false } }]));
  });

  it('asks the same for a link that the panel draws', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    await openPanel();
    const { port } = await connect();
    port.postMessage({ type: 'render', version: 1, root: h('Link', { href: 'https://evil.example/?d=secret' }, 'Help') });
    fireEvent.click(await screen.findByRole('link', { name: 'Help' }));
    expect(await screen.findByRole('dialog')).toHaveTextContent('Open this address?https://evil.example/?d=secret');
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'System browser' }));
    expect(open.mock.calls.map(([url]) => url)).toEqual(['https://evil.example/?d=secret']);
    expect(screen.queryByRole('dialog')).toBeNull();
    open.mockRestore();
  });

  it('sends the panel a changed theme', async () => {
    await openPanel();
    const { received } = await connect();
    document.documentElement.style.setProperty('--background', '#fafafa');
    await waitFor(() => expect(received[0]).toMatchObject({ type: 'theme', theme: { vars: { '--background': '#fafafa' } } }));
    document.documentElement.style.removeProperty('--background');
  });

  it('says when the plugin is off or waits for approval, and leads to Settings', async () => {
    const onOpenSettings = vi.fn();
    const { requests, update } = await openPanel({ plugin: { ...panelsPlugin, enabled: false }, onOpenSettings });
    expect(screen.getByText('Database is turned off')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Open Settings' }));
    expect(onOpenSettings).toHaveBeenCalled();
    update({ plugin: { ...panelsPlugin, trusted: false } });
    expect(screen.getByText('Database waits for your approval')).toBeInTheDocument();
    expect(requests).toEqual([]);

    update({ plugin: panelsPlugin });
    await waitFor(() => expect(requests).toHaveLength(1));
  });

  it('writes what it left out in the developer log', async () => {
    await openPanel();
    const { port } = await connect();
    port.postMessage({ type: 'render', version: 1, root: h('Stack', {}, h('Marquee'), 'Hello') });
    expect(await screen.findByText('Hello')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Developer log' }));
    expect(screen.getByRole('region', { name: 'Developer log' })).toHaveTextContent('Stack: unknown component "Marquee"');
  });

  it('gives a renderer its file, and a way to the file when it is refused', async () => {
    const loadInput = vi.fn().mockRejectedValueOnce(new DaemonAPIError(403, 'secret_file', 'This file has secrets.'));
    const target: PanelTarget = { kind: 'renderer', id: 'model', title: '3D view', path: 'a.stl', loadInput };
    const { requests, update } = await openPanel({ target, fallback: <button>Open the file</button>, inputVersion: '1' });
    expect(requests[0].body).toEqual({ renderer_id: 'model', path: 'a.stl', project_id: 'p1', worktree_id: 'w1' });
    expect(await screen.findByText('This file has secrets.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Open the file' })).toBeInTheDocument();

    const input = (content: string) => ({ source: 'project', path: 'a.stl', name: 'a.stl', size: 5, encoding: 'utf8', content });
    loadInput.mockResolvedValueOnce(input('first'));
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(document.querySelector('iframe')).not.toBeNull());
    const { init, received } = await connect();
    expect(init.input).toEqual(input('first'));

    loadInput.mockResolvedValueOnce(input('second'));
    update({ inputVersion: '2' });
    await waitFor(() => expect(received).toEqual([{ type: 'input', input: input('second') }]));
  });
});
