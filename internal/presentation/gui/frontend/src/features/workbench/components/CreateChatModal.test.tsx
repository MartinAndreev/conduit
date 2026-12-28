import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { mockBots } from '@/shared/test/mock-data';
import { CreateChatModal } from './CreateChatModal';

const bots = mockBots.slice(0, 2).map((b) => ({ ...b, enabled: true, project_scope: '', excluded_projects: [] }));

function open(onCreate: () => void) {
  render(
    <CreateChatModal
      open
      projectId="proj-1"
      bots={bots}
      onClose={() => {}}
      onCreate={onCreate}
      chatDefaults={{ default_addressing: 'explicit_only' }}
    />,
  );
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Review' } });
}

describe('CreateChatModal', () => {
  it('preselects the global setting and leaves it to the daemon when untouched', async () => {
    const onCreate = vi.fn();
    open(onCreate);
    expect(screen.getByRole('radio', { name: 'Only when @mentioned' })).toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'Create Thread' }));
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].defaultAddressing).toBeUndefined();
  });

  it('sends an explicit choice for this chat', async () => {
    const onCreate = vi.fn();
    open(onCreate);
    fireEvent.click(screen.getByRole('radio', { name: 'One default bot' }));
    fireEvent.click(screen.getByRole('button', { name: 'Create Thread' }));
    await waitFor(() =>
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({ defaultAddressing: 'default_bot', defaultBotId: bots[0].id }),
      ),
    );
  });
});
