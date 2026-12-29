import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { mockBots } from '@/shared/test/mock-data';
import { AddressingFields } from './AddressingFields';

const bots = mockBots.slice(0, 3);

describe('AddressingFields', () => {
  it('offers the three modes and picks a member when default bot is chosen', () => {
    const onChange = vi.fn();
    render(
      <AddressingFields bots={bots} memberIds={[bots[1].id]} value={{ mode: 'all', botId: '' }} onChange={onChange} />,
    );
    fireEvent.click(screen.getByRole('radio', { name: 'One default bot' }));
    expect(onChange).toHaveBeenLastCalledWith({ mode: 'default_bot', botId: bots[1].id });
    fireEvent.click(screen.getByRole('radio', { name: 'Only when @mentioned' }));
    expect(onChange).toHaveBeenLastCalledWith({ mode: 'explicit_only', botId: '' });
  });

  it('warns about a default bot outside the chat without selecting another one', () => {
    render(
      <AddressingFields
        bots={bots}
        memberIds={[bots[1].id]}
        value={{ mode: 'default_bot', botId: bots[0].id }}
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByText(/is not in this chat, so all bots answer/)).toBeInTheDocument();
    expect(screen.queryByText(bots[1].name)).not.toBeInTheDocument();
  });
});
