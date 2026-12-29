import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { CreateProjectModal } from './CreateProjectModal';
import type { EffectiveBotProfile } from '@/shared/api/types';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class ResizeObserver {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

function makeBot(id: string, name: string, enabled = true): EffectiveBotProfile {
  return {
    id,
    name,
    handle: `@${id}`,
    role: 'implementer',
    avatar: name.slice(0, 2).toUpperCase(),
    enabled,
    soul: '',
    primary_source: 'builtin',
    has_repo_override: false,
    effective_capabilities: [],
    workspace_writable: true,
    mapping: { harness: 'claude', model: 'sonnet' },
  };
}

describe('CreateProjectModal', () => {
  const bots = [makeBot('kyle', 'Kyle'), makeBot('backend', 'Backend'), makeBot('disabled', 'Disabled', false)];

  it('submits selected folder, optional name, bot subset, and advanced flags', async () => {
    const onCreate = vi.fn().mockResolvedValue({ projectName: 'My App' });
    const onClose = vi.fn();

    render(
      <CreateProjectModal
        open
        bots={bots}
        onClose={onClose}
        onCreate={onCreate}
        onPickDirectory={async () => '/Users/dev/my-app'}
      />,
    );

    // Browse fills the folder path
    fireEvent.click(screen.getByRole('button', { name: 'Choose' }));
    await waitFor(() => {
      expect(screen.getByLabelText('Project folder')).toHaveValue('/Users/dev/my-app');
    });

    // Uncheck Backend bot
    fireEvent.click(screen.getByRole('checkbox', { name: /Backend/i }));

    // Open Advanced and enable createIfMissing + initGit
    fireEvent.click(screen.getByRole('button', { name: /Advanced/i }));
    fireEvent.click(screen.getByRole('switch', { name: 'Create folder if missing' }));
    fireEvent.click(screen.getByRole('switch', { name: 'Initialize Git repository' }));

    fireEvent.click(screen.getByRole('button', { name: /Create/i }));

    await waitFor(() => {
      expect(onCreate).toHaveBeenCalledWith({
        path: '/Users/dev/my-app',
        name: undefined,
        selectedBotIds: ['kyle'],
        initialThreadTitle: 'General',
        createIfMissing: true,
        initGit: true,
      });
    });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('offers 1-click Create folder & retry when directory is missing', async () => {
    const onCreate = vi
      .fn()
      .mockRejectedValueOnce(new Error('resolve project directory: stat /tmp/new-proj: no such file or directory'))
      .mockResolvedValueOnce({ projectName: 'new-proj' });
    const onClose = vi.fn();

    render(<CreateProjectModal open bots={bots} onClose={onClose} onCreate={onCreate} />);

    fireEvent.change(screen.getByLabelText('Project folder'), { target: { value: '/tmp/new-proj' } });
    fireEvent.click(screen.getByRole('button', { name: /Create/i }));

    const retryBtn = await screen.findByRole('button', { name: /Create folder & retry/i });
    fireEvent.click(retryBtn);

    await waitFor(() => {
      expect(onCreate).toHaveBeenCalledTimes(2);
      expect(onCreate.mock.calls[1][0].createIfMissing).toBe(true);
    });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('keeps modal open and shows notice when Create more is enabled', async () => {
    const onCreate = vi.fn().mockResolvedValue({ projectName: 'Alpha' });
    const onClose = vi.fn();

    render(<CreateProjectModal open bots={bots} onClose={onClose} onCreate={onCreate} />);

    fireEvent.click(screen.getByRole('switch', { name: 'Create more' }));
    fireEvent.change(screen.getByLabelText('Project folder'), { target: { value: '/tmp/alpha' } });
    fireEvent.click(screen.getByRole('button', { name: /Create/i }));

    expect(await screen.findByText(/Added "Alpha"/i)).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByLabelText('Project folder')).toHaveValue('');
  });

  it('preselects the global default bot for the initial thread', () => {
    render(
      <CreateProjectModal
        open
        bots={bots}
        onClose={() => {}}
        onCreate={vi.fn()}
        chatDefaults={{ default_addressing: 'default_bot', default_bot_id: 'backend' }}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: /advanced/i }));
    expect(screen.getByRole('radio', { name: 'One default bot' })).toBeChecked();
    expect(screen.getByRole('button', { name: 'Default bot' })).toHaveTextContent('Backend');
  });
});
