import type { Meta, StoryObj } from '@storybook/react';
import { MessageSquare } from 'lucide-react';
import { Button } from './button';
import { Callout } from './callout';
import { Card } from './card';
import { EmptyState } from './empty-state';
import { LoadingState, Spinner } from './spinner';

const meta: Meta = { title: 'UI Kit / Feedback and cards', tags: ['autodocs'] };
export default meta;

export const Callouts: StoryObj = {
  render: () => (
    <div className="w-96 space-y-3 p-6">
      <Callout>The remote daemon keeps working when you close the app.</Callout>
      <Callout tone="success" onDismiss={() => {}}>
        Project created.
      </Callout>
      <Callout tone="warning" title="Could not load comments">
        Linear did not answer in time.
      </Callout>
      <Callout
        tone="danger"
        action={
          <Button size="sm" variant="outline">
            Create folder &amp; retry
          </Button>
        }
      >
        The folder does not exist.
      </Callout>
      <Card padding="none" className="overflow-hidden">
        <div className="px-3 py-2 text-xs font-medium">Panel header</div>
        <Callout tone="danger" variant="banner" className="border-t" onDismiss={() => {}}>
          A banner takes the whole width.
        </Callout>
        <div className="p-3 text-xs text-muted-foreground">Panel content</div>
      </Card>
    </div>
  ),
};

export const Loading: StoryObj = {
  render: () => (
    <div className="w-80 space-y-4 p-6">
      <div className="flex items-center gap-3">
        <Spinner size="sm" />
        <Spinner />
        <Spinner size="lg" />
        <Spinner size="xl" />
      </div>
      <Button size="sm" disabled>
        <Spinner /> Saving…
      </Button>
      <Card padding="none">
        <LoadingState>Loading story…</LoadingState>
      </Card>
    </div>
  ),
};

export const Empty: StoryObj = {
  render: () => (
    <div className="w-80 space-y-4 p-6">
      <EmptyState>No enabled bots available.</EmptyState>
      <EmptyState bordered>No comments yet.</EmptyState>
      <EmptyState
        bordered
        icon={<MessageSquare />}
        title="No chats"
        action={
          <Button size="sm" variant="outline">
            New chat
          </Button>
        }
      >
        Start one with the bots in this project.
      </EmptyState>
    </div>
  ),
};

export const Cards: StoryObj = {
  render: () => (
    <div className="w-80 p-6">
      <Card className="space-y-2 text-xs">
        <div className="font-medium">Surface</div>
        <Card variant="inset" padding="md">
          Inset, inside a dialog or another card
        </Card>
      </Card>
    </div>
  ),
};
