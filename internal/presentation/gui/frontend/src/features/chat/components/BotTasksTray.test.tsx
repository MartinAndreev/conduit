import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { BotTasksTray } from './BotTasksTray';
import { mockBots } from '@/shared/test/mock-data';
import type { ObservedBotTask } from '../hooks/useBotTurnActivity';

const command = (id: string, status: ObservedBotTask['status']): ObservedBotTask => ({
  taskId: id,
  conversationId: 'c1',
  botId: 'coder',
  kind: 'background_command',
  title: `command ${id}`,
  status,
  startedAt: 1,
  completedAt: status === 'running' ? undefined : 2,
});

describe('BotTasksTray (CON-31)', () => {
  it('renders running subagents and background commands and lets user clear completed tasks', () => {
    const onClear = vi.fn();
    render(
      <BotTasksTray
        bots={mockBots}
        onClearCompleted={onClear}
        tasks={[
          {
            taskId: 't1',
            conversationId: 'c1',
            botId: 'coder',
            kind: 'subagent',
            title: 'Codebase Researcher',
            detail: 'Inspect auth middleware',
            status: 'running',
            startedAt: Date.now() - 4000,
          },
          {
            taskId: 't2',
            conversationId: 'c1',
            botId: 'coder',
            kind: 'background_command',
            title: 'Run race tests',
            detail: 'ok internal/watchers',
            status: 'completed',
            startedAt: Date.now() - 9000,
            completedAt: Date.now() - 2000,
          },
        ]}
      />,
    );

    expect(screen.getByLabelText('Live subagents and background tasks')).toBeInTheDocument();
    expect(screen.getByText('1 running')).toBeInTheDocument();
    expect(screen.getByText('1 done')).toBeInTheDocument();
    expect(screen.getByText('Codebase Researcher')).toBeInTheDocument();
    expect(screen.getByText('Run race tests')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Clear completed tasks/i }));
    expect(onClear).toHaveBeenCalledTimes(1);
  });

  it('stays open between short commands and closes when the turn ends', () => {
    const tray = (tasks: ObservedBotTask[], working: boolean) => (
      <BotTasksTray bots={mockBots} tasks={tasks} working={working} />
    );
    const { rerender } = render(tray([command('a', 'running')], true));
    expect(screen.getByText('command a')).toBeInTheDocument();

    rerender(tray([command('a', 'completed')], true));
    expect(screen.getByText('command a')).toBeInTheDocument();

    rerender(tray([command('a', 'completed'), command('b', 'running')], true));
    expect(screen.getByText('command b')).toBeInTheDocument();

    rerender(tray([command('a', 'completed'), command('b', 'completed')], false));
    expect(screen.queryByText('command b')).not.toBeInTheDocument();

    // The next turn opens it only once it runs something.
    rerender(tray([command('b', 'completed')], true));
    expect(screen.queryByText('command b')).not.toBeInTheDocument();
  });

  it('stays closed when the user closed it during a turn', () => {
    const { rerender } = render(<BotTasksTray bots={mockBots} working tasks={[command('a', 'running')]} />);
    fireEvent.click(screen.getByRole('button', { name: /Subagents & Background Tasks/ }));
    rerender(<BotTasksTray bots={mockBots} working tasks={[command('a', 'completed'), command('b', 'running')]} />);
    expect(screen.queryByText('command b')).not.toBeInTheDocument();
  });
});
