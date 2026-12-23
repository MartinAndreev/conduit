import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/components/ui/tooltip';
import { TerminalPanel } from './TerminalPanel';

const queryClient = new QueryClient();

const meta: Meta<typeof TerminalPanel> = {
  title: 'Workbench / TerminalPanel',
  component: TerminalPanel,
  tags: ['autodocs'],
  decorators: [
    (Story) => (
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <div className="h-[480px] border border-border rounded-lg overflow-hidden">
            <Story />
          </div>
        </TooltipProvider>
      </QueryClientProvider>
    ),
  ],
  args: {
    branch: 'feature/shared-pty-terminal',
    rootPath: '/Users/dev/conduit-go',
    mockTabs: [
      {
        id: 'term_1',
        project_id: 'proj_1',
        thread_id: 'thr_1',
        worktree_id: 'wt_1',
        name: 'dev-server',
        cwd: '/Users/dev/conduit-go',
        shell: '/bin/zsh',
        cols: 120,
        rows: 32,
        status: 'running',
        shared_with_bots: true,
        last_actor: 'bot',
        last_bot_id: 'coder',
        pid: 48211,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
      {
        id: 'term_2',
        project_id: 'proj_1',
        thread_id: 'thr_1',
        worktree_id: 'wt_1',
        name: 'tests',
        cwd: '/Users/dev/conduit-go',
        shell: '/bin/zsh',
        cols: 120,
        rows: 32,
        status: 'running',
        shared_with_bots: false,
        pid: 48245,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ],
  },
};

export default meta;
type Story = StoryObj<typeof TerminalPanel>;

export const MultiTabShared: Story = {};
