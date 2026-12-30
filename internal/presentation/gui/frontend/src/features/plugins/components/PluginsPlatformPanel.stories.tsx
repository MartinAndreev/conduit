import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import type { CredentialDescriptorDTO } from '@/shared/api/types';
import { listeningPlugin, samplePlugins } from '../model/samples';
import { PluginsPlatformPanel } from './PluginsPlatformPanel';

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

export const PluginsThatStartAgents: Story = {
  args: {
    transport: null,
    mode: 'plugins',
    initialPlugins: [
      listeningPlugin,
      { ...listeningPlugin, id: 'acme.stopped', name: 'Stopped', state: 'running', agent_starts_stopped: true },
    ],
  },
};
