import type { Meta, StoryObj } from '@storybook/react';
import { ContextWindowPopover } from './ContextWindowPopover';

const meta: Meta<typeof ContextWindowPopover> = {
  title: 'Chat/ContextWindowPopover',
  component: ContextWindowPopover,
  decorators: [
    (Story) => (
      <div className="flex min-h-[320px] items-end p-8 bg-background">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof ContextWindowPopover>;

export const DirectChat: Story = {
  args: {
    context: {
      conversation_id: 'home_1',
      mode: 'global_home',
      max_usage_percent: 20.5,
      total_messages: 18,
      uncompacted_messages: 10,
      compacted_through_seq: 8,
      auto_compact_enabled: true,
      auto_compact_threshold: 85,
      bots: [
        {
          bot_id: 'architect',
          bot_name: 'Architect',
          handle: '@architect',
          model: { harness_id: 'antigravity', model_id: 'gemini-3-pro', variant: 'high' },
          used_tokens: 205_300,
          context_limit_tokens: 1_000_000,
          usage_percent: 20.5,
          source: 'provider_usage',
          warm_session_active: true,
          auto_compact_threshold: 85,
        },
      ],
    },
    onCompact: () => {},
  },
};

export const GroupChatMultiAgent: Story = {
  args: {
    context: {
      conversation_id: 'grp_1',
      mode: 'group',
      max_usage_percent: 76.2,
      total_messages: 32,
      uncompacted_messages: 14,
      compacted_through_seq: 18,
      auto_compact_enabled: true,
      auto_compact_threshold: 85,
      bots: [
        {
          bot_id: 'backend',
          bot_name: 'Backend',
          handle: '@backend',
          model: { harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'high' },
          used_tokens: 152_400,
          context_limit_tokens: 200_000,
          usage_percent: 76.2,
          source: 'provider_usage',
          warm_session_active: true,
          auto_compact_threshold: 85,
        },
        {
          bot_id: 'frontend',
          bot_name: 'Frontend',
          handle: '@frontend',
          model: { harness_id: 'codex', model_id: 'gpt-5.3-codex', variant: 'medium' },
          used_tokens: 94_000,
          context_limit_tokens: 400_000,
          usage_percent: 23.5,
          source: 'provider_usage',
          warm_session_active: true,
          auto_compact_threshold: 85,
        },
        {
          bot_id: 'reviewer',
          bot_name: 'Kyle',
          handle: '@reviewer',
          model: { harness_id: 'antigravity', model_id: 'gemini-3-pro', variant: 'high' },
          used_tokens: 42_000,
          context_limit_tokens: 1_000_000,
          usage_percent: 4.2,
          source: 'estimated',
          warm_session_active: false,
          auto_compact_threshold: 85,
        },
      ],
    },
    onCompact: () => {},
  },
};
