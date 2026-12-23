import type { DaemonTransport } from '@/shared/api/http';
import type { FileContentDTO, LSPSyncResultDTO } from '@/shared/api/types';

export function createEditorCommands(transport: DaemonTransport) {
  return {
    saveFile: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string },
    ) =>
      transport.request<FileContentDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file`,
        payload,
      ),
    syncLspDocument: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; saved?: boolean },
    ) =>
      transport.request<LSPSyncResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/sync`,
        payload,
      ),
  };
}
