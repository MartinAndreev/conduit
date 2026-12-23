import type { DaemonTransport } from '@/shared/api/http';
import type {
  BrowserElementInspectionDTO,
  BrowserHitTestDTO,
  BrowserLogsSnapshotDTO,
  BrowserScreenshotDTO,
  BrowserTabDTO,
} from '@/shared/api/types';

export function createBrowserQueries(transport: DaemonTransport) {
  return {
    listTabs: (projectId: string) =>
      transport.request<{ tabs: BrowserTabDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/browser/tabs`,
      ),
    getLogs: (tabId: string, limit = 150) =>
      transport.request<BrowserLogsSnapshotDTO>(
        'GET',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/logs?limit=${limit}`,
      ),
    getScreenshot: (tabId: string, fullPage = false) =>
      transport.request<BrowserScreenshotDTO>(
        'GET',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/screenshot?full_page=${fullPage ? 'true' : 'false'}`,
      ),
    hitTest: (tabId: string, x: number, y: number) =>
      transport.request<BrowserHitTestDTO>(
        'GET',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/hit-test?x=${encodeURIComponent(x.toFixed(1))}&y=${encodeURIComponent(y.toFixed(1))}`,
      ),
    inspectElement: (tabId: string, x: number, y: number) =>
      transport.request<BrowserElementInspectionDTO>(
        'GET',
        `/api/v1/browser/tabs/${encodeURIComponent(tabId)}/inspect-element?x=${encodeURIComponent(x.toFixed(1))}&y=${encodeURIComponent(y.toFixed(1))}`,
      ),
  };
}
