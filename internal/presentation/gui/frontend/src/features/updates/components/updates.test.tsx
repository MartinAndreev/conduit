import type { ReactNode } from 'react';
import { act } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import type { UpdateStatusDTO } from '@/shared/api/types';
import { ToastViewport, clearToasts } from '@/shared/ui/toast';
import { setUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { updateSamples } from '../model/samples';
import { UpdateIndicator } from './UpdateIndicator';
import { UpdatesSection } from './UpdatesSection';

const openExternalURL = vi.hoisted(() => vi.fn());
vi.mock('@/shared/lib/openExternal', () => ({ openExternalURL }));

const CHECK = /check for a new version/;
const HUMAN = { 'X-Conduit-Actor': 'human' };

/** Answers with `status`, and with what `answers` has for a command. */
function show(ui: (transport: DaemonTransport) => ReactNode, status: UpdateStatusDTO, answers: Record<string, unknown> = {}) {
  const request = vi.fn(async (_method: string, path: string, ..._rest: unknown[]) => {
    const answer = answers[path] ?? status;
    if (answer instanceof Error) throw answer;
    return answer;
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      {ui({ request } as unknown as DaemonTransport)}
    </QueryClientProvider>,
  );
  return request;
}

const footer = (transport: DaemonTransport) => <UpdateIndicator transport={transport} version="0.8.1" locale="en" />;
const settings = (transport: DaemonTransport) => <UpdatesSection transport={transport} locale="en" />;

afterEach(() => {
  openExternalURL.mockClear();
  act(clearToasts);
});

describe('UpdateIndicator', () => {
  it('shows only the version on a phone and asks nothing', () => {
    const request = show(() => <UpdateIndicator transport={null} version="0.8.1" locale="en" />, updateSamples.available);
    expect(screen.getByText('v0.8.1')).toBeInTheDocument();
    expect(screen.queryByRole('button')).toBeNull();
    expect(request).not.toHaveBeenCalled();
  });

  it.each([updateSamples.upToDate, updateSamples.offline])('has only the check without a newer version', async (status) => {
    show(footer, status);
    expect(await screen.findByRole('button', { name: CHECK })).toHaveTextContent('v0.8.1');
    expect(screen.getAllByRole('button')).toHaveLength(1);
    expect(screen.queryByText('Up to date')).toBeNull();
  });

  it('checks from the version and says that it is the newest one', async () => {
    const request = show(footer, updateSamples.upToDate);
    const button = await screen.findByRole('button', { name: CHECK });
    fireEvent.click(button);
    fireEvent.click(button);
    expect(button).toHaveAttribute('aria-busy', 'true');
    expect(await screen.findByText('Up to date', {}, { timeout: 3000 })).toBeInTheDocument();
    expect(button).toHaveAttribute('aria-busy', 'false');
    expect(request.mock.calls.filter(([, path]) => path === '/api/v1/updates/check')).toHaveLength(1);
  });

  it('offers the version that a check found', async () => {
    show(footer, updateSamples.upToDate, { '/api/v1/updates/check': updateSamples.available });
    fireEvent.click(await screen.findByRole('button', { name: CHECK }));
    expect(await screen.findByRole('button', { name: /Update/ })).toHaveTextContent('v0.9.0');
  });

  it('says why a check did not work', async () => {
    show((transport) => <>{footer(transport)}<ToastViewport /></>, updateSamples.upToDate, {
      '/api/v1/updates/check': updateSamples.offline,
    });
    const button = await screen.findByRole('button', { name: CHECK });
    fireEvent.click(button);
    expect(await screen.findByRole('alert')).toHaveTextContent(/GitHub cannot be reached/);
    await waitFor(() => expect(button).toHaveAttribute('aria-busy', 'false'), { timeout: 3000 });
    expect(screen.queryByText('Up to date')).toBeNull();
  });

  it('downloads the version that is shown', async () => {
    const request = show(footer, updateSamples.available, { '/api/v1/updates/install': updateSamples.downloading });
    fireEvent.click(await screen.findByRole('button', { name: /Update/ }));
    expect(await screen.findByText('v0.8.1 → v0.9.0')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('POST', '/api/v1/updates/install', { version: '0.9.0' }, HUMAN),
    );
    expect(await screen.findByRole('progressbar')).toHaveAttribute('aria-valuenow', '42');
    expect(screen.queryByRole('button', { name: 'Download' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Restart now' })).toBeNull();
  });

  it('restarts only after a click, and says what stops', async () => {
    const request = show(footer, updateSamples.ready, { '/api/v1/updates/restart': updateSamples.restarting });
    fireEvent.click(await screen.findByRole('button', { name: 'Restart to update' }));
    expect(await screen.findByText('Agents working now: 3')).toBeInTheDocument();
    expect(screen.getByText('Open terminals: 2')).toBeInTheDocument();
    expect(request).not.toHaveBeenCalledWith('POST', expect.anything(), expect.anything(), expect.anything());

    fireEvent.click(screen.getByRole('button', { name: 'Restart now' }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('POST', '/api/v1/updates/restart', { version: '0.9.0' }, HUMAN),
    );
  });

  it('waits until the files of the editor are saved', async () => {
    setUnsavedFiles('editor', ['src/main.go']);
    show(footer, updateSamples.ready);
    fireEvent.click(await screen.findByRole('button', { name: 'Restart to update' }));
    expect(await screen.findByText('src/main.go')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Restart now' })).toBeDisabled();
    act(() => setUnsavedFiles('editor', []));
    expect(screen.queryByText('src/main.go')).toBeNull();
    expect(screen.getByRole('button', { name: 'Restart now' })).toBeEnabled();
  });

  it('finds the next daemon also from a window that stayed open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.go = { main: { App: {} } };
    try {
      const request = show(footer, updateSamples.restarting);
      await screen.findByText('Restarting');
      const before = request.mock.calls.length;
      await act(() => vi.advanceTimersByTimeAsync(3100));
      expect(request.mock.calls.length).toBeGreaterThan(before);
    } finally {
      delete window.go;
      vi.useRealTimers();
    }
  });

  it('shows the notes as text and opens links outside', async () => {
    const notes = '<script>window.x = 1</script>\n\n[site](https://example.com) [bad](javascript:alert(1))\n\n![p](https://example.com/p.png)';
    show(footer, { ...updateSamples.available, offer: { ...updateSamples.available.offer!, notes } });
    fireEvent.click(await screen.findByRole('button', { name: /Update/ }));
    const region = await screen.findByRole('region', { name: 'What is new' });
    expect(region.querySelector('script, img, [href^="javascript"]')).toBeNull();
    fireEvent.click(screen.getByText('site'));
    expect(openExternalURL).toHaveBeenCalledWith('https://example.com/');
  });

  it('opens the release page when Conduit cannot replace itself', async () => {
    const request = show(footer, updateSamples.fromSource);
    fireEvent.click(await screen.findByRole('button', { name: /Update/ }));
    expect(await screen.findByText(/built from source/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Download' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Open the download page' }));
    expect(openExternalURL).toHaveBeenCalledWith(updateSamples.fromSource.offer.page_url);
    expect(request).not.toHaveBeenCalledWith('POST', '/api/v1/updates/install', expect.anything(), expect.anything());
  });

  it('gives the reason of a failure and tries again', async () => {
    const request = show(footer, updateSamples.failed);
    fireEvent.click(await screen.findByRole('button', { name: 'Update failed' }));
    expect(await screen.findByText(/could not be proven/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('POST', '/api/v1/updates/install', { version: '0.9.0' }, HUMAN),
    );
  });

  it('looks for the version again after a failed restart', async () => {
    show(footer, updateSamples.failedAfterRestart, { '/api/v1/updates/check': updateSamples.failed });
    fireEvent.click(await screen.findByRole('button', { name: 'Update failed' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
    expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('says when the update does not start', async () => {
    show(footer, updateSamples.available, { '/api/v1/updates/install': new Error('no') });
    fireEvent.click(await screen.findByRole('button', { name: /Update/ }));
    fireEvent.click(await screen.findByRole('button', { name: 'Download' }));
    expect(await screen.findByText('The update could not start. Try again.')).toBeInTheDocument();
  });
});

describe('UpdatesSection', () => {
  it('checks by hand and shows why it did not work', async () => {
    const request = show(settings, updateSamples.upToDate, { '/api/v1/updates/check': updateSamples.offline });
    expect(await screen.findByText(/This is the newest version/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
    expect(await screen.findByText(/GitHub cannot be reached/)).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith('POST', '/api/v1/updates/check', {});
  });

  it('turns the automatic checks off', async () => {
    const off = { ...updateSamples.upToDate, automatic: false };
    const request = show(settings, updateSamples.upToDate, { '/api/v1/updates/settings': off });
    const toggle = screen.getByRole('switch');
    await waitFor(() => expect(toggle).toBeEnabled());
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('PUT', '/api/v1/updates/settings', { automatic: false }, HUMAN),
    );
    await waitFor(() => expect(toggle).not.toBeChecked());
  });
});
