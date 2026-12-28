import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { changedDatabasePlugin, databasePlugin, samplePlugins } from '../model/samples';
import { PluginApprovalDialog } from './PluginApprovalDialog';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

const noop = () => {};

describe('PluginApprovalDialog', () => {
  it('shows everything the plugin wants and says that its process is not a sandbox', () => {
    render(<PluginApprovalDialog plugin={databasePlugin} locale="en" onApprove={noop} onClose={noop} />);
    const dialog = screen.getByRole('dialog', { name: 'Allow Database?' });
    for (const text of [
      'this is not a sandbox',
      'bin/server --name "a b"',
      'Language server for sql',
      'Read files of the project',
      'postgres, as DATABASE_PASSWORD',
      'PGHOST',
      'db.execute',
      'Runs a statement',
      'Tables',
      'Password: a secret, kept in the keychain',
      'Every connection starts as read only',
      '/home/me/.conduit/plugins/database',
    ]) {
      expect(dialog).toHaveTextContent(text);
    }
    expect(dialog).not.toHaveTextContent('What changed');
  });

  it('says what a page of its own can still leak', () => {
    const show = (access: Partial<typeof databasePlugin.access>, locale: 'en' | 'bg' = 'en') => {
      const plugin = { ...databasePlugin, access: { ...databasePlugin.access, ...access } };
      const { unmount } = render(<PluginApprovalDialog plugin={plugin} locale={locale} onApprove={noop} onClose={noop} />);
      const shown = screen.getByRole('dialog').textContent;
      unmount();
      return shown;
    };
    const page = { id: 'page', title: 'Page', location: 'center', kind: 'html', entry: 'index.html' } as const;
    const viewer = { id: 'csv', title: 'CSV', kind: 'table', entry: 'viewer.html' };
    expect(show({})).not.toContain('leak');
    expect(show({ panels: [page] })).toContain('leak small pieces of what it reads');
    expect(show({ panels: [], renderers: [viewer] })).toContain('leak small pieces of what it reads');
    expect(show({ panels: [page] }, 'bg')).toContain('може да изнесе малки части');
  });

  it('says what changed when it asks again', () => {
    render(<PluginApprovalDialog plugin={changedDatabasePlugin} locale="en" onApprove={noop} onClose={noop} />);
    const dialog = screen.getByRole('dialog', { name: 'Allow Database again?' });
    for (const text of [
      'What changed since you allowed version 1.0.0',
      'Version: 1.0.0 → 1.1.0',
      'Permission. New: Read files of the project',
      'Program. New: sqls',
      'Environment variable. Removed: PGPORT',
      'Secret it gets with a connection. New: Client key (client_key)',
      'Connections that can write. New: you can allow writing for a connection',
      'Files in the plugin folder are different',
      'it starts as soon as you allow it',
    ]) {
      expect(dialog).toHaveTextContent(text);
    }
  });

  it('is translated', () => {
    render(<PluginApprovalDialog plugin={changedDatabasePlugin} locale="bg" onApprove={noop} onClose={noop} />);
    const dialog = screen.getByRole('dialog', { name: 'Да се разреши ли Database отново?' });
    expect(dialog).toHaveTextContent('това не е изолация');
    expect(dialog.textContent).not.toContain('plugins.');
  });
});

function renderPanel(plugins: PluginRuntimeSnapshotDTO[], respond: (method: string, path: string, body: unknown) => unknown) {
  const request = vi.fn(async (method: string, path: string, body?: unknown, _headers?: Record<string, string>) => {
    if (method === 'GET' && path === '/api/v1/plugins') return { plugins };
    if (path === '/api/v1/credentials') return { backend: 'Keychain', credentials: [] };
    return respond(method, path, body);
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <TooltipProvider>
        <PluginsPlatformPanel transport={{ request } as unknown as DaemonTransport} mode="plugins" />
      </TooltipProvider>
    </QueryClientProvider>,
  );
  return request;
}

describe('approving in Settings', () => {
  it('approves the files behind the summary the user saw', async () => {
    const request = renderPanel([databasePlugin], () => ({ ...databasePlugin, trusted: true }));
    fireEvent.click(await screen.findByRole('button', { name: 'Review Database' }));
    expect(request).not.toHaveBeenCalledWith('POST', expect.anything(), expect.anything(), expect.anything());
    fireEvent.click(screen.getByRole('button', { name: 'Allow' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(request).toHaveBeenCalledWith(
      'POST',
      '/api/v1/plugins/acme.database/trust',
      { content_hash: 'sha256:aaa' },
      { 'X-Conduit-Actor': 'human' },
    );
  });

  it('shows the new summary and asks again when the files changed meanwhile', async () => {
    const request = renderPanel([databasePlugin], (method, _path, body) => {
      if (method === 'GET') return changedDatabasePlugin;
      if ((body as { content_hash: string }).content_hash === 'sha256:aaa') {
        throw new DaemonAPIError(409, 'plugin_changed', 'plugin files changed');
      }
      return { ...changedDatabasePlugin, trusted: true };
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Review Database' }));
    fireEvent.click(screen.getByRole('button', { name: 'Allow' }));
    expect(await screen.findByText(/The files changed while this was open/)).toBeInTheDocument();
    const trusts = () => request.mock.calls.filter(([, path]) => path.endsWith('/trust'));
    expect(trusts()).toHaveLength(1);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Allow' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Allow' }));
    await waitFor(() => expect(trusts()).toHaveLength(2));
    expect(trusts()[1][2]).toEqual({ content_hash: 'sha256:bbb' });
  });

  it('cannot turn on a plugin without approval, and shows what each one adds', async () => {
    renderPanel(samplePlugins, () => ({}));
    expect(await screen.findByRole('switch', { name: 'Enable Database' })).toBeDisabled();
    expect(screen.getByRole('switch', { name: 'Enable Team tracker' })).toBeEnabled();
    for (const text of ['Needs approval', 'Git host', 'Issue tracker', 'Panels: 1', 'Tools: 1']) {
      expect(screen.getByText(text)).toBeInTheDocument();
    }
  });

  it('takes an approval back after a confirmation', async () => {
    const request = renderPanel(samplePlugins, () => samplePlugins[1]);
    fireEvent.click(await screen.findByText('Team tracker'));
    fireEvent.click(screen.getByRole('button', { name: 'Take back approval' }));
    const confirm = await screen.findByRole('dialog', { name: 'Take back the approval of Team tracker?' });
    fireEvent.click(Array.from(confirm.querySelectorAll('button')).at(-1)!);
    await waitFor(() => expect(request).toHaveBeenCalledWith('POST', '/api/v1/plugins/custom.tracker/revoke'));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });
});
