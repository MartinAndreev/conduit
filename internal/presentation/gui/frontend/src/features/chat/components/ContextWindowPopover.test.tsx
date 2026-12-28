import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { ContextWindowPopover } from './ContextWindowPopover';
import type { ConversationContextViewDTO } from '@/shared/api/types';

describe('ContextWindowPopover', () => {
  it('renders direct chat context usage with category and deferred MCP breakdown and triggers compact', () => {
    const onCompact = vi.fn();
    const ctx: ConversationContextViewDTO = {
      conversation_id: 'dm_1',
      mode: 'thread_dm',
      max_usage_percent: 69,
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
          model: { harness_id: 'claude', model_id: 'claude-opus-5-6', variant: 'high' },
          used_tokens: 275_900,
          context_limit_tokens: 400_000,
          usage_percent: 69,
          source: 'provider_report',
          breakdown_source: 'provider_report',
          auto_compact_at_tokens: 367_000,
          warm_session_active: true,
          auto_compact_threshold: 85,
          breakdown: [
            { id: 'messages', name: 'Messages', tokens: 248_800, percent: 62.2 },
            { id: 'free_space', name: 'Free space', tokens: 91_200, percent: 22.8 },
            { id: 'autocompact_buffer', name: 'Autocompact buffer', tokens: 33_000, percent: 8.3 },
            { id: 'skills', name: 'Skills', tokens: 9_200, percent: 2.3 },
            { id: 'mcp_instructions', name: 'MCP instructions', tokens: 1_600, percent: 0.4 },
            { id: 'mcp_tools', name: 'MCP tools (deferred)', tokens: 37_100, percent: 9.3, deferred: true },
            { id: 'system_tools_deferred', name: 'System tools (deferred)', tokens: 21_800, percent: 5.5, deferred: true },
          ],
        },
      ],
    };

    render(<ContextWindowPopover context={ctx} onCompact={onCompact} />);

    fireEvent.click(screen.getByRole('button', { name: /Context window/i }));
    expect(screen.getByRole('dialog', { name: 'Context window usage' })).toBeInTheDocument();
    expect(screen.getByText('275.9k/400k (69%)')).toBeInTheDocument();
    expect(screen.getByText('Messages')).toBeInTheDocument();
    expect(screen.getByText('62.2%')).toBeInTheDocument();
    expect(screen.getByText('MCP instructions')).toBeInTheDocument();
    expect(screen.getByText('Loaded on demand. Not counted in the used total.')).toBeInTheDocument();
    expect(screen.getByText('MCP tools (deferred)')).toBeInTheDocument();
    expect(screen.getByText('37.1k')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Compact now/i }));
    expect(onCompact).toHaveBeenCalledWith(undefined);
  });

  it('renders per-agent rows in group chats, expands agent breakdown, and triggers targeted compact', () => {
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
          model: { harness_id: 'claude', model_id: 'claude-opus-5-6' },
          used_tokens: 304_800,
          context_limit_tokens: 400_000,
          usage_percent: 76.2,
          source: 'provider_report',
          breakdown_source: 'provider_report',
          warm_session_active: true,
          auto_compact_threshold: 85,
          breakdown: [
            { id: 'messages', name: 'Messages', tokens: 260_000, percent: 65.0 },
            { id: 'mcp_tools', name: 'MCP tools (deferred)', tokens: 37_100, percent: 9.3, deferred: true },
          ],
        },
        {
          bot_id: 'reviewer',
          bot_name: 'Kyle',
          handle: '@reviewer',
          model: { harness_id: 'antigravity', model_id: 'gemini-neon' },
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

    // Expand @backend row to see its deferred MCP tools breakdown.
    fireEvent.click(screen.getByText('@backend'));
    expect(screen.getByText('MCP tools (deferred)')).toBeInTheDocument();
    expect(screen.getByText('37.1k')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Compact context for @backend' }));
    expect(onCompact).toHaveBeenCalledWith('backend');

    fireEvent.click(screen.getByRole('button', { name: /Compact all/i }));
    expect(onCompact).toHaveBeenCalledWith(undefined);
  });

  it('opens on hover without taking the cursor from the message box, and a click pins it', () => {
    vi.useFakeTimers();
    try {
      render(
        <>
          <textarea aria-label="Message" />
          <ContextWindowPopover context={null} />
        </>,
      );
      const message = screen.getByLabelText('Message');
      const trigger = screen.getByRole('button', { name: /Context window/i });
      const popover = () => screen.queryByRole('dialog', { name: 'Context window usage' });
      const settle = () => act(() => void vi.advanceTimersByTime(300));
      message.focus();

      fireEvent.mouseEnter(trigger);
      expect(popover()).toBeInTheDocument();
      expect(message).toHaveFocus();
      fireEvent.mouseLeave(trigger);
      settle();
      expect(popover()).toBeNull();
      expect(message).toHaveFocus();

      fireEvent.mouseEnter(trigger);
      fireEvent.click(trigger);
      fireEvent.mouseLeave(trigger);
      settle();
      expect(popover()).toBeInTheDocument();
      fireEvent.click(trigger);
      expect(popover()).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });
});
