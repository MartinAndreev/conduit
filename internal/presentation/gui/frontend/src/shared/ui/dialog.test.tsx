import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmDialog } from './confirm-dialog';
import {
  Dialog,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogTitle,
  SidePanelContent,
  type DialogContentProps,
} from './dialog';

// Opened from state, not from a DialogTrigger: this is how the app opens almost all dialogs.
function Example(props: DialogContentProps) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button onClick={() => setOpen(true)}>Open</button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent {...props}>
          <DialogHeader>
            <DialogTitle>Rename bot</DialogTitle>
            <DialogCloseButton />
          </DialogHeader>
          <input aria-label="Name" />
        </DialogContent>
      </Dialog>
    </>
  );
}

const dialog = () => screen.queryByRole('dialog', { name: 'Rename bot' });
const escape = () => fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
const clickOutside = async () => {
  await new Promise((resolve) => setTimeout(resolve, 0)); // Radix starts to listen on the next tick.
  const overlay = dialog()?.parentElement as HTMLElement;
  fireEvent.pointerDown(overlay, { button: 0 });
  fireEvent.pointerUp(overlay, { button: 0 });
  fireEvent.click(overlay);
};

describe('Dialog', () => {
  it('moves focus inside and gives it back after Escape', async () => {
    render(<Example />);
    const opener = screen.getByRole('button', { name: 'Open' });
    opener.focus();
    fireEvent.click(opener);
    expect(dialog()).toContainElement(document.activeElement as HTMLElement);

    escape();
    expect(dialog()).toBeNull();
    await waitFor(() => expect(opener).toHaveFocus());
  });

  it('gives focus back to a clicked button that never had it, as in WebKit', async () => {
    render(<Example />);
    const opener = screen.getByRole('button', { name: 'Open' });
    fireEvent.pointerDown(opener);
    fireEvent.click(opener);
    expect(opener).not.toHaveFocus();

    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await waitFor(() => expect(opener).toHaveFocus());
  });

  it('keeps Tab inside', () => {
    render(<Example />);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    const last = screen.getByLabelText('Name');
    last.focus();
    fireEvent.keyDown(last, { key: 'Tab' });
    expect(screen.getByRole('button', { name: 'Close' })).toHaveFocus();
  });

  it('closes on a click outside, unless the form asks not to', async () => {
    const { unmount } = render(<Example />);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    await clickOutside();
    expect(dialog()).toBeNull();
    unmount();

    render(<Example closeOnOutsideClick={false} />);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    await clickOutside();
    expect(dialog()).toBeInTheDocument();
    escape();
    expect(dialog()).toBeNull();
  });

  it('ignores Escape and clicks outside while it must not be interrupted', async () => {
    render(<Example dismissible={false} />);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    escape();
    await clickOutside();
    expect(dialog()).toBeInTheDocument();
  });

  it('does not pass Escape on to listeners behind it', () => {
    const behind = vi.fn();
    window.addEventListener('keydown', behind);
    render(<Example />);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    escape();
    window.removeEventListener('keydown', behind);
    expect(behind).not.toHaveBeenCalled();
  });
});

describe('SidePanelContent', () => {
  function PanelExample() {
    const [open, setOpen] = useState(false);
    return (
      <>
        <button onClick={() => setOpen(true)}>Card</button>
        <Dialog open={open} onOpenChange={setOpen} modal={false}>
          <SidePanelContent>
            <DialogTitle>Rename bot</DialogTitle>
            <DialogCloseButton />
          </SidePanelContent>
        </Dialog>
      </>
    );
  }

  it('leaves the view beside it usable and closes on Escape', async () => {
    render(<PanelExample />);
    const card = screen.getByRole('button', { name: 'Card' });
    card.focus();
    fireEvent.click(card);
    expect(dialog()).not.toHaveAttribute('aria-modal');

    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.body.style.pointerEvents).not.toBe('none');
    fireEvent.pointerDown(card); // Still reachable by role, so not hidden from screen readers.
    fireEvent.click(screen.getByRole('button', { name: 'Card' }));
    expect(dialog()).toBeInTheDocument();

    escape();
    expect(dialog()).toBeNull();
    await waitFor(() => expect(card).toHaveFocus());
  });
});

describe('ConfirmDialog', () => {
  const setup = (onConfirm: () => Promise<unknown>) => {
    const onClose = vi.fn();
    render(
      <ConfirmDialog
        open
        title="Delete task?"
        description="You cannot undo this."
        confirmLabel="Delete"
        destructive
        onConfirm={onConfirm}
        onClose={onClose}
      />,
    );
    return onClose;
  };

  it('starts on Cancel and describes itself', () => {
    setup(() => Promise.resolve());
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
    expect(screen.getByRole('dialog', { name: 'Delete task?' })).toHaveAccessibleDescription('You cannot undo this.');
  });

  it('runs the action once, stays open while it runs and closes after it', async () => {
    let finish = () => {};
    const onConfirm = vi.fn(() => new Promise<void>((resolve) => (finish = resolve)));
    const onClose = setup(onConfirm);
    const button = screen.getByRole('button', { name: 'Delete' });
    fireEvent.click(button);
    fireEvent.click(button);
    escape();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onClose).not.toHaveBeenCalled();

    finish();
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it('stops a second click before the button is disabled', () => {
    const onConfirm = vi.fn(() => new Promise<void>(() => {}));
    setup(onConfirm);
    const button = screen.getByRole('button', { name: 'Delete' });
    // One act() holds back the re-render, so both clicks reach an enabled button.
    act(() => {
      button.click();
      button.click();
    });
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it('stays open after a failure and can be tried again', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    const failure = new Error('daemon is gone');
    const onConfirm = vi.fn<() => Promise<unknown>>().mockRejectedValueOnce(failure).mockResolvedValueOnce(undefined);
    const onClose = setup(onConfirm);
    const button = screen.getByRole('button', { name: 'Delete' });

    fireEvent.click(button);
    await waitFor(() => expect(log).toHaveBeenCalledWith('Confirmed action failed', failure));
    log.mockRestore();
    await waitFor(() => expect(button).toBeEnabled());
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.click(button);
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });
});
