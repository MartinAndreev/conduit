import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Button } from './button';
import { ConfirmDialog } from './confirm-dialog';
import {
  Dialog,
  DialogClose,
  DialogCloseButton,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  SidePanelContent,
} from './dialog';
import { Input } from './input';

const meta: Meta = { title: 'UI Kit / Dialog', tags: ['autodocs'] };
export default meta;

export const Form: StoryObj = {
  render: () => (
    <div className="p-6">
      <Dialog defaultOpen>
        <DialogTrigger asChild>
          <Button>Rename bot</Button>
        </DialogTrigger>
        <DialogContent closeOnOutsideClick={false}>
          <DialogHeader>
            <DialogTitle>Rename bot</DialogTitle>
            <DialogCloseButton />
          </DialogHeader>
          <div className="space-y-3 p-5">
            <DialogDescription>The new name shows up in every thread.</DialogDescription>
            <Input autoFocus aria-label="Name" defaultValue="Coder" />
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="ghost">Cancel</Button>
              </DialogClose>
              <DialogClose asChild>
                <Button>Save</Button>
              </DialogClose>
            </DialogFooter>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  ),
};

export const Drawers: StoryObj = {
  render: () => (
    <div className="flex gap-2 p-6">
      {(['left', 'right', 'bottom'] as const).map((side) => (
        <Dialog key={side}>
          <DialogTrigger asChild>
            <Button variant="outline">Open {side}</Button>
          </DialogTrigger>
          <DialogContent side={side} size="auto" className={side === 'bottom' ? '' : 'w-[300px]'}>
            <DialogHeader className="px-3">
              <DialogTitle className="text-xs">Projects</DialogTitle>
              <DialogCloseButton />
            </DialogHeader>
            <p className="p-3 text-xs text-muted-foreground">Panel content</p>
          </DialogContent>
        </Dialog>
      ))}
    </div>
  ),
};

/** The page beside the panel stays usable. */
export const SidePanel: StoryObj = {
  render: () => (
    <div className="p-6">
      <Dialog defaultOpen modal={false}>
        <DialogTrigger asChild>
          <Button variant="outline">Open story</Button>
        </DialogTrigger>
        <SidePanelContent className="max-w-sm" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>CON-45 Shared UI kit</DialogTitle>
            <DialogCloseButton />
          </DialogHeader>
          <p className="p-5 text-xs text-muted-foreground">Panel content</p>
        </SidePanelContent>
      </Dialog>
    </div>
  ),
};

/** A darker page for pictures and other full-size content. */
export const Viewer: StoryObj = {
  render: () => (
    <Dialog defaultOpen>
      <DialogTrigger asChild>
        <Button variant="outline">Open picture</Button>
      </DialogTrigger>
      <DialogContent
        size="auto"
        aria-describedby={undefined}
        overlayClassName="bg-black/80 backdrop-blur-sm"
        className="h-[70vh] max-w-3xl"
      >
        <DialogHeader>
          <DialogTitle className="text-xs">diagram.png</DialogTitle>
          <DialogCloseButton />
        </DialogHeader>
      </DialogContent>
    </Dialog>
  ),
};

function ConfirmExample() {
  const [open, setOpen] = useState(true);
  return (
    <div className="p-6">
      <Button variant="destructive" onClick={() => setOpen(true)}>
        Delete task
      </Button>
      <ConfirmDialog
        open={open}
        title="Delete scheduled task?"
        description="Nightly dependency check will not run again."
        confirmLabel="Delete"
        destructive
        onConfirm={() => new Promise((resolve) => setTimeout(resolve, 1200))}
        onClose={() => setOpen(false)}
      />
    </div>
  );
}

export const Confirm: StoryObj = { render: () => <ConfirmExample /> };
