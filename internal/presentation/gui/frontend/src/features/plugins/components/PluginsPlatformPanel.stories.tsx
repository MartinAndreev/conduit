import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { CredentialDescriptorDTO, PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

const samplePlugins: PluginRuntimeSnapshotDTO[] = [
  {
    id: 'conduit.github',
    name: 'GitHub',
    version: '1.0.0',
    description: 'Pull requests, CI checks, review comments & human-only merge',
    source: 'builtin',
    builtin: true,
    enabled: true,
    trusted: true,
    state: 'running',
    layers: { backend: true, ui: true, editor: false },
    restart_count: 0,
    max_restarts: 3,
    manifest: {
      schema_version: 1,
      id: 'conduit.github',
      name: 'GitHub',
      version: '1.0.0',
      backend: { transport: 'builtin', capabilities: ['git_host'], credential_provider: 'github' },
      ui: { slots: ['pr_panel', 'kanban_card'] },
    },
  },
  {
    id: 'custom.clickup-mcp',
    name: 'ClickUp Out-of-Process MCP',
    version: '0.4.2',
    description: 'Isolated stdio JSON-RPC provider with crash recovery',
    source: 'user_dir',
    builtin: false,
    enabled: true,
    trusted: true,
    state: 'crashed',
    pid: 0,
    restart_count: 2,
    max_restarts: 3,
    last_exit_code: 137,
    last_error: 'plugin exited unexpectedly (code=137): upstream rate limit [REDACTED]',
    stderr_tail: ['[warn] retrying request with token [REDACTED]', 'panic: killed'],
    layers: { backend: true, ui: true, editor: false },
    manifest: {
      schema_version: 1,
      id: 'custom.clickup-mcp',
      name: 'ClickUp Out-of-Process MCP',
      version: '0.4.2',
      backend: { transport: 'stdio_jsonrpc', command: 'clickup-plugin', capabilities: ['pm'], credential_provider: 'clickup' },
      ui: { slots: ['story_viewer', 'kanban_card'] },
    },
  },
  {
    id: 'conduit.editor-lsp',
    name: 'Go & TypeScript LSP',
    version: '1.0.0',
    description: 'Declarative Editor-layer LSP profiles for diagnostics & go-to-definition',
    source: 'builtin',
    builtin: true,
    enabled: true,
    trusted: true,
    state: 'running',
    layers: { backend: false, ui: false, editor: true },
    restart_count: 0,
    max_restarts: 3,
    manifest: {
      schema_version: 1,
      id: 'conduit.editor-lsp',
      name: 'Go & TypeScript LSP',
      version: '1.0.0',
      editor: {
        lsp_profiles: [
          { language_id: 'go', command: 'gopls', extensions: ['.go'] },
          { language_id: 'typescript', command: 'typescript-language-server', extensions: ['.ts', '.tsx'] },
        ],
      },
    },
  },
];

const sampleCredentials: CredentialDescriptorDTO[] = [
  {
    provider: 'github',
    label: 'GitHub',
    description: 'Pull requests, CI checks, review comments & Spec Kit',
    backend: 'macOS Keychain',
    source: 'cli_session',
    configured: true,
    account: 'martin-andreev',
    masked_hint: 'gho_••••8a2f',
    cli_tool: 'gh',
    cli_reusable: true,
    cli_account: 'martin-andreev',
  },
  {
    provider: 'linear',
    label: 'Linear',
    description: 'Issues, projects, comments & Kanban sync',
    backend: 'macOS Keychain',
    source: 'os_keychain',
    configured: true,
    account: 'martin@conduit',
    masked_hint: 'lin_api_••••91cd',
    cli_reusable: false,
  },
  {
    provider: 'jira',
    label: 'Jira',
    description: 'Workitems, sprints, comments & boards',
    backend: 'macOS Keychain',
    source: 'none',
    configured: false,
    cli_reusable: false,
  },
];

const meta: Meta<typeof PluginsPlatformPanel> = {
  title: 'Plugins / PluginsPlatformPanel',
  component: PluginsPlatformPanel,
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <TooltipProvider>
          <div className="max-w-2xl p-6 bg-background text-foreground">
            <Story />
          </div>
        </TooltipProvider>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof PluginsPlatformPanel>;

export const PluginsAndCrashRecovery: Story = {
  args: {
    transport: null,
    mode: 'plugins',
    initialPlugins: samplePlugins,
    initialCredentials: sampleCredentials,
    initialBackend: 'macOS Keychain',
  },
};

export const KeychainAndCLISessions: Story = {
  args: {
    transport: null,
    mode: 'integrations',
    initialPlugins: samplePlugins,
    initialCredentials: sampleCredentials,
    initialBackend: 'macOS Keychain',
  },
};
