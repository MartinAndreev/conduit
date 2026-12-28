import { useMemo } from 'react';
import { useInfiniteQuery } from '@tanstack/react-query';
import { daemonKeys } from '@/shared/api/keys';
import type { ChatMessageDTO } from '@/shared/api/types';
import type { ChatMessagesPageDTO } from '../api/queries';

export interface ChatMessagesFetcher {
  listMessagesPage: (
    conversationId: string,
    opts?: { beforeSeq?: number; limit?: number },
  ) => Promise<ChatMessagesPageDTO>;
}

/**
 * Lazily loads conversation messages in reverse pages (latest 40 first, then
 * older pages on scroll-up via `before_seq`) using TanStack Query `useInfiniteQuery`.
 */
export function useChatMessages(
  fetcher: ChatMessagesFetcher | null,
  conversationId: string | undefined,
  pageSize = 40,
) {
  const query = useInfiniteQuery({
    queryKey: daemonKeys.chatMessages(conversationId ?? ''),
    enabled: Boolean(fetcher) && Boolean(conversationId),
    initialPageParam: undefined as number | undefined,
    queryFn: ({ pageParam }) =>
      fetcher!.listMessagesPage(conversationId!, {
        beforeSeq: pageParam,
        limit: pageSize,
      }),
    getNextPageParam: (lastPage) =>
      lastPage.has_more && lastPage.oldest_seq && lastPage.oldest_seq > 0
        ? lastPage.oldest_seq
        : undefined,
  });

  const messages = useMemo(() => {
    const pages = query.data?.pages ?? [];
    if (pages.length === 0) return [] as ChatMessageDTO[];
    // Page 0 is newest tail, page 1 is older, etc. Reverse so chat renders oldest -> newest.
    const seen = new Set<string>();
    const ordered: ChatMessageDTO[] = [];
    for (let i = pages.length - 1; i >= 0; i--) {
      for (const msg of pages[i].messages ?? []) {
        if (!seen.has(msg.id)) {
          seen.add(msg.id);
          ordered.push(msg);
        }
      }
    }
    return ordered;
  }, [query.data?.pages]);

  return {
    messages,
    hasMore: Boolean(query.hasNextPage),
    loadingOlder: query.isFetchingNextPage,
    loadOlder: () => {
      if (query.hasNextPage && !query.isFetchingNextPage) {
        void query.fetchNextPage();
      }
    },
  };
}
