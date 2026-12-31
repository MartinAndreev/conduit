import type { Meta, StoryObj } from '@storybook/react';
import { UsageStatusBar } from './UsageStatusBar';

const now = Date.now();
const in5h = new Date(now + 4 * 3600 * 1000 + 50 * 60 * 1000).toISOString();
const in2d20h = new Date(now + (2 * 86400 + 20 * 3600) * 1000).toISOString();
const in3d10h = new Date(now + (3 * 86400 + 10 * 3600) * 1000).toISOString();
const updated = new Date(now - 2 * 60 * 1000).toISOString();

const meta: Meta<typeof UsageStatusBar> = {
  title: 'Workbench / UsageStatusBar',
  component: UsageStatusBar,
  tags: ['autodocs'],
  args: {
    windowKind: 'month',
    wsState: 'connected',
    wsCursor: 42,
    activeBranch: 'feature/con-10-workbench-polish',
    onChangeWindow: () => {},
    onRefresh: () => new Promise((resolve) => setTimeout(resolve, 1500)),
    onOpenSettings: () => {},
    quota: {
      window: 'month',
      summaries: [
        {
          harness_id: 'claude',
          installed: true,
          plan_type: 'max',
          used_percent: 23,
          primary_resets_at: in2d20h,
          updated_at: updated,
          event_count: 1291,
          input_tokens: 2920,
          output_tokens: 1_692_086,
          cache_read_tokens: 215_693_403,
          cache_write_tokens: 6_422_627,
          cost_micro_usd: 0,
          duration_ms: 0,
          hop_count: 0,
          error_count: 0,
          source: 'local_cli',
          windows: [
            { id: '5h', label: '5h', used_percent: 3, resets_at: in5h, event_count: 14, input_tokens: 4200, output_tokens: 18900 },
            { id: 'weekly', label: 'Weekly', used_percent: 23, resets_at: in2d20h, event_count: 412, input_tokens: 2920, output_tokens: 940000 },
          ],
        },
        {
          harness_id: 'codex',
          installed: true,
          plan_type: 'prolite',
          used_percent: 22,
          primary_resets_at: in3d10h,
          credits_balance: 217.11,
          updated_at: updated,
          event_count: 423,
          input_tokens: 48_223_407,
          output_tokens: 189_579,
          cache_read_tokens: 47_021_878,
          cache_write_tokens: 0,
          cost_micro_usd: 0,
          duration_ms: 0,
          hop_count: 0,
          error_count: 0,
          source: 'local_cli',
          windows: [
            { id: '5h', label: '5h', used_percent: 4, resets_at: in5h, event_count: 12 },
            { id: 'weekly', label: 'Weekly', used_percent: 22, resets_at: in3d10h, event_count: 142, input_tokens: 18_400_000, output_tokens: 92_000 },
          ],
        },
        {
          harness_id: 'antigravity',
          installed: true,
          updated_at: updated,
          event_count: 0,
          input_tokens: 0,
          output_tokens: 0,
          cache_read_tokens: 0,
          cache_write_tokens: 0,
          cost_micro_usd: 0,
          duration_ms: 0,
          hop_count: 0,
          error_count: 0,
          source: 'local_cli',
        },
        {
          harness_id: 'opencode',
          installed: true,
          updated_at: updated,
          event_count: 68,
          input_tokens: 142_000,
          output_tokens: 48_000,
          cache_read_tokens: 820_000,
          cache_write_tokens: 14_000,
          cost_micro_usd: 0,
          duration_ms: 0,
          hop_count: 0,
          error_count: 0,
          source: 'local_cli',
          windows: [
            { id: '5h', label: '5h', event_count: 6, input_tokens: 12000, output_tokens: 4500 },
            { id: 'weekly', label: 'Weekly', event_count: 68, input_tokens: 142000, output_tokens: 48000 },
          ],
        },
      ],
    },
  },
};

export default meta;
type Story = StoryObj<typeof UsageStatusBar>;

export const Default: Story = {
  render: (args) => (
    <div className="flex h-[460px] flex-col justify-end bg-background">
      <UsageStatusBar {...args} />
    </div>
  ),
};
