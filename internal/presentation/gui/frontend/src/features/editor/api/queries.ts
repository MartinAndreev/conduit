import type { DaemonTransport } from '@/shared/api/http';
import type { ChangesSummaryDTO, FileContentDTO, FileDiffDTO, FileTreeResponse } from '@/shared/api/types';

export function createEditorQueries(transport: DaemonTransport) {
  return {
    listFiles: (projectId: string, worktreeId?: string, relPath = '', depth = 4) => {
      const params = new URLSearchParams({ depth: String(depth) });
      if (worktreeId) params.set('worktree_id', worktreeId);
      if (relPath) params.set('path', relPath);
      return transport.request<FileTreeResponse>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files?${params}`,
      );
    },
    readFile: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<FileContentDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file?${params}`,
      );
    },
    listChanges: (projectId: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<ChangesSummaryDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/changes${q}`,
      );
    },
    readFileDiff: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<FileDiffDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/diff?${params}`,
      );
    },
  };
}
