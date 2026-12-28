import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import type { Locale, PluginConnectionDTO } from '@/shared/api/types';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { mcpServerPlugin, runningDatabasePlugin, sampleConnections } from '../model/samples';
import { PluginConnections } from './PluginConnections';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

const base = '/api/v1/plugins/acme.database/connections';
const human = { 'X-Conduit-Actor': 'human' };

function show(connections: PluginConnectionDTO[], change: () => unknown = () => ({}), locale: Locale = 'en') {
  const request = vi.fn(async (method: string, _path: string, _body?: unknown, _headers?: Record<string, string>) =>
    method === 'GET' ? { connections } : change(),
  );
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <PluginConnections
        transport={{ request } as unknown as DaemonTransport}
        plugin={runningDatabasePlugin}
        spec={runningDatabasePlugin.manifest.backend!.connections!}
        locale={locale}
      />
    </QueryClientProvider>,
  );
  return { request, changes: () => request.mock.calls.filter(([method]) => method !== 'GET') };
}

describe('PluginConnections', () => {
  it('marks the connection that can write and shows why one failed', async () => {
    show(sampleConnections);
    const [staging, production] = await screen.findAllByRole('listitem');
    expect(within(staging).getByText('Can write')).toBeInTheDocument();
    expect(within(production).getByText('Read only')).toBeInTheDocument();
    expect(production).toHaveTextContent('password authentication failed');
  });

  it('allows writing only after the warning, and stops it at once', async () => {
    const { changes } = show(sampleConnections);
    fireEvent.click(await screen.findByRole('switch', { name: 'Allow writing in Production' }));
    const warning = screen.getByRole('dialog', { name: 'Allow Database to write in Production?' });
    expect(warning).toHaveTextContent('change and delete everything');
    expect(changes()).toEqual([]);
    fireEvent.click(within(warning).getByRole('button', { name: 'Allow writing' }));
    await waitFor(() =>
      expect(changes()).toEqual([['PUT', `${base}/c2/access`, { access: 'write', confirmed: true }, human]]),
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    fireEvent.click(screen.getByRole('switch', { name: 'Allow writing in Staging' }));
    await waitFor(() => expect(changes()).toHaveLength(2));
    expect(changes()[1]).toEqual(['PUT', `${base}/c1/access`, { access: 'read', confirmed: false }, human]);
  });

  it('makes a connection, and says what is missing first', async () => {
    const { changes } = show([]);
    fireEvent.click(await screen.findByRole('button', { name: 'Add connection' }));
    const dialog = screen.getByRole('dialog', { name: 'New connection for Database' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(within(dialog).getAllByText('Fill this in.')).toHaveLength(3);
    expect(changes()).toEqual([]);

    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Local' } });
    fireEvent.change(within(dialog).getByLabelText('Host'), { target: { value: 'localhost' } });
    const password = within(dialog).getByLabelText('Password');
    expect(password).toHaveAttribute('type', 'password');
    fireEvent.change(password, { target: { value: 'hunter22' } });
    const key = '-----BEGIN KEY-----\nabc\n-----END KEY-----\n';
    fireEvent.paste(within(dialog).getByLabelText('Client key (optional)'), { clipboardData: { getData: () => key } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(changes()).toHaveLength(1));
    expect(changes()[0]).toEqual([
      'POST',
      base,
      {
        name: 'Local',
        fields: { host: 'localhost', port: 5432, pooled: false },
        secrets: { password: 'hunter22', client_key: key },
      },
      human,
    ]);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('keeps a saved secret, removes one on request and stays open when the daemon refuses', async () => {
    const { changes } = show(sampleConnections, () => {
      throw new DaemonAPIError(503, 'keychain_unavailable', 'the keychain is locked');
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Edit Staging' }));
    const dialog = screen.getByRole('dialog', { name: 'Edit Staging' });
    expect(dialog).toHaveTextContent('writing is turned off');
    expect(within(dialog).queryByRole('button', { name: 'Remove: Password' })).toBeNull();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove: Client key' }));
    expect(dialog).toHaveTextContent('It will be removed when you save.');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByText('the keychain is locked')).toBeInTheDocument();
    expect(changes()[0].slice(0, 2)).toEqual(['PUT', `${base}/c1`]);
    expect(changes()[0][2]).toMatchObject({ secrets: { client_key: '' } });
  });

  it('deletes after a confirmation', async () => {
    const { changes } = show(sampleConnections, () => undefined);
    fireEvent.click(await screen.findByRole('button', { name: 'Delete Production' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(changes()).toEqual([['DELETE', `${base}/c2`, undefined, human]]));
  });

  it('is translated', async () => {
    show(sampleConnections, undefined, 'bg');
    fireEvent.click(await screen.findByRole('switch', { name: 'Разреши запис в Production' }));
    expect(screen.getByRole('dialog', { name: 'Да може ли Database да записва в Production?' })).toBeInTheDocument();
    expect(document.body.textContent).not.toContain('plugins.');
  });
});

describe('PluginsPlatformPanel', () => {
  it('shows from outside which connections can write, and the tools of an MCP server', async () => {
    const request = async (_method: string, path: string) => {
      if (path === '/api/v1/plugins') return { plugins: [runningDatabasePlugin, mcpServerPlugin] };
      return path === base ? { connections: sampleConnections } : { backend: 'Keychain', credentials: [] };
    };
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <TooltipProvider>
          <PluginsPlatformPanel transport={{ request } as unknown as DaemonTransport} mode="plugins" />
        </TooltipProvider>
      </QueryClientProvider>,
    );
    expect(await screen.findByText('Can write: Staging')).toBeInTheDocument();
    expect(screen.getByText('Tools: 2')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Database'));
    expect(await screen.findByRole('button', { name: 'Edit Production' })).toBeInTheDocument();
    fireEvent.click(screen.getByText('Docs'));
    expect(screen.getByText('publish')).toBeInTheDocument();
    expect(screen.getByText(/All others count as writing/)).toBeInTheDocument();
  });
});
