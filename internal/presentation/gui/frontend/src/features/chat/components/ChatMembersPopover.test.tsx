import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { mockBots } from '@/shared/test/mock-data';
import { ChatMembersPopover } from './ChatMembersPopover';

describe('ChatMembersPopover', () => {
  it('toggles group chat active bots and removes a bot from the project with Saved feedback', async () => {
    const onUpdateThreadSettings = vi.fn().mockResolvedValue(undefined);
    const onToggleBotInProject = vi.fn().mockResolvedValue(undefined);
    const enabledBots = mockBots.slice(0, 3).map((b) => ({
      ...b,
      enabled: true,
      project_scope: '',
      excluded_projects: [],
    }));

    render(
      <ChatMembersPopover
        projectId="proj-1"
        projectName="Conduit"
        bots={enabledBots}
        threadSettings={{
          project_id: 'proj-1',
          thread_id: 'thr-1',
          default_addressing: 'all',
          active_bots: enabledBots.map((b) => b.id),
          max_bot_hops: 5,
          paused: false,
        }}
        onUpdateThreadSettings={onUpdateThreadSettings}
        onToggleBotInProject={onToggleBotInProject}
      />,
    );

    const trigger = screen.getByRole('button', { name: 'Manage chat & project bots' });
    expect(trigger).toBeInTheDocument();
    fireEvent.click(trigger);

    // Toggle first bot off from this group chat
    fireEvent.click(screen.getByText(enabledBots[0].name));
    await waitFor(() => {
      expect(onUpdateThreadSettings).toHaveBeenCalledWith({
        active_bots: [enabledBots[1].id, enabledBots[2].id],
        replace_active_bots: true,
      });
    });
    expect(await screen.findByText('Saved')).toBeInTheDocument();

    // Remove second bot from the project
    fireEvent.click(screen.getByRole('button', { name: `Remove ${enabledBots[1].name} from project` }));
    await waitFor(() => {
      expect(onToggleBotInProject).toHaveBeenCalledWith(enabledBots[1], 'proj-1', false);
    });
  });

  it('switches addressing modes and flags a default bot that left the chat', async () => {
    const onUpdateThreadSettings = vi.fn().mockResolvedValue(undefined);
    const enabledBots = mockBots.slice(0, 2).map((b) => ({ ...b, enabled: true, project_scope: '', excluded_projects: [] }));

    render(
      <ChatMembersPopover
        projectId="proj-1"
        bots={enabledBots}
        threadSettings={{
          project_id: 'proj-1',
          thread_id: 'thr-1',
          default_addressing: 'default_bot',
          default_bot_id: enabledBots[0].id,
          active_bots: [enabledBots[1].id],
          max_bot_hops: 5,
          paused: false,
        }}
        onUpdateThreadSettings={onUpdateThreadSettings}
      />,
    );

    expect(screen.getByRole('img', { name: /so all bots answer/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Manage chat & project bots' }));
    expect(screen.getByText(/is not in this chat/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('radio', { name: 'Only when @mentioned' }));
    await waitFor(() =>
      expect(onUpdateThreadSettings).toHaveBeenCalledWith({
        default_addressing: 'explicit_only',
        default_bot_id: '',
      }),
    );
  });
});
