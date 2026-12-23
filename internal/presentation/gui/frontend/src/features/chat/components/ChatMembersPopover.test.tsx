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
    expect(trigger).toHaveTextContent('Members (3)');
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
});
