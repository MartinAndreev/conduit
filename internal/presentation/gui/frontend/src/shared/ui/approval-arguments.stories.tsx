import type { Meta, StoryObj } from '@storybook/react';
import { ApprovalArguments } from './approval-arguments';

const meta: Meta<typeof ApprovalArguments> = {
  title: 'UI Kit / ApprovalArguments',
  component: ApprovalArguments,
  args: { locale: 'en' },
};

export default meta;
type Story = StoryObj<typeof ApprovalArguments>;

export const PluginQuery: Story = {
  args: {
    card: {
      tool_name: 'plugin__acme_database__execute',
      canonical_args_json: JSON.stringify({
        connection: 'Staging',
        limit: 10,
        sql: "UPDATE users\nSET active = false\nWHERE last_login < '2025-01-01';",
      }),
    },
  },
};
export const LongQuery: Story = {
  args: {
    card: {
      tool_name: 'plugin__acme_database__execute',
      canonical_args_json: JSON.stringify({
        sql: Array.from({ length: 60 }, (_, i) => `DELETE FROM events WHERE day = ${i};`).join('\n'),
      }),
    },
  },
};
export const ConduitTool: Story = {
  args: { card: { tool_name: 'conduit_pm_update', canonical_args_json: '{"status":"done","story_id":"CON-1"}' } },
};
