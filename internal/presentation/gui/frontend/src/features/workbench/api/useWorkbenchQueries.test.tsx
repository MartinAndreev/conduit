import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { WorkbenchClient } from './client';
import { useThreadContextQuery } from './useWorkbenchQueries';

function openFile(follow: boolean) {
  let reads = 0;
  const readFile = vi.fn(async () => ({ path: 'a.stl', mod_time: `change ${++reads}` }));
  const pending = () => new Promise(() => {});
  const others = new Proxy({ readFile } as Record<string, unknown>, {
    get: (known, name: string) => known[name] ?? pending,
  });
  const client = { queries: others, commands: others } as unknown as WorkbenchClient;
  const queryClient = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const selection = { kind: 'thread' as const, projectId: 'p1', threadId: 't1', worktreeId: 'w1' };
  const { result } = renderHook(
    () => useThreadContextQuery(client, selection, 'group', undefined, 'a.stl', undefined, undefined, follow),
    { wrapper },
  );
  return { result, readFile };
}

afterEach(() => vi.useRealTimers());

describe('the open file of a worktree', () => {
  it('is read again without an event, because the daemon does not watch worktrees', async () => {
    vi.useFakeTimers();
    const { result, readFile } = openFile(true);
    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(result.current.fileContent?.mod_time).toBe('change 1');
    await act(() => vi.advanceTimersByTimeAsync(3100));
    expect(result.current.fileContent?.mod_time).toBe('change 2');
    expect(readFile).toHaveBeenLastCalledWith('p1', 'a.stl', 'w1');
  });

  it('is read once on a phone', async () => {
    vi.useFakeTimers();
    const { readFile } = openFile(false);
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(readFile).toHaveBeenCalledTimes(1);
  });
});
