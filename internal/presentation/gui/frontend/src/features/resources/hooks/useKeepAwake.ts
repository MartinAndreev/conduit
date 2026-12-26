import { useMemo } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { AwakeStatusDTO, UpdateAwakePayload } from '@/shared/api/types';
import { pushToast } from '@/shared/ui/toast';
import { createResourcesQueries } from '../api/queries';
import { createResourcesCommands } from '../api/commands';

const DEFAULT_AWAKE_STATUS: AwakeStatusDTO = {
  mode: 'off',
  keep_screen_on: false,
  active: false,
  active_work_count: 0,
  status_label: 'Off · Inactive',
  backend: 'caffeinate',
  supported: true,
  updated_at: '',
};

export function useKeepAwake({
  transport,
  mockStatus,
}: {
  transport?: DaemonTransport | null;
  mockStatus?: AwakeStatusDTO | null;
}) {
  const queryClient = useQueryClient();
  const api = useMemo(
    () =>
      transport
        ? { queries: createResourcesQueries(transport), commands: createResourcesCommands(transport) }
        : null,
    [transport],
  );

  // Fetched once on connect; live updates arrive via `system.awake_updated` WS events.
  const statusQuery = useQuery<AwakeStatusDTO>({
    queryKey: daemonKeys.systemAwake(),
    enabled: Boolean(api && !mockStatus),
    queryFn: () => api!.queries.getAwakeStatus(),
    staleTime: 60_000,
  });

  const updateMutation = useMutation({
    mutationFn: async (payload: UpdateAwakePayload) => {
      if (!api) throw new Error('Daemon unavailable');
      return api.commands.updateAwake(payload);
    },
    onSuccess: (next) => {
      queryClient.setQueryData(daemonKeys.systemAwake(), next);
    },
    onError: (err) => {
      pushToast({
        title: 'Failed to update Keep Awake setting',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    },
  });

  return {
    status: mockStatus ?? statusQuery.data ?? DEFAULT_AWAKE_STATUS,
    isUpdating: updateMutation.isPending,
    update: (payload: UpdateAwakePayload) => updateMutation.mutate(payload),
  };
}
