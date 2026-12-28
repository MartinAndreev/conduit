import type { Meta, StoryObj } from '@storybook/react';
import { Copy, FolderOpen, MoreHorizontal, Pencil, Trash2 } from 'lucide-react';
import { Button } from './button';
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuTrigger,
} from './context-menu';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from './dropdown-menu';
import { Input } from './input';
import { Popover, PopoverContent, PopoverTrigger } from './popover';

const meta: Meta = { title: 'UI Kit / Menus and popover', tags: ['autodocs'] };
export default meta;

export const Dropdown: StoryObj = {
  render: () => (
    <div className="p-6">
      <DropdownMenu defaultOpen>
        <DropdownMenuTrigger asChild>
          <Button size="icon" variant="outline" aria-label="Options">
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent className="w-56">
          <DropdownMenuItem>
            <FolderOpen /> Open <DropdownMenuShortcut>⌘O</DropdownMenuShortcut>
          </DropdownMenuItem>
          <DropdownMenuItem disabled>
            <Pencil /> Rename
          </DropdownMenuItem>
          <DropdownMenuCheckboxItem checked>Show hidden files</DropdownMenuCheckboxItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel>Viewport</DropdownMenuLabel>
          <DropdownMenuRadioGroup value="desktop">
            <DropdownMenuRadioItem value="desktop">Desktop</DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="mobile">Mobile</DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive>
            <Trash2 /> Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  ),
};

export const Context: StoryObj = {
  render: () => (
    <div className="p-6">
      <ContextMenu>
        <ContextMenuTrigger className="flex h-32 w-72 items-center justify-center rounded-lg border border-dashed border-border text-xs text-muted-foreground">
          Right-click here
        </ContextMenuTrigger>
        <ContextMenuContent className="w-48">
          <ContextMenuItem>
            <Copy /> Copy path <ContextMenuShortcut>⌥⌘C</ContextMenuShortcut>
          </ContextMenuItem>
          <ContextMenuSeparator />
          <ContextMenuItem destructive>
            <Trash2 /> Delete
          </ContextMenuItem>
        </ContextMenuContent>
      </ContextMenu>
    </div>
  ),
};

export const PopoverForm: StoryObj = {
  render: () => (
    <div className="p-6">
      <Popover defaultOpen>
        <PopoverTrigger asChild>
          <Button variant="outline">Filter</Button>
        </PopoverTrigger>
        <PopoverContent aria-label="Filter tasks" className="w-64 space-y-2 p-3">
          <p className="text-xs text-muted-foreground">Show only tasks with this text.</p>
          <Input aria-label="Text" />
        </PopoverContent>
      </Popover>
    </div>
  ),
};
