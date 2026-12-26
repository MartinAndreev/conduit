import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { VoiceStatusDTO } from './types';

export function useVoiceStatus(transport: DaemonTransport | null | undefined) {
  return useQuery({
    queryKey: daemonKeys.voiceStatus(),
    enabled: Boolean(transport),
    queryFn: () => transport!.request<VoiceStatusDTO>('GET', '/api/v1/voice/status'),
    staleTime: 10_000,
  });
}
