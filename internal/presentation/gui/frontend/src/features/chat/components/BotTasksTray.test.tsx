import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { BotTasksTray } from './BotTasksTray';
import { mockBots } from '@/shared/test/mock-data';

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
});
