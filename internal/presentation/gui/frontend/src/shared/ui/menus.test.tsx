import { beforeAll, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuTrigger } from './context-menu';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { HintTooltip, TooltipProvider } from './tooltip';

beforeAll(() => {
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  Element.prototype.scrollIntoView ??= () => {};
});

const press = (key: string) => fireEvent.keyDown(document.activeElement ?? document.body, { key });

describe('DropdownMenu', () => {
  it('works with the keyboard only', async () => {
    const onRename = vi.fn();
    render(
      <DropdownMenu>
        <DropdownMenuTrigger>Options</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem>Open</DropdownMenuItem>
          <DropdownMenuItem disabled>Move</DropdownMenuItem>
          <DropdownMenuItem onSelect={onRename}>Rename</DropdownMenuItem>
          <DropdownMenuCheckboxItem checked>Pinned</DropdownMenuCheckboxItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    );
    const trigger = screen.getByRole('button', { name: 'Options' });
    trigger.focus();
    press('Enter');
    await waitFor(() => expect(screen.getByRole('menuitem', { name: 'Open' })).toHaveFocus());
    expect(screen.getByRole('menuitemcheckbox', { name: 'Pinned' })).toBeChecked();

    press('ArrowDown'); // Skips the disabled item.
    await waitFor(() => expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus());
    press('Enter');
    expect(onRename).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('menu')).toBeNull();
    await waitFor(() => expect(trigger).toHaveFocus());
  });
});

describe('ContextMenu', () => {
  it('opens on right click and closes on Escape', () => {
    render(
      <ContextMenu>
        <ContextMenuTrigger>main.go</ContextMenuTrigger>
        <ContextMenuContent>
          <ContextMenuItem destructive>Delete</ContextMenuItem>
        </ContextMenuContent>
      </ContextMenu>,
    );
    fireEvent.contextMenu(screen.getByText('main.go'));
    expect(screen.getByRole('menuitem', { name: 'Delete' })).toBeInTheDocument();
    press('Escape');
    expect(screen.queryByRole('menu')).toBeNull();
  });
});

describe('Popover', () => {
  it('opens next to its button and gives focus back on Escape', async () => {
    render(
      <Popover>
        <PopoverTrigger>Filters</PopoverTrigger>
        <PopoverContent aria-label="Filter tasks">
          <input aria-label="Text" />
        </PopoverContent>
      </Popover>,
    );
    const trigger = screen.getByRole('button', { name: 'Filters' });
    fireEvent.click(trigger);
    expect(screen.getByRole('dialog', { name: 'Filter tasks' })).toBeInTheDocument();
    expect(screen.getByLabelText('Text')).toHaveFocus();

    press('Escape');
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it('does not show the hint of its button when focus comes back', async () => {
    render(
      <TooltipProvider>
        <button>Before</button>
        <Popover>
          <HintTooltip label="Filter by label or owner">
            <PopoverTrigger>Filters</PopoverTrigger>
          </HintTooltip>
          <PopoverContent>
            <input aria-label="Text" />
          </PopoverContent>
        </Popover>
      </TooltipProvider>,
    );
    const trigger = screen.getByRole('button', { name: 'Filters' });
    fireEvent.click(trigger);
    press('Escape');
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(screen.queryByRole('tooltip')).toBeNull();

    act(() => screen.getByRole('button', { name: 'Before' }).focus());
    act(() => trigger.focus()); // As with Tab.
    expect(await screen.findByRole('tooltip')).toBeInTheDocument();
  });
});
