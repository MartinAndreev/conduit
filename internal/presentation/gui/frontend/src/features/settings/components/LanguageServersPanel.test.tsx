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
});
