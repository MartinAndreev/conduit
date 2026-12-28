import type { DaemonTransport } from '@/shared/api/http';
import type { BrowserInputEventDTO, BrowserTabDTO } from '@/shared/api/types';

export interface CreateBrowserTabPayload {
  thread_id?: string;
  isolate_thread?: boolean;
  url?: string;
  width?: number;
  height?: number;
  shared_with_bots?: boolean;
}

export function createBrowserCommands(transport: DaemonTransport) {
  return {
    createTab: (projectId: string, payload: CreateBrowserTabPayload) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/browser/tabs`,
        payload,
      ),
    navigate: (tabId: string, url: string) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/navigate`,
        { url },
      ),
    back: (tabId: string) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/back`,
      ),
    forward: (tabId: string) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/forward`,
      ),
    reload: (tabId: string) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/reload`,
      ),
    resize: (tabId: string, width: number, height: number) =>
      transport.request<{ tab: BrowserTabDTO }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/resize`,
        { width, height },
      ),
    dispatchInput: (tabId: string, event: BrowserInputEventDTO) =>
      transport.request<{ ok: boolean }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/input`,
        event,
      ),
    clearData: (tabId: string) =>
      transport.request<{ cleared: boolean }>(
        'POST',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/clear-data`,
      ),
    closeTab: (tabId: string) =>
      transport.request<{ closed: boolean }>(
        'DELETE',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}`,
      ),
  };
}
