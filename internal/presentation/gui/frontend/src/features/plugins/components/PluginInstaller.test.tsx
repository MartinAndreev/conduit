import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import type { Locale, PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { TooltipProvider } from '@/shared/ui/tooltip';
import {
  databaseUpdateCheck,
  gitDatabasePlugin,
  linkedDatabasePlugin,
  samplePlugins,
  stagedDatabase,
  stagedGrammar,
  waitingDatabasePlugin,
} from '../model/samples';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

const HUMAN = { 'X-Conduit-Actor': 'human' };

function renderPanel(plugins: PluginRuntimeSnapshotDTO[], respond: (call: string, body: unknown) => unknown, locale: Locale = 'en') {
  const request = vi.fn(async (method: string, path: string, body?: unknown, _headers?: Record<string, string>) => {
    if (method === 'GET' && path === '/api/v1/plugins') return { plugins };
    if (path === '/api/v1/credentials') return { backend: 'Keychain', credentials: [] };
    return respond(`${method} ${path.replace('/api/v1/plugins', '')}`, body);
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <TooltipProvider>
        <PluginsPlatformPanel transport={{ request } as unknown as DaemonTransport} mode="plugins" locale={locale} />
      </TooltipProvider>
    </QueryClientProvider>,
  );
  return request;
}

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

function fetchFrom(address: string, version = '') {
  click('Install');
  const form = screen.getByRole('form', { name: 'Install a plugin from Git' });
  fireEvent.change(within(form).getByLabelText('Repository address'), { target: { value: address } });
  fireEvent.change(within(form).getByLabelText('Version'), { target: { value: version } });
  fireEvent.submit(form);
}

describe('installing from Git', () => {
  it('shows the version, the commit and the rights before it installs exactly those files', async () => {
    const request = renderPanel([], (call) => (call.endsWith('/preview') ? stagedDatabase : gitDatabasePlugin));
    fetchFrom(' https://example.com/database.git ', 'v1.1.0');
    const dialog = await screen.findByRole('dialog', { name: 'Install Database?' });
    for (const text of ['this is not a sandbox', 'https://example.com/database.git', 'v1.1.0, 1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d']) {
      expect(dialog).toHaveTextContent(text);
    }
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/plugins/install/preview', {
      address: 'https://example.com/database.git',
      version: 'v1.1.0',
    });
    expect(request).not.toHaveBeenCalledWith('POST', '/api/v1/plugins/install', expect.anything(), expect.anything());
    fireEvent.click(within(dialog).getByRole('button', { name: 'Install and allow' }));
    expect(await screen.findByText('Database 1.1.0 is installed.')).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(request).toHaveBeenCalledWith(
      'POST',
      '/api/v1/plugins/install',
      { install_id: 'install_1', content_hash: 'sha256:aaa', approve: true },
      HUMAN,
    );
  });

  it('says that content alone needs no approval, and drops the files when the user cancels', async () => {
    const request = renderPanel([], () => stagedGrammar);
    fetchFrom('https://example.com/zig');
    const dialog = await screen.findByRole('dialog', { name: 'Install Zig?' });
    expect(dialog).toHaveTextContent('It runs no code');
    expect(within(dialog).getByRole('button', { name: 'Install' })).toBeEnabled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/plugins/install/cancel', { install_id: 'install_1' });
  });

  it.each([
    ['invalid_address', 'This is not a repository address'],
    ['no_manifest', 'There is no plugin.json'],
    ['no_access', 'you have no access to it'],
    ['needs_newer_conduit', 'needs a newer version of Conduit'],
  ])('explains %s and keeps the address', async (code, words) => {
    renderPanel([], () => {
      throw new DaemonAPIError(422, code, 'raw words');
    });
    fetchFrom('https://example.com/a');
    expect(await screen.findByRole('alert')).toHaveTextContent(words);
    expect(screen.getByLabelText('Repository address')).toHaveValue('https://example.com/a');
  });
});

