import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { mockBots } from '@/shared/test/mock-data';
import { GroupChatDefaultsSection } from './GroupChatDefaultsSection';

describe('GroupChatDefaultsSection', () => {
  it('shows the stored setting and saves a new one', async () => {
    const request = vi.fn(async (_method: string, _path: string, body?: unknown) => body ?? { default_addressing: 'all' });
    render(
      <QueryClientProvider client={new QueryClient()}>
        <GroupChatDefaultsSection
          transport={{ request } as unknown as DaemonTransport}
          bots={mockBots}
          locale="en"
        />
      </QueryClientProvider>,
    );
    const explicit = screen.getByRole('radio', { name: 'Only when @mentioned' });
    await waitFor(() => expect(explicit).not.toBeDisabled());
    fireEvent.click(explicit);
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('PUT', '/api/v1/chat/defaults', {
        default_addressing: 'explicit_only',
        default_bot_id: undefined,
      }),
    );
    await waitFor(() => expect(explicit).toBeChecked());
  });
});
