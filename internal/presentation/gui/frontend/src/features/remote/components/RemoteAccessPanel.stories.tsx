import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { RemoteAccessPanel } from './RemoteAccessPanel';

const meta: Meta<typeof RemoteAccessPanel> = {
  title: 'Features/Remote/RemoteAccessPanel',
  component: RemoteAccessPanel,
  decorators: [
    (Story) => {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return (
        <QueryClientProvider client={qc}>
          <TooltipProvider>
            <div className="min-h-screen bg-background text-foreground">
              <Story />
            </div>
          </TooltipProvider>
        </QueryClientProvider>
      );
    },
  ],
};

export default meta;
type Story = StoryObj<typeof RemoteAccessPanel>;

export const ListeningWithPairingQR: Story = {
  args: {
    mockStatus: {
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
          name: 'Martins-MacBook-Pro.local',
          endpoint: 'http://macbook.tailnet.ts.net:47821',
          transport: 'tailscale0',
          online: true,
          self: true,
        },
      ],
    },
    initialIssuedToken: {
      session: {
        id: 'rsess_qr',
        label: 'My Phone (PWA)',
        token_preview: 'cnd_re••••9abc',
        created_at: '2026-12-24T20:10:00Z',
        last_seen_at: '2026-12-24T20:10:00Z',
        revoked: false,
      },
      token: 'cnd_rem_exampletoken1234567890',
      pairing_url: 'http://macbook.tailnet.ts.net:47821/#pair=cnd_rem_exampletoken1234567890',
    },
  },
};

export const TailscaleNotDetected: Story = {
  args: {
    mockStatus: {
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
      machines: [
        {
          machine_id: 'local-macbook',
          instance_id: 'daemon-1',
          name: 'Martins-MacBook-Pro.local',
          transport: 'tailscale0',
          online: true,
          self: true,
        },
      ],
    },
  },
};
