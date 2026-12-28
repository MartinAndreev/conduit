import { MutationCache, QueryClient } from '@tanstack/react-query';
import { pushErrorToast } from '@/shared/ui/toast';

export function createAppQueryClient() {
  return new QueryClient({
    mutationCache: new MutationCache({
      onError: (error, _variables, _context, mutation) => {
        const meta = mutation.options.meta as { suppressErrorToast?: boolean; errorTitle?: string } | undefined;
        if (meta?.suppressErrorToast) return;
        pushErrorToast(error, meta?.errorTitle ?? 'Request failed');
      },
    }),
    defaultOptions: {
      queries: {
        retry: 1,
        refetchOnWindowFocus: false,
        staleTime: 10_000,
      },
      mutations: {
        retry: 0,
      },
    },
  });
}
