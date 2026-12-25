import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { DaemonTransport } from '@/shared/api/http';
import type { CredentialDescriptorDTO } from '@/shared/api/types';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

const MOCK_CREDENTIALS: CredentialDescriptorDTO[] = [
  {
    provider: 'linear',
    label: 'Linear',
    description: 'Issues, projects, comments & Kanban sync',
    backend: 'macOS Keychain',
    source: 'none',
    configured: false,
    cli_reusable: false,
    oauth_supported: true,
    oauth_flow: 'mcp_dcr_pkce',
    oauth_requires_client_id: false,
    oauth_resource_url: 'https://mcp.linear.app',
  },
  {
    provider: 'github',
    label: 'GitHub',
    description: 'Pull requests & CI checks',
    backend: 'macOS Keychain',
    source: 'none',
    configured: false,
    cli_reusable: false,
    cli_tool: 'gh',
    oauth_supported: true,
    oauth_flow: 'device_flow',
    oauth_requires_client_id: false,
  },
  {
    provider: 'jira',
    label: 'Jira / Atlassian',
    description: 'Workitems, sprints & boards',
    backend: 'macOS Keychain',
    source: 'cli_session',
    configured: true,
    cli_reusable: true,
    cli_tool: 'acli',
    account: 'https://acme.atlassian.net|dev@acme.com',
    oauth_supported: true,
    oauth_flow: 'mcp_dcr_pkce',
    oauth_requires_client_id: false,
  },
];

function renderPanel(transport: DaemonTransport) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <PluginsPlatformPanel
          transport={transport}
          mode="integrations"
          initialPlugins={[]}
          initialCredentials={MOCK_CREDENTIALS}
        />
      </TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('PluginsPlatformPanel Browser OAuth (CON-27)', () => {
  it('launches 1-click Browser OAuth for Linear, renders pending state, and shows acli session reuse', async () => {
    const request = vi.fn(async (method: string, path: string) => {
      if (method === 'GET' && path === '/api/v1/plugins') {
        return { plugins: [] };
      }
      if (method === 'GET' && path === '/api/v1/credentials') {
        return { backend: 'macOS Keychain', credentials: MOCK_CREDENTIALS };
      }
      if (method === 'POST' && path === '/api/v1/credentials/linear/oauth/start') {
        return {
          flow_id: 'oauth_linear_1',
          provider: 'linear',
          flow_kind: 'mcp_dcr_pkce',
          status: 'pending',
          authorization_url: 'https://mcp.linear.app/authorize?state=xyz',
        };
      }
      if (method === 'POST' && path === '/api/v1/credentials/oauth/oauth_linear_1/cancel') {
        return {
          flow_id: 'oauth_linear_1',
          provider: 'linear',
          flow_kind: 'mcp_dcr_pkce',
          status: 'cancelled',
        };
      }
      return {};
    });

    renderPanel({ request } as unknown as DaemonTransport);

    // Atlassian CLI session reuse badge appears automatically.
    expect(await screen.findByText(/Reusing `acli` session/i)).toBeInTheDocument();

    // Clicking Sign in with Browser on Linear starts 1-click MCP DCR PKCE flow.
    const signInButtons = screen.getAllByRole('button', { name: /Sign in with Browser/i });
    fireEvent.click(signInButtons[0]);

    await waitFor(() => {
      expect(request).toHaveBeenCalledWith(
        'POST',
        '/api/v1/credentials/linear/oauth/start',
        expect.objectContaining({ open_browser: true }),
      );
    });

    expect(await screen.findByText(/Waiting for Linear sign-in in your browser/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(request).toHaveBeenCalledWith('POST', '/api/v1/credentials/oauth/oauth_linear_1/cancel');
    });
  });

  it('displays GitHub Device Flow user code and copy action', async () => {
    const request = vi.fn(async (method: string, path: string) => {
      if (method === 'GET' && path === '/api/v1/plugins') return { plugins: [] };
      if (method === 'GET' && path === '/api/v1/credentials') {
        return { backend: 'macOS Keychain', credentials: MOCK_CREDENTIALS };
      }
      if (method === 'POST' && path === '/api/v1/credentials/github/oauth/start') {
        return {
          flow_id: 'oauth_gh_1',
          provider: 'github',
          flow_kind: 'device_flow',
          status: 'pending',
          verification_uri: 'https://github.com/login/device',
          user_code: 'ABCD-1234',
        };
      }
      return {};
    });

    renderPanel({ request } as unknown as DaemonTransport);

    const signInButtons = await screen.findAllByRole('button', { name: /Sign in with Browser/i });
    fireEvent.click(signInButtons[1]);

    expect(await screen.findByText('ABCD-1234')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Copy code/i })).toBeInTheDocument();
  });
});
