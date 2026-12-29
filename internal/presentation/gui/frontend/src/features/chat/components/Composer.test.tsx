import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { composeInChat } from '../lib/composeRequest';
import { Composer } from './Composer';
import { mockBots, mockSlashCommands } from '@/shared/test/mock-data';

describe('text from a plugin', () => {
  it('is added to what is written, also when the message box opens later, and is not sent', () => {
    const onSend = vi.fn();
    composeInChat('From the panel');
    render(
      <TooltipProvider>
        <Composer bots={mockBots} slashCommands={mockSlashCommands} onSend={onSend} locale="en" initialValue="Mine" />
      </TooltipProvider>,
    );
    expect(screen.getByRole('textbox')).toHaveValue('Mine\n\nFrom the panel');
    act(() => composeInChat('More'));
    expect(screen.getByRole('textbox')).toHaveValue('Mine\n\nFrom the panel\n\nMore');
    expect(onSend).not.toHaveBeenCalled();
  });
});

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

  it('shows ghost-text prompt suggestion, accepts it on Tab, and dismisses on Escape', () => {
    const onDismiss = vi.fn();
    render(
      <TooltipProvider>
        <Composer
          bots={mockBots}
          slashCommands={mockSlashCommands}
          onSend={vi.fn()}
          locale="en"
          suggestedPrompt="@tester run integration tests"
          onDismissSuggestion={onDismiss}
        />
      </TooltipProvider>,
    );

    expect(screen.getByText('@tester run integration tests')).toBeTruthy();
    const textarea = screen.getByRole('textbox') as HTMLTextAreaElement;

    fireEvent.keyDown(textarea, { key: 'Escape' });
    expect(onDismiss).toHaveBeenCalledTimes(1);

    fireEvent.keyDown(textarea, { key: 'Tab' });
    expect(textarea.value).toBe('@tester run integration tests');
    expect(onDismiss).toHaveBeenCalledTimes(2);
  });
});
