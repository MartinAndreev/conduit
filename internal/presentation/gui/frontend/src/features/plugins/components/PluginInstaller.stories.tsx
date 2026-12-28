import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import type { Locale } from '@/shared/api/types';
import { usePluginInstaller } from '../hooks/usePluginInstaller';
import { stagedDatabase } from '../model/samples';
import { PluginInstaller } from './PluginInstaller';

/** Answers like the daemon. The address "wrong" fails. */
const transport = {
  request: async (_method: string, path: string, body?: { address?: string }) => {
    if (body?.address === 'wrong') throw new DaemonAPIError(422, 'invalid_address', 'use an https:// address');
    if (path.endsWith('/preview')) return stagedDatabase;
    if (path.endsWith('/check')) return { updates: [] };
    return { id: 'acme.database', name: 'Database', version: '1.1.0' };
  },
} as unknown as DaemonTransport;

function Example({ locale }: { locale: Locale }) {
  return <PluginInstaller installer={usePluginInstaller({ transport, locale })} locale={locale} />;
}

const meta: Meta<typeof Example> = {
  title: 'Plugins / PluginInstaller',
  component: Example,
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <div className="max-w-2xl p-6">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof Example>;

export const Interactive: Story = { args: { locale: 'en' } };
export const Bulgarian: Story = { args: { locale: 'bg' } };
