import React from 'react';
import type { Preview } from '@storybook/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '../src/shared/ui/tooltip';
import { createAppQueryClient } from '../src/shared/lib/query-client';
import '../src/app/index.css';

const preview: Preview = {
  parameters: {
    layout: 'fullscreen',
    backgrounds: {
      default: 'conduit-dark',
      values: [
        { name: 'conduit-dark', value: '#11141a' },
        { name: 'conduit-panel', value: '#161b24' },
      ],
    },
    viewport: {
      viewports: {
        desktopWide: { name: 'Desktop 1440', styles: { width: '1440px', height: '900px' } },
        desktopCompact: { name: 'Desktop 1024', styles: { width: '1024px', height: '720px' } },
        narrowWindow: { name: 'Compact 720', styles: { width: '720px', height: '760px' } },
      },
    },
  },
  decorators: [
    (Story) => {
      const queryClient = React.useMemo(() => createAppQueryClient(), []);
      return (
        <QueryClientProvider client={queryClient}>
          <TooltipProvider delayDuration={200}>
            <div className="dark min-h-screen w-full bg-background text-foreground">
              <Story />
            </div>
          </TooltipProvider>
        </QueryClientProvider>
      );
    },
  ],
};

export default preview;
