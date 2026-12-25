import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { ContextWindowPopover } from './ContextWindowPopover';
import type { ConversationContextViewDTO } from '@/shared/api/types';

describe('ContextWindowPopover', () => {
  it('renders direct chat context usage and triggers conversation compact', () => {
    const onCompact = vi.fn();
    const ctx: ConversationContextViewDTO = {
      conversation_id: 'dm_1',
      mode: 'thread_dm',
      max_usage_percent: 20.5,
      total_messages: 14,
      uncompacted_messages: 6,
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
    };

    render(<ContextWindowPopover context={ctx} onCompact={onCompact} />);

    fireEvent.click(screen.getByRole('button', { name: /Context window/i }));
    expect(screen.getByRole('dialog', { name: 'Context window usage' })).toBeInTheDocument();
    expect(screen.getByText('205k/1M (21%)')).toBeInTheDocument();
    expect(screen.getByText('Measured from the last response.')).toBeInTheDocument();
    expect(screen.getByText('Auto-compacts at 85%')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Compact now/i }));
    expect(onCompact).toHaveBeenCalledWith(undefined);
  });

  it('renders per-agent rows in group chats and triggers targeted agent compact or compact all', () => {
    const onCompact = vi.fn();
    const ctx: ConversationContextViewDTO = {
      conversation_id: 'grp_1',
      mode: 'group',
      max_usage_percent: 76.2,
      total_messages: 30,
      uncompacted_messages: 12,
      compacted_through_seq: 18,
      auto_compact_enabled: true,
      auto_compact_threshold: 85,
      bots: [
        {
          bot_id: 'backend',
          bot_name: 'Backend',
          handle: '@backend',
          model: { harness_id: 'claude', model_id: 'claude-opus-4-6' },
          used_tokens: 152_400,
          context_limit_tokens: 200_000,
          usage_percent: 76.2,
          source: 'provider_usage',
          warm_session_active: true,
          auto_compact_threshold: 85,
        },
        {
          bot_id: 'reviewer',
          bot_name: 'Kyle',
          handle: '@reviewer',
          model: { harness_id: 'antigravity', model_id: 'gemini-3-pro' },
          used_tokens: 42_000,
          context_limit_tokens: 1_000_000,
          usage_percent: 4.2,
          source: 'estimated',
          warm_session_active: false,
          auto_compact_threshold: 85,
        },
      ],
    };

    render(<ContextWindowPopover context={ctx} onCompact={onCompact} />);
    fireEvent.click(screen.getByRole('button', { name: /Context window/i }));

    expect(screen.getByText('@backend')).toBeInTheDocument();
    expect(screen.getByText('@reviewer')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Compact context for @backend' }));
    expect(onCompact).toHaveBeenCalledWith('backend');

    fireEvent.click(screen.getByRole('button', { name: /Compact all/i }));
    expect(onCompact).toHaveBeenCalledWith(undefined);
  });
});
