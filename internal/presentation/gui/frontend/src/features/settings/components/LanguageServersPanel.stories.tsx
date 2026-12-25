import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LanguageServersPanel } from './LanguageServersPanel';

const meta: Meta<typeof LanguageServersPanel> = {
  title: 'Settings/LanguageServersPanel',
  component: LanguageServersPanel,
  decorators: [
    (Story) => (
      <QueryClientProvider client={new QueryClient()}>
        <div className="max-w-3xl bg-background p-6 text-foreground">
          <Story />
        </div>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof LanguageServersPanel>;

export const Default: Story = {
  args: {
    mockProfiles: [
      {
        id: 'gopls',
        name: 'Go (gopls)',
        language_ids: ['go'],
        extensions: ['.go'],
        command: 'gopls',
        source: 'builtin',
        installed: true,
        executable_path: '/Users/dev/go/bin/gopls',
        running: true,
      },
      {
        id: 'pyright',
        name: 'Python (Pyright)',
        language_ids: ['python'],
        extensions: ['.py'],
        command: 'pyright-langserver',
        args: ['--stdio'],
        source: 'builtin',
        installed: false,
      },
      {
        id: 'zls',
        name: 'Zig Language Server',
        language_ids: ['zig'],
        extensions: ['.zig', '.zon'],
        command: 'zls',
        source: 'user',
        installed: true,
        executable_path: '/opt/homebrew/bin/zls',
      },
    ],
  },
};
