import type { DaemonTransport } from '@/shared/api/http';
import type { UpdateStatusDTO } from '@/shared/api/types';

const HUMAN = { 'X-Conduit-Actor': 'human' };

export function createUpdatesCommands(transport: DaemonTransport) {
  return {
    check: () => transport.request<UpdateStatusDTO>('POST', '/api/v1/updates/check', {}),
    setAutomatic: (automatic: boolean) =>
      transport.request<UpdateStatusDTO>('PUT', '/api/v1/updates/settings', { automatic }, HUMAN),
    /** No window shows the news of this version by itself again. */
    seeNews: (version: string) =>
      transport.request<UpdateStatusDTO>('PUT', '/api/v1/updates/news', { version }, HUMAN),
    /** Only downloads. `version` is the one that the user saw. */
    install: (version: string) =>
      transport.request<UpdateStatusDTO>('POST', '/api/v1/updates/install', { version }, HUMAN),
    /** Closes Conduit and opens the downloaded version. */
    restart: (version: string) =>
      transport.request<UpdateStatusDTO>('POST', '/api/v1/updates/restart', { version }, HUMAN),
  };
}
