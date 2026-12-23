import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { Composer } from './Composer';
import { mockBots, mockSlashCommands } from '@/shared/test/mock-data';

describe('Composer autocomplete popover', () => {
  it('scrolls the active option into view on arrow keys and closes on outside pointerdown', () => {
    const scrollSpy = vi.fn();
    Element.prototype.scrollIntoView = scrollSpy;

    render(
      <TooltipProvider>
        <div>
          <button type="button">Outside target</button>
          <Composer
            bots={mockBots}
            slashCommands={mockSlashCommands}
            onSend={vi.fn()}
            locale="en"
            initialValue="/"
          />
        </div>
      </TooltipProvider>,
    );

    const listbox = screen.getByRole('listbox', { name: 'Slash commands' });
    expect(listbox).toBeTruthy();

    const textarea = screen.getByRole('textbox');
    scrollSpy.mockClear();
    fireEvent.keyDown(textarea, { key: 'ArrowDown' });
    expect(scrollSpy).toHaveBeenCalledWith({ block: 'nearest' });

    // Clicking outside dismisses the slash popover
    fireEvent.pointerDown(screen.getByText('Outside target'));
    expect(screen.queryByRole('listbox', { name: 'Slash commands' })).toBeNull();
  });
});
