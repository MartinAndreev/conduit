import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { MachineDescriptorDTO, RemoteStatusDTO } from './types';

export function createRemoteQueries(transport: DaemonTransport) {
  return {
    getStatus: () => transport.request<RemoteStatusDTO>('GET', '/api/v1/remote/status'),
    listMachines: () => transport.request<{ machines: MachineDescriptorDTO[] }>('GET', '/api/v1/machines'),
  };
}

export function useRemoteStatus(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.remoteStatus(),
    queryFn: async () => {
      if (!transport) return null;
      return createRemoteQueries(transport).getStatus();
    },
    enabled: Boolean(transport),
    staleTime: 10_000,
  });
}

export function useMachines(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.machines(),
    queryFn: async () => {
      if (!transport) return [];
      const res = await createRemoteQueries(transport).listMachines();
      return res.machines ?? [];
    },
    enabled: Boolean(transport),
    staleTime: 15_000,
  });
}
