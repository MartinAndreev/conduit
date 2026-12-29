import { act } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { daemonKeys } from '@/shared/api/keys';
import type { LocalDaemonDTO } from '@/shared/api/types';
import { daemonSamples } from '../model/localDaemon';
import { LocalDaemonGate } from './LocalDaemonGate';

const ready: LocalDaemonDTO = { state: 'ready', app_version: '0.9.1', daemon_version: '0.9.1', can_restart: false };

/** A desktop window whose daemon has `status`. `change` is what the window tells the page later. */
function show(status: LocalDaemonDTO | null) {
  const bridge = {
    LocalDaemon: vi.fn(async () => status!),
    StartLocalDaemon: vi.fn(async () => {}),
    RestartLocalDaemon: vi.fn(async () => {}),
  };
  let tell: (raw: unknown) => void = () => {};
  if (status) {
    window.go = { main: { App: bridge } };
    window.runtime = {
      EventsOn: (_name, listener) => {
        tell = listener;
        return () => {};
      },
    };
  }
  const queryClient = new QueryClient();
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
  render(
    <QueryClientProvider client={queryClient}>
      <LocalDaemonGate>
        <p>workbench</p>
      </LocalDaemonGate>
    </QueryClientProvider>,
  );
  const change = (next: LocalDaemonDTO) => {
    status = next;
    act(() => tell(next));
  };
  return { bridge, change, invalidate };
}

afterEach(() => {
  delete window.go;
  delete window.runtime;
});

describe('LocalDaemonGate', () => {
  it('opens at once in a browser', () => {
    show(null);
    expect(screen.getByText('workbench')).toBeInTheDocument();
  });

  it('waits for the daemon and then opens', async () => {
    const { change } = show(daemonSamples.starting);
    expect(screen.getByRole('status')).toHaveTextContent('Starting Conduit');
    expect(screen.queryByText('workbench')).toBeNull();
    change(ready);
    expect(await screen.findByText('workbench')).toBeInTheDocument();
  });

  it('believes an event more than an older answer that comes later', async () => {
    const { bridge, change } = show(daemonSamples.starting);
    let answer: (status: LocalDaemonDTO) => void = () => {};
    bridge.LocalDaemon.mockImplementation(() => new Promise((resolve) => (answer = resolve)));
    await waitFor(() => expect(bridge.LocalDaemon.mock.calls.length).toBeGreaterThan(1), { timeout: 3000 });
    change(daemonSamples.failed);
    await act(async () => {
      answer(daemonSamples.starting);
      // Queries tell the page in the next task.
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expect(screen.getByRole('heading')).toHaveTextContent('The background service of Conduit does not run');
  });

  it('does not draw the workbench over a daemon of another version, and restarts it only on a click', async () => {
    const { bridge } = show(daemonSamples.outdated);
    expect(await screen.findByText(/This window is 0.9.1, but the background service is 0.9.0/)).toBeInTheDocument();
    expect(screen.getByText('Agents working now: 2')).toBeInTheDocument();
    expect(screen.queryByText('workbench')).toBeNull();
    expect(bridge.RestartLocalDaemon).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Restart the service' }));
    await waitFor(() => expect(bridge.RestartLocalDaemon).toHaveBeenCalledOnce());
  });

  it('says that work stops when the old daemon can not tell what it does', async () => {
    show(daemonSamples.outdatedWithoutWork);
    expect(await screen.findByText('Agents and terminals that work now will stop.')).toBeInTheDocument();
  });

  it('never offers to replace a newer daemon', async () => {
    show(daemonSamples.newer);
    expect(await screen.findByRole('heading')).toHaveTextContent('older than the background service');
    expect(screen.queryByRole('button', { name: 'Restart the service' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Open anyway' }));
    expect(screen.getByText('workbench')).toBeInTheDocument();
  });

  it('gives the reason and the log when the daemon does not start', async () => {
    const { bridge } = show(daemonSamples.failed);
    expect(await screen.findByRole('alert')).toHaveTextContent('the database is damaged');
    expect(screen.getByText('Log: /Users/me/.conduit/daemon.log')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(bridge.StartLocalDaemon).toHaveBeenCalledOnce());
  });

  it('keeps an open workbench while the daemon comes back, and then asks where the new one is', async () => {
    const { change, invalidate } = show(ready);
    expect(await screen.findByText('workbench')).toBeInTheDocument();
    change(daemonSamples.starting);
    expect(screen.getByText('workbench')).toBeInTheDocument();
    expect(invalidate).not.toHaveBeenCalled();
    change(ready);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: daemonKeys.bootstrap() });
  });
});
