import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { RemoteAccessPanel } from './RemoteAccessPanel';
import { RemotePairingGate } from './RemotePairingGate';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>{ui}</TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('RemoteAccessPanel & RemotePairingGate (CON-22)', () => {
  it('renders Tailscale status, active sessions, and Stage-2 machines list', () => {
    renderWithProviders(
      <RemoteAccessPanel
        mockStatus={{
          config: {
            enabled: true,
            transport: 'tailscale0',
            port: 47821,
            hostname: 'conduit',
            require_device_token: true,
          },
          running: true,
          listen_addr: '100.88.12.5:47821',
          access_url: 'http://macbook.tailnet.ts.net:47821',
          tailscale: {
            available: true,
            ipv4: '100.88.12.5',
            dns_name: 'macbook.tailnet.ts.net',
          },
          active_sessions: [
            {
              id: 'rsess_1',
              label: 'iPhone Safari',
              token_preview: 'cnd_re••••9abc',
              remote_addr: '100.88.12.9:51234',
              created_at: '2026-12-24T20:00:00Z',
              last_seen_at: '2026-12-24T20:05:00Z',
              revoked: false,
            },
          ],
          machines: [
            {
              machine_id: 'local-macbook',
              instance_id: 'daemon-1',
              name: 'macbook',
              endpoint: 'http://macbook.tailnet.ts.net:47821',
              transport: 'tailscale0',
              online: true,
              self: true,
            },
          ],
        }}
      />,
    );

    expect(screen.getByText('Tailscale Remote & Mobile PWA')).toBeInTheDocument();
    expect(screen.getByText('Listening')).toBeInTheDocument();
    expect(screen.getAllByText('http://macbook.tailnet.ts.net:47821').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText('iPhone Safari')).toBeInTheDocument();
    expect(screen.getByText('Stage-2 Multi-Machine Ready')).toBeInTheDocument();
  });

  it('submits device token in RemotePairingGate and handles 401 vs 200 cleanly', async () => {
    const onPaired = vi.fn();
    const fetchSpy = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: { message: 'invalid remote device token' } }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ authenticated: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );

    render(<RemotePairingGate machineName="martin-macbook" onPaired={onPaired} />);
    expect(screen.getByText('Pairing with martin-macbook')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(/Device Pairing Token/i), {
      target: { value: 'bad-token' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Pair & Connect/i }));
    await waitFor(() => {
      expect(screen.getByText(/invalid remote device token/i)).toBeInTheDocument();
    });
    expect(onPaired).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(/Device Pairing Token/i), {
      target: { value: 'cnd_rem_valid123' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Pair & Connect/i }));
    await waitFor(() => {
      expect(onPaired).toHaveBeenCalledTimes(1);
    });
    fetchSpy.mockRestore();
  });
});
