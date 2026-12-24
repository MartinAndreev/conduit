// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NewChatTabPopover } from './NewChatTabPopover';
import type { EffectiveBotProfile } from '@/shared/api/types';

const baseProfile = {
  soul: '',
  primary_source: 'builtin' as const,
  has_repo_override: false,
  effective_capabilities: [],
  workspace_writable: false,
};

const BOTS: EffectiveBotProfile[] = [
  {
    ...baseProfile,
    id: 'architect',
    name: 'Architect',
    handle: '@architect',
    role: 'architect',
    enabled: true,
  },
  {
    ...baseProfile,
    id: 'kyle',
    name: 'Kyle',
    handle: '@kyle',
    role: 'reviewer',
    enabled: true,
  },
  {
    ...baseProfile,
    id: 'coder',
    name: 'Coder',
    handle: '@coder',
    role: 'coder',
    enabled: true,
  },
];

describe('NewChatTabPopover', () => {
  it('opens a 1:1 Private DM when 1 bot is selected', async () => {
    const onOpenDM = vi.fn();
    const onCreateMultiBotChat = vi.fn();

    render(
      <NewChatTabPopover
        bots={BOTS}
        onOpenDM={onOpenDM}
        onCreateMultiBotChat={onCreateMultiBotChat}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /new chat tab/i }));
    fireEvent.click(screen.getByText('Kyle'));
    fireEvent.click(screen.getByRole('button', { name: /DM Kyle/i }));

    await waitFor(() => {
      expect(onOpenDM).toHaveBeenCalledWith('kyle');
    });
    expect(onCreateMultiBotChat).not.toHaveBeenCalled();
  });

  it('creates an in-thread multi-bot group chat when 2+ bots are selected', async () => {
    const onOpenDM = vi.fn();
    const onCreateMultiBotChat = vi.fn().mockResolvedValue(undefined);

    render(
      <NewChatTabPopover
        bots={BOTS}
        onOpenDM={onOpenDM}
        onCreateMultiBotChat={onCreateMultiBotChat}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /new chat tab/i }));
    fireEvent.click(screen.getByText('Architect'));
    fireEvent.click(screen.getByText('Kyle'));

    const nameInput = screen.getByPlaceholderText('Architect, Kyle');
    fireEvent.change(nameInput, { target: { value: 'Design Review' } });
    fireEvent.click(screen.getByRole('button', { name: /Start Group \(2\)/i }));

    await waitFor(() => {
      expect(onCreateMultiBotChat).toHaveBeenCalledWith('Design Review', ['architect', 'kyle']);
    });
    expect(onOpenDM).not.toHaveBeenCalled();
  });
});
