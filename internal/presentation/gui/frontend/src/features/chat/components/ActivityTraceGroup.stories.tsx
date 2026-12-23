import type { Meta, StoryObj } from '@storybook/react';
import { ActivityTraceGroup } from './ActivityTraceGroup';

const meta: Meta<typeof ActivityTraceGroup> = {
  title: 'Features/Chat/ActivityTraceGroup',
  component: ActivityTraceGroup,
  decorators: [
    (Story) => (
      <div className="max-w-2xl bg-background p-4">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof ActivityTraceGroup>;

export const ManyStepsCollapsed: Story = {
  args: {
    messageId: 'msg-1',
    entries: [
      { kind: 'tool', label: 'ToolSearch', status: 'succeeded', detail: 'Input: query="conduit"', collapsed: true },
      { kind: 'tool', label: 'Glob', status: 'failed', detail: 'Permission denied', collapsed: true },
      { kind: 'reasoning', label: 'Reasoning summary', detail: 'Checking project layout and MCP capabilities.', collapsed: true },
      { kind: 'tool', label: 'mcp__conduit__conduit_get_thread_context', status: 'succeeded', duration_ms: 42, collapsed: true },
      { kind: 'tool', label: 'mcp__conduit__conduit_notes_read', status: 'succeeded', duration_ms: 35, collapsed: true },
      { kind: 'tool', label: 'conduit_render_visual', status: 'succeeded', duration_ms: 110, collapsed: true },
    ],
  },
};
