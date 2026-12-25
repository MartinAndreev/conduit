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
  it('renders built-in and custom user language servers and saves a new custom server', async () => {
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
            name: 'Zig Language Server',
            language_ids: ['zls'],
            extensions: ['.zig'],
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

    fireEvent.click(screen.getByRole('button', { name: /Add Custom Server/i }));
    const zlsInputs = screen.getAllByPlaceholderText('zls');
    fireEvent.change(zlsInputs[0], { target: { value: 'zls' } });
    fireEvent.change(screen.getByPlaceholderText('Zig Language Server'), {
      target: { value: 'Zig Language Server' },
    });
    fireEvent.change(zlsInputs[1], { target: { value: 'zls' } });
    fireEvent.change(screen.getByPlaceholderText('.zig, .zon'), {
      target: { value: '.zig' },
    });

    fireEvent.click(screen.getByRole('button', { name: /Save Language Server/i }));

    await waitFor(() => {
      expect(request).toHaveBeenCalledWith(
        'PUT',
        '/api/v1/lsp/profiles',
        expect.objectContaining({
          profiles: expect.arrayContaining([
            expect.objectContaining({ id: 'zls', command: 'zls', extensions: ['.zig'] }),
          ]),
        }),
      );
    });
  });
});
