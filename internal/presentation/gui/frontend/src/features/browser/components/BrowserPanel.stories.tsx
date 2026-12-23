import type { Meta, StoryObj } from '@storybook/react';
import { BrowserPanel } from './BrowserPanel';
import type { BrowserLogsSnapshotDTO, BrowserTabDTO } from '@/shared/api/types';

const meta: Meta<typeof BrowserPanel> = {
  title: 'Features / Browser / BrowserPanel',
  component: BrowserPanel,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof BrowserPanel>;

const mockTabs: BrowserTabDTO[] = [
  {
    id: 'btab_1',
    project_id: 'proj_conduit',
    profile_key: 'proj_conduit',
    title: 'Vite Dev — localhost:5173',
    url: 'http://localhost:5173',
    status: 'ready',
    loading: false,
    can_go_back: true,
    can_go_forward: false,
    viewport_width: 1280,
    viewport_height: 800,
    shared_with_bots: true,
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
  },
  {
    id: 'btab_2',
    project_id: 'proj_conduit',
    profile_key: 'proj_conduit',
    title: 'GitHub · Conduit',
    url: 'https://github.com/MartinAndreev/conduit',
    status: 'ready',
    loading: false,
    can_go_back: false,
    can_go_forward: false,
    viewport_width: 1280,
    viewport_height: 800,
    shared_with_bots: true,
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
  },
];

const mockLogs: BrowserLogsSnapshotDTO = {
  tab_id: 'btab_1',
  url: 'http://localhost:5173',
  total_redactions: 2,
  console: [
    {
      seq: 1,
      level: 'info',
      text: '[vite] connected.',
      source: 'console',
      timestamp: new Date().toISOString(),
    },
    {
      seq: 2,
      level: 'error',
      text: 'Auth failed with token [REDACTED]',
      source: 'console',
      redaction_count: 1,
      timestamp: new Date().toISOString(),
    },
  ],
  network: [
    {
      seq: 1,
      request_id: 'req_1',
      method: 'GET',
      url: 'http://localhost:5173/api/v1/health',
      status: 200,
      redaction_count: 1,
      timestamp: new Date().toISOString(),
    },
  ],
};

export const EmptyLauncher: Story = {
  render: () => (
    <div className="h-[560px] border border-border rounded-lg overflow-hidden">
      <BrowserPanel projectId="proj_conduit" />
    </div>
  ),
};

export const MultiTabActive: Story = {
  render: () => (
    <div className="h-[560px] border border-border rounded-lg overflow-hidden">
      <BrowserPanel projectId="proj_conduit" mockTabs={mockTabs} mockLogs={mockLogs} />
    </div>
  ),
};
