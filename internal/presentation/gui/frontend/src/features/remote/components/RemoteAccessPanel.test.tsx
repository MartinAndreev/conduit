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

    // Toggling Show QR renders the Mobile PWA URL QR SVG.
    fireEvent.click(screen.getByRole('button', { name: /Show QR/i }));
    const urlQR = screen.getByRole('img', { name: /Mobile PWA URL QR code/i });
    expect(urlQR.tagName.toLowerCase()).toBe('svg');
    expect(urlQR.querySelector('path')?.getAttribute('d')).toBeTruthy();

    // Setup guide header shows 3/3 ready when Tailscale is up, listening, and paired.
    expect(screen.getByText('How to set up & connect your phone')).toBeInTheDocument();
    expect(screen.getByText('3/3 ready')).toBeInTheDocument();
  });

  it('auto-expands the setup instructions when Tailscale is not detected', () => {
    renderWithProviders(
      <RemoteAccessPanel
        mockStatus={{
          config: {
            enabled: false,
            transport: 'tailscale0',
            port: 47821,
            hostname: 'conduit',
            require_device_token: true,
          },
          running: false,
          tailscale: { available: false },
          active_sessions: [],
          machines: [],
        }}
      />,
    );

    expect(screen.getByText('0/3 ready')).toBeInTheDocument();
    expect(screen.getByText(/Install & sign in to Tailscale on this machine and your phone/i)).toBeInTheDocument();
    expect(screen.getByText('brew install --cask tailscale')).toBeInTheDocument();
  });

  it('renders a scannable pairing QR code when a one-time pairing token is issued', () => {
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
          active_sessions: [],
          machines: [],
        }}
        initialIssuedToken={{
          session: {
            id: 'rsess_qr',
            label: 'Martin iPhone',
            token_preview: 'cnd_re••••9abc',
            created_at: '2026-12-24T20:00:00Z',
            last_seen_at: '2026-12-24T20:00:00Z',
            revoked: false,
          },
          token: 'cnd_rem_secret123456',
          pairing_url: 'http://macbook.tailnet.ts.net:47821/#pair=cnd_rem_secret123456',
        }}
      />,
    );

    const qr = screen.getByRole('img', { name: /Pairing QR code for Martin iPhone/i });
    expect(qr.tagName.toLowerCase()).toBe('svg');
    expect(qr.querySelector('path')?.getAttribute('d')).toBeTruthy();
    expect(screen.getByText(/Scan with phone camera to pair/i)).toBeInTheDocument();
    // Defaults to direct Tailscale IP (immune to Android Chrome Secure DNS NXDOMAIN), with toggle to MagicDNS.
    expect(
      screen.getByText('http://100.88.12.5:47821/#pair=cnd_rem_secret123456'),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^MagicDNS$/i }));
    expect(
      screen.getByText('http://macbook.tailnet.ts.net:47821/#pair=cnd_rem_secret123456'),
    ).toBeInTheDocument();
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

  it('renders Local Wi-Fi (LAN) and Cloudflare Tunnel provider controls (CON-32)', () => {
    const { unmount } = renderWithProviders(
      <RemoteAccessPanel
        mockStatus={{
          config: {
            enabled: true,
            transport: 'lan',
            port: 47821,
            require_device_token: true,
          },
          active_provider: 'lan',
          running: true,
          listen_addr: '192.168.1.42:47821',
          access_url: 'http://192.168.1.42:47821',
          tailscale: { available: false },
          lan: {
            available: true,
            ipv4: '192.168.1.42',
            interface_name: 'en0',
            addresses: ['192.168.1.42'],
          },
          cloudflare: { available: false },
          active_sessions: [],
          machines: [],
        }}
      />,
    );

    expect(screen.getByText('Enable Local Wi-Fi (LAN) Listener')).toBeInTheDocument();
    expect(screen.getAllByText(/192\.168\.1\.42/).length).toBeGreaterThanOrEqual(1);
    unmount();

    renderWithProviders(
      <RemoteAccessPanel
        mockStatus={{
          config: {
            enabled: true,
            transport: 'cloudflare',
            port: 0,
            cloudflare_mode: 'quick',
            require_device_token: true,
          },
          active_provider: 'cloudflare',
          running: true,
          is_https: true,
          listen_addr: '127.0.0.1:54321',
          access_url: 'https://swift-falcon.trycloudflare.com',
          https_url: 'https://swift-falcon.trycloudflare.com',
          tailscale: { available: false },
          lan: { available: true, ipv4: '192.168.1.42' },
          cloudflare: { available: true, version: '2026.1.0', tunnel_mode: 'quick' },
          active_sessions: [],
          machines: [],
        }}
      />,
    );

    expect(screen.getByText('Enable Cloudflare Tunnel')).toBeInTheDocument();
    expect(screen.getByText('https://swift-falcon.trycloudflare.com')).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /Quick Tunnel/i })).toHaveAttribute('aria-checked', 'true');
  });

  it('upgrades a raw pairing token QR into a clickable #pair= URL once the listener is running', () => {
    renderWithProviders(
      <RemoteAccessPanel
        mockStatus={{
          config: {
            enabled: true,
            transport: 'tailscale0',
            port: 47821,
            hostname: 'conduit',
            enable_https: true,
            require_device_token: true,
          },
          active_provider: 'tailscale',
          running: true,
          is_https: true,
          listen_addr: '100.88.12.5:47821',
          access_url: 'https://macbook.tailnet.ts.net',
          https_url: 'https://macbook.tailnet.ts.net',
          tailscale: {
            available: true,
            ipv4: '100.88.12.5',
            dns_name: 'macbook.tailnet.ts.net',
          },
          active_sessions: [],
          machines: [],
        }}
        initialIssuedToken={{
          session: {
            id: 'rsess_before_on',
            label: 'Phone',
            token_preview: 'cnd_re••••1234',
            created_at: '2026-12-26T09:00:00Z',
            last_seen_at: '2026-12-26T09:00:00Z',
            revoked: false,
          },
          token: 'cnd_rem_early_token',
          pairing_url: '',
        }}
      />,
    );

    expect(screen.getByText(/Scan with phone camera to pair/i)).toBeInTheDocument();
    expect(
      screen.getByText('https://macbook.tailnet.ts.net/#pair=cnd_rem_early_token'),
    ).toBeInTheDocument();
  });
});
