import type { Meta, StoryObj } from '@storybook/react';
import { LinkActionsProvider } from '@/shared/lib/linkActions';
import { SmartLink } from './link-hover-popover';

const meta: Meta<typeof SmartLink> = {
  title: 'Shared/SmartLink',
  component: SmartLink,
  decorators: [
    (Story) => (
      <LinkActionsProvider
        value={{
          workspaceRoots: ['/Users/dev/conduit-go'],
          onOpenFileInEditor: () => {},
          onOpenInConduitBrowser: () => {},
          onOpenLinkSettings: () => {},
        }}
      >
        <div className="flex min-h-[260px] items-center justify-center bg-background p-12 text-sm text-foreground">
          <Story />
        </div>
      </LinkActionsProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof SmartLink>;

export const LocalFileLink: Story = {
  args: {
    href: 'file:///Users/dev/conduit-go/internal/app/chat/service.go#L42-L58',
    children: 'service.go#L42-L58',
  },
};

export const WebLink: Story = {
  args: {
    href: 'https://github.com/MartinAndreev/conduit/pull/51',
    children: 'PR #51',
  },
};