describe('updates', () => {
  it('checks only when asked and puts an update without new rights in place', async () => {
    const updated = { ...gitDatabasePlugin, version: '1.2.0' };
    const request = renderPanel([gitDatabasePlugin], (call) =>
      call === 'POST /updates/check' ? { updates: [databaseUpdateCheck] } : { state: 'updated', plugin: updated },
    );
    await screen.findByText('Database');
    expect(request.mock.calls.some(([, path]) => path.includes('update'))).toBe(false);
    click('Check for updates');
    expect(await screen.findByText('There is an update: v1.1.0 (1a2b3c4d5e) → v1.2.0 (ffffffffff)')).toBeInTheDocument();
    expect(screen.getByText('Updates: 1')).toBeInTheDocument();
    click('Update Database');
    expect(await screen.findByText('Database is updated to version 1.2.0.')).toBeInTheDocument();
    expect(screen.queryByText(/There is an update/)).not.toBeInTheDocument();
  });

  it('asks before an update with new rights and approves the files that it showed', async () => {
    const request = renderPanel([gitDatabasePlugin], (call) => {
      if (call === 'POST /updates/check') return { updates: [databaseUpdateCheck] };
      return call.endsWith('/approve') ? { ...gitDatabasePlugin, version: '1.2.0' } : { state: 'waiting', plugin: waitingDatabasePlugin };
    });
    await screen.findByText('Database');
    click('Check for updates');
    fireEvent.click(await screen.findByRole('button', { name: 'Update Database' }));
    const dialog = await screen.findByRole('dialog', { name: 'Allow Database again?' });
    expect(dialog).toHaveTextContent('Permission. New: Write in the message box');
    expect(dialog).toHaveTextContent('v1.2.0, ffff');
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Allow' })).toBeEnabled());
    fireEvent.click(within(dialog).getByRole('button', { name: 'Allow' }));
    expect(await screen.findByText('Database is updated to version 1.2.0.')).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith(
      'POST',
      '/api/v1/plugins/acme.database/update/approve',
      { content_hash: 'sha256:eee' },
      HUMAN,
    );
  });

  it('can discard an update that waits', async () => {
    const request = renderPanel([waitingDatabasePlugin], () => gitDatabasePlugin);
    expect(await screen.findByText(/Version 1.1.0 stays until you allow it/)).toBeInTheDocument();
    click('Discard the update');
    expect(await screen.findByText('Database stays at version 1.1.0.')).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith('DELETE', '/api/v1/plugins/acme.database/update');
  });

  it('says why a check failed', async () => {
    renderPanel([gitDatabasePlugin], () => ({
      updates: [{ ...databaseUpdateCheck, state: 'failed', code: 'host_unreachable', detail: 'could not resolve host' }],
    }));
    await screen.findByText('Database');
    click('Check for updates');
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('The server cannot be reached');
    expect(alert).toHaveTextContent('could not resolve host');
  });
});

describe('removing', () => {
  async function openRemove(name: string) {
    fireEvent.click(await screen.findByText(name));
    click(`Remove ${name}`);
    return screen.findByRole('dialog', { name: `Remove ${name}?` });
  }

  it('keeps the saved data unless the user asks to delete it', async () => {
    const request = renderPanel([gitDatabasePlugin], () => undefined);
    let dialog = await openRemove('Database');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
    expect(await screen.findByText('Database is removed.')).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith('DELETE', '/api/v1/plugins/acme.database?delete_data=false', undefined, HUMAN);
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove Database' })).toBeEnabled());
    click('Remove Database');
    dialog = await screen.findByRole('dialog', { name: 'Remove Database?' });
    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Also delete the data that the plugin saved' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(request).toHaveBeenCalledWith('DELETE', '/api/v1/plugins/acme.database?delete_data=true', undefined, HUMAN));
  });

  it('is not offered for a part of Conduit', async () => {
    renderPanel(samplePlugins, () => ({}));
    fireEvent.click(await screen.findByText('GitHub'));
    expect(screen.queryByRole('button', { name: 'Remove GitHub' })).not.toBeInTheDocument();
  });
});

describe('a linked folder', () => {
  it('is linked by its path', async () => {
    const request = renderPanel([], () => linkedDatabasePlugin);
    click('Link a folder');
    fireEvent.change(screen.getByLabelText('Plugin folder'), { target: { value: '/home/me/work/database' } });
    click('Link');
    expect(await screen.findByText('Database now runs from your folder.')).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/plugins/development', { path: '/home/me/work/database' });
  });

  it('shows the mistakes with their place and the output of the process', async () => {
    renderPanel([linkedDatabasePlugin], () => ({
      plugin_id: 'acme.database',
      output: ['new line'],
      development: linkedDatabasePlugin.development,
    }));
    expect(await screen.findByText(/panel\.tsx:12:5: Expected/)).toBeInTheDocument();
    expect(screen.getByText(/^plugin\.json: the panel/)).toBeInTheDocument();
    fireEvent.click(screen.getByText('Database'));
    expect(await screen.findByText('new line')).toBeInTheDocument();
    expect(screen.getByText('Development folder: /home/me/work/database')).toBeInTheDocument();
  });
});

it('is translated', async () => {
  renderPanel([waitingDatabasePlugin, { ...linkedDatabasePlugin, id: 'acme.other' }], () => ({}), 'bg');
  await screen.findByText(/чака одобрението ти/);
  click('Инсталирай');
  fireEvent.click(screen.getAllByText('Database')[0]);
  expect(document.body.textContent).not.toMatch(/plugins\.\w/);
});
