import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { daemonKeys } from './keys';
import { useDaemonBootstrap } from './useDaemonClient';

afterEach(() => {
  delete window.go;
});

it('asks everything again with the new key when the daemon started again', async () => {
  let key = 'first';
  const bootstrap = vi.fn(async () => ({ http_url: 'http://127.0.0.1:1', auth_token: key }));
  window.go = { main: { App: { DaemonBootstrap: bootstrap } } };
  const queryClient = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(
    () => {
      const { bootstrap: found, transport } = useDaemonBootstrap();
      return useQuery({
        queryKey: daemonKeys.health(),
        queryFn: async () => found?.auth_token,
        enabled: Boolean(transport),
        staleTime: Infinity,
      }).data;
    },
    { wrapper },
  );
  await waitFor(() => expect(result.current).toBe('first'));

  key = 'second';
  await queryClient.invalidateQueries({ queryKey: daemonKeys.bootstrap() });
  await waitFor(() => expect(result.current).toBe('second'));
  expect(bootstrap).toHaveBeenCalledTimes(2);
});
