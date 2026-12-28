import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LanguageServersPanel } from './LanguageServersPanel';
import type { DaemonTransport } from '@/shared/api/http';

function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

describe('LanguageServersPanel', () => {
  it('renders install instructions for missing built-in servers and saves a custom server', async () => {
    const request = vi.fn().mockImplementation(async (method: string) => {
      if (method === 'GET') {
        return {
          profiles: [
            {
              id: 'gopls',
              name: 'Go (gopls)',
              language_ids: ['go'],
              extensions: ['.go'],
              command: 'gopls',
              source: 'builtin',
              installed: true,
              executable_path: '/usr/local/bin/gopls',
            },
            {
              id: 'typescript',
              name: 'TypeScript / JavaScript',
              language_ids: ['typescript'],
              extensions: ['.ts', '.tsx'],
              command: 'typescript-language-server',
              install_hint: 'npm install -g typescript-language-server typescript',
              source: 'builtin',
              installed: false,
            },
          ],
        };
      }
      return {
        profiles: [
          {
            id: 'gopls',
            name: 'Go (gopls)',
            language_ids: ['go'],
            extensions: ['.go'],
            command: 'gopls',
            source: 'builtin',
            installed: true,
          },
          {
            id: 'zls',
            name: 'Zig (zls)',
            language_ids: ['zls'],
            extensions: ['.zig', '.zon'],
            command: 'zls',
            source: 'user',
            installed: true,
          },
        ],
      };
    });

    const transport = { request } as unknown as DaemonTransport;
    renderWithQuery(<LanguageServersPanel transport={transport} />);

    expect(await screen.findByText('Go (gopls)')).toBeTruthy();
    expect(screen.getByText('npm install -g typescript-language-server typescript')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /Add Custom Server/i }));
    fireEvent.click(screen.getByRole('button', { name: 'Zig (zls)' }));
    expect(screen.getByText('brew install zls')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /Save Language Server/i }));

    await waitFor(() => {
      expect(request).toHaveBeenCalledWith(
        'PUT',
        '/api/v1/lsp/profiles',
        expect.objectContaining({
          profiles: expect.arrayContaining([
            expect.objectContaining({ id: 'zls', command: 'zls', extensions: ['.zig', '.zon'] }),
          ]),
        }),
      );
    });
  });

  it('shows the servers of plugins with their plugin, their order and how to install them', () => {
    const plugin = { source: 'plugin', installed: false, language_ids: [] };
    renderWithQuery(
      <LanguageServersPanel
        locale="bg"
        mockProfiles={[
          { ...plugin, id: 'a/just', name: 'Just (just-lsp)', extensions: [], filenames: ['Justfile'], command: 'just-lsp', install_hint: 'cargo install just-lsp', plugin: { id: 'a', name: 'Just tools' } },
          { ...plugin, id: 'b/just', name: 'Just (other)', extensions: [], filenames: ['Justfile'], command: 'other', plugin: { id: 'b', name: 'Other' }, overlaps: [{ files: 'Justfile', server_name: 'Just (just-lsp)' }] },
        ]}
      />,
    );
    expect(screen.getByText('От плъгини (2)')).toBeInTheDocument();
    expect(screen.getByText('Плъгин: Just tools')).toBeInTheDocument();
    expect(screen.getByText('cargo install just-lsp')).toBeInTheDocument();
    expect(screen.getAllByText('Justfile')).toHaveLength(2);
    expect(screen.getByText('Файловете Justfile отиват първо при Just (just-lsp).')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Edit Just/ })).toBeNull();
  });

  it('saves a server that has only file names', async () => {
    const request = vi.fn(async () => ({ profiles: [] }));
    renderWithQuery(<LanguageServersPanel transport={{ request } as unknown as DaemonTransport} />);
    fireEvent.click(screen.getByRole('button', { name: /Add Custom Server/i }));
    fireEvent.change(screen.getByLabelText('Profile ID'), { target: { value: 'just' } });
    fireEvent.change(screen.getByLabelText('Executable Command'), { target: { value: 'just-lsp' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Language Server/i }));
    expect(screen.getByText(/Add a file extension or a file name/)).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(/File Names/), { target: { value: 'Justfile, .justfile' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Language Server/i }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('PUT', '/api/v1/lsp/profiles', {
        profiles: [expect.objectContaining({ id: 'just', extensions: [], filenames: ['Justfile', '.justfile'] })],
      }),
    );
  });
});
