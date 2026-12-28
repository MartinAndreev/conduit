import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { IssuedRemoteTokenDTO, RemoteStatusDTO, UpdateRemoteConfigInput } from './types';

export function createRemoteCommands(transport: DaemonTransport) {
  return {
    updateConfig: (input: UpdateRemoteConfigInput) =>
      transport.request<RemoteStatusDTO>('PUT', '/api/v1/remote/config', input),
    issueToken: (label?: string) =>
      transport.request<IssuedRemoteTokenDTO>('POST', '/api/v1/remote/tokens', {
        label: label?.trim() || 'Mobile PWA Device',
      }),
    revokeSession: (sessionId: string) =>
      transport.request<{ revoked: boolean; id: string }>(
        'DELETE',
        `/api/v1/remote/sessions/${encodeURIComponent(sessionId)}`,
      ),
    revokeAll: () =>
      transport.request<{ revoked_all: boolean }>('POST', '/api/v1/remote/sessions/revoke-all'),
  };
}

export function useRemoteMutations(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'remote'] });
  };

  const updateConfig = useMutation({
    mutationFn: async (input: UpdateRemoteConfigInput) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createRemoteCommands(transport).updateConfig(input);
    },
    onSuccess: invalidate,
  });

  const issueToken = useMutation({
    mutationFn: async (label?: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createRemoteCommands(transport).issueToken(label);
    },
    onSuccess: invalidate,
  });

  const revokeSession = useMutation({
    mutationFn: async (sessionId: string) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createRemoteCommands(transport).revokeSession(sessionId);
    },
    onSuccess: invalidate,
  });

  const revokeAll = useMutation({
    mutationFn: async () => {
      if (!transport) throw new Error('Daemon transport unavailable');
      return createRemoteCommands(transport).revokeAll();
    },
    onSuccess: invalidate,
  });

  return { updateConfig, issueToken, revokeSession, revokeAll };
}
