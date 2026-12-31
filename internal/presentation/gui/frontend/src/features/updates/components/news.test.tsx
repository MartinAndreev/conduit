import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import type { UpdateStatusDTO } from '@/shared/api/types';
import { news } from '../news';
import { updateSamples } from '../model/samples';
import { NewsAfterUpdate } from './NewsAfterUpdate';
import { UpdatesSection } from './UpdatesSection';

const openExternalURL = vi.hoisted(() => vi.fn());
vi.mock('@/shared/lib/openExternal', () => ({ openExternalURL }));

const updated: UpdateStatusDTO = { ...updateSamples.upToDate, current_version: news.version, seen_news: '' };

function show(status: UpdateStatusDTO, busy = false) {
  let now = status;
  const request = vi.fn(async (method: string, _path: string, body?: { version?: string }) => {
    if (method === 'PUT') now = { ...now, seen_news: body?.version ?? '' };
    return now;
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = (busy: boolean) => (
    <QueryClientProvider client={client}>
      <NewsAfterUpdate transport={{ request } as unknown as DaemonTransport} busy={busy} locale="en" />
    </QueryClientProvider>
  );
  const { rerender } = render(ui(busy));
  return { request, setBusy: (busy: boolean) => rerender(ui(busy)) };
}

const settle = () => act(() => new Promise((done) => setTimeout(done, 30)));
const title = (at: number) => screen.queryByRole('heading', { name: new RegExp(`^${news.items[at].en.title}`) });

afterEach(() => {
  cleanup();
  document.body.innerHTML = '';
  openExternalURL.mockClear();
});

describe('NewsAfterUpdate', () => {
  it('goes through the items with buttons and arrows, and ends with Done', async () => {
    show(updated);
    const dialog = await screen.findByRole('dialog');
    expect(title(0)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Back' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(title(1)).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole('button', { name: 'Back' }), { key: 'ArrowLeft' });
    expect(title(0)).toBeInTheDocument();
    for (const _ of news.items) fireEvent.keyDown(within(dialog).getByRole('button', { name: 'All changes' }), { key: 'ArrowRight' });
    expect(title(news.items.length - 1)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('remembers the version however it is closed', async () => {
    const { request } = show(updated);
    fireEvent.keyDown(await screen.findByRole('dialog'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request).toHaveBeenCalledWith('PUT', '/api/v1/updates/news', { version: news.version }, { 'X-Conduit-Actor': 'human' });
    await settle();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('opens the post with all changes', async () => {
    show(updated);
    fireEvent.click(await screen.findByRole('button', { name: 'All changes' }));
    expect(openExternalURL).toHaveBeenCalledWith(expect.stringMatching(/\/conduit\/releases\/v[\d-]+\/$/));
  });

  it('is not shown when the version was seen', async () => {
    const { request } = show({ ...updated, seen_news: news.version });
    await waitFor(() => expect(request).toHaveBeenCalled());
    await settle();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('waits for an approval and for other dialogs', async () => {
    const other = document.body.appendChild(document.createElement('div'));
    other.setAttribute('role', 'dialog');
    const { request, setBusy } = show(updated, true);
    await waitFor(() => expect(request).toHaveBeenCalled());
    await settle();
    expect(title(0)).toBeNull();
    setBusy(false);
    await settle();
    expect(title(0)).toBeNull();
    other.remove();
    await waitFor(() => expect(title(0)).toBeInTheDocument(), { timeout: 3000 });
  });
});

it('Settings show the news again at any time', async () => {
  const request = vi.fn(async () => ({ ...updated, seen_news: news.version }));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UpdatesSection transport={{ request } as unknown as DaemonTransport} locale="bg" />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole('button', { name: 'Какво ново' }));
  expect(await screen.findByRole('heading', { name: news.items[0].bg.title })).toBeInTheDocument();
});
