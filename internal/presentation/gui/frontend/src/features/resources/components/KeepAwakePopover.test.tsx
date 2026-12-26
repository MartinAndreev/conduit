import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { KeepAwakePopover } from './KeepAwakePopover';

function renderWithQuery(ui: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

describe('KeepAwakePopover', () => {
  it('opens from coffee cup button, displays live Agent · Active status, and updates mode & screen toggle', () => {
    const onUpdate = vi.fn();
    renderWithQuery(
      <KeepAwakePopover
        mockStatus={{
          mode: 'agent',
          keep_screen_on: false,
          active: true,
          active_work_count: 2,
          status_label: 'Agent · Active',
          backend: 'caffeinate',
          supported: true,
          updated_at: '2026-12-26T00:00:00Z',
        }}
        onUpdateOverride={onUpdate}
      />,
    );

    const trigger = screen.getByRole('button', { name: /Keep computer awake: Agent · Active/i });
    fireEvent.click(trigger);

    expect(screen.getByRole('dialog', { name: 'Keep computer awake' })).toBeInTheDocument();
    expect(screen.getByText('Agent · Active')).toBeInTheDocument();
    expect(screen.getByText('2 active tasks')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('radio', { name: 'On' }));
    expect(onUpdate).toHaveBeenCalledWith({ mode: 'on' });

    fireEvent.click(screen.getByRole('switch', { name: 'Keep the screen on' }));
    expect(onUpdate).toHaveBeenCalledWith({ keep_screen_on: true });
  });

  it('disables Keep the screen on toggle when mode is Off', () => {
    renderWithQuery(
      <KeepAwakePopover
        initialOpen
        mockStatus={{
          mode: 'off',
          keep_screen_on: false,
          active: false,
          active_work_count: 0,
          status_label: 'Off · Inactive',
          backend: 'caffeinate',
          supported: true,
          updated_at: '2026-12-26T00:00:00Z',
        }}
      />,
    );

    expect(screen.getByText('Off · Inactive')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Keep the screen on' })).toBeDisabled();
  });
});
