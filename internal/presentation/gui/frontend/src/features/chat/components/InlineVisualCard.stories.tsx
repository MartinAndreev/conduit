import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { InlineVisualCard } from './InlineVisualCard';

const queryClient = new QueryClient();

const meta: Meta<typeof InlineVisualCard> = {
  title: 'Features/Chat/InlineVisualCard',
  component: InlineVisualCard,
  decorators: [
    (Story) => (
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <div className="max-w-2xl bg-background p-4">
            <Story />
          </div>
        </TooltipProvider>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof InlineVisualCard>;

export const InteractiveGrid: Story = {
  args: {
    visualId: 'vis_0123456789abcdef',
    fallbackTitle: 'Service Latency Overview',
    initialVisual: {
      id: 'vis_0123456789abcdef',
      revision: 'rev1',
      title: 'Service Latency Overview',
      kind: 'chart',
      has_local_images: false,
      size_bytes: 512,
      created_at: new Date().toISOString(),
      html: `<div style="display:grid;grid-template-columns:repeat(3,1fr);gap:12px;">
        <div style="background:var(--card);border:1px solid var(--border);border-radius:10px;padding:12px;">
          <div style="color:var(--muted-foreground);font-size:11px;">API Gateway</div>
          <div style="font-size:22px;font-weight:700;color:var(--chart-1);">18 ms</div>
        </div>
        <div style="background:var(--card);border:1px solid var(--border);border-radius:10px;padding:12px;">
          <div style="color:var(--muted-foreground);font-size:11px;">Turso DB</div>
          <div style="font-size:22px;font-weight:700;color:var(--chart-2);">4.2 ms</div>
        </div>
        <div style="background:var(--card);border:1px solid var(--border);border-radius:10px;padding:12px;">
          <div style="color:var(--muted-foreground);font-size:11px;">MCP Bridge</div>
          <div style="font-size:22px;font-weight:700;color:var(--chart-3);">1.9 ms</div>
        </div>
      </div>`,
    },
  },
};

export const IsolatedLocalGallery: Story = {
  args: {
    visualId: 'vis_fedcba9876543210',
    fallbackTitle: 'Screenshot Comparison',
    initialVisual: {
      id: 'vis_fedcba9876543210',
      revision: 'rev2',
      title: 'Screenshot Comparison',
      kind: 'gallery',
      has_local_images: true,
      size_bytes: 256,
      created_at: new Date().toISOString(),
      html: `<div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;">
        <div style="border:1px solid var(--border);border-radius:8px;padding:16px;text-align:center;">Before</div>
        <div style="border:1px solid var(--border);border-radius:8px;padding:16px;text-align:center;">After</div>
      </div>`,
    },
  },
};
