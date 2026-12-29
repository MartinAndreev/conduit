import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { DaemonTransport } from '@/shared/api/http';
import { AttachmentList } from './AttachmentList';

it('opens a picture in a dialog and gives focus back to its thumbnail', async () => {
  const transport = {
    fetchBlob: () => Promise.resolve(new Blob(['x'], { type: 'image/png' })),
  } as unknown as DaemonTransport;
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AttachmentList
        transport={transport}
        attachments={[
          {
            id: 'a1',
            conversation_id: 'c1',
            file_name: 'diagram.png',
            media_type: 'image/png',
            kind: 'image',
            size_bytes: 2048,
            created_at: '2026-12-28T00:00:00Z',
          },
        ]}
      />
    </QueryClientProvider>,
  );
  const thumbnail = await screen.findByTitle('Open diagram.png');
  thumbnail.focus();
  fireEvent.click(thumbnail);
  expect(screen.getByRole('dialog', { name: 'diagram.png' })).toBeInTheDocument();

  fireEvent.keyDown(document.body, { key: 'Escape' });
  expect(screen.queryByRole('dialog')).toBeNull();
  await waitFor(() => expect(thumbnail).toHaveFocus());
});

it('gives a button for a file that nothing can show', async () => {
  const fetchBlob = vi.fn().mockResolvedValue(new Blob(['x']));
  URL.createObjectURL = () => 'blob:x';
  URL.revokeObjectURL = () => {};
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AttachmentList
        transport={{ fetchBlob } as unknown as DaemonTransport}
        attachments={[
          {
            id: 'a2',
            conversation_id: 'c1',
            file_name: 'gear.stl',
            media_type: 'model/stl',
            kind: 'file',
            size_bytes: 2048,
            created_at: '2026-12-28T00:00:00Z',
          },
        ]}
      />
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Download: gear.stl' }));
  await waitFor(() => expect(click).toHaveBeenCalled());
  expect(fetchBlob).toHaveBeenCalledWith('/api/v1/attachments/a2');
});
